package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// assignmentsQuery loads the assignments of an active user, one row each,
// with the sites each covers right now: the site plus its descendants
// (site_paths), or every site of the company. TENANT scope has no list; it
// covers every site.
const assignmentsQuery = `
SELECT a.id, a.role_id, r.builtin_key, a.scope_type, a.company_id, a.site_id,
       a.include_descendants, a.department_mode, a.department_id,
       CASE a.scope_type
         WHEN 'SITE' THEN
           CASE WHEN a.include_descendants
                THEN ARRAY(SELECT p.descendant_id FROM public.site_paths p
                            WHERE p.ancestor_id = a.site_id
                            ORDER BY p.depth, p.descendant_id)
                ELSE ARRAY[a.site_id] END
         WHEN 'COMPANY' THEN
           ARRAY(SELECT s.id FROM public.sites s WHERE s.company_id = a.company_id ORDER BY s.id)
       END AS sites
  FROM public.user_role_assignments a
  JOIN public.users u ON u.id = a.user_id
  JOIN public.roles r ON r.id = a.role_id
 WHERE a.user_id = $1 AND u.status = 'active'
 ORDER BY a.id`

// LoadGrants reads what user may do, inside the caller's transaction: one
// Grant per (assignment, permission). A disabled or unknown user gets
// nothing. Use it for checks that must see the latest state (role and
// assignment writes); request handlers use Resolver.Grants, which caches.
func LoadGrants(ctx context.Context, tx db.Tx, user uuid.UUID) (authz.Grants, error) {
	rows, err := tx.Query(ctx, assignmentsQuery, user)
	if err != nil {
		return authz.Grants{}, fmt.Errorf("load assignments: %w", err)
	}
	assignments, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (authz.Grant, error) {
		var (
			g                   authz.Grant
			builtin             *string
			scopeType, mode     string
			company, site, dept *uuid.UUID
		)
		err := r.Scan(&g.AssignmentID, &g.RoleID, &builtin, &scopeType, &company, &site,
			&g.Scope.IncludeDescendants, &mode, &dept, &g.Sites)
		g.BuiltinKey = deref(builtin)
		g.Scope.Type = authz.ScopeType(scopeType)
		g.Scope.CompanyID = derefID(company)
		g.Scope.SiteID = derefID(site)
		g.Scope.DepartmentMode = authz.DepartmentMode(mode)
		g.Scope.DepartmentID = derefID(dept)
		return g, err
	})
	if err != nil {
		return authz.Grants{}, fmt.Errorf("load assignments: %w", err)
	}
	if len(assignments) == 0 {
		return authz.Grants{}, nil
	}
	employee, err := linkedEmployee(ctx, tx, user)
	if err != nil {
		return authz.Grants{}, fmt.Errorf("load linked employee: %w", err)
	}

	roles := make([]uuid.UUID, 0, len(assignments))
	for _, a := range assignments {
		if !slices.Contains(roles, a.RoleID) {
			roles = append(roles, a.RoleID)
		}
	}
	perms, err := rolePermissions(ctx, tx, roles)
	if err != nil {
		return authz.Grants{}, fmt.Errorf("load role permissions: %w", err)
	}
	var list []authz.Grant
	for _, a := range assignments {
		for _, p := range perms[a.RoleID] {
			g := a
			g.Permission, g.DataScope = p.Code, p.DataScope
			list = append(list, g)
		}
	}
	return authz.NewGrants(list).WithEmployee(employee), nil
}

// CacheTTL bounds how stale cached grants may be: a revoked permission
// stops working within this time on every instance (spec 3.9, ±1 minute).
const CacheTTL = time.Minute

// maxCacheEntries caps the cache; past it the cache starts over.
const maxCacheEntries = 10_000

type cacheKey struct {
	tenant tenant.ID
	user   uuid.UUID
}

type cacheEntry struct {
	grants  authz.Grants
	gen     uint64
	expires time.Time
}

// Resolver hands out a user's grants, cached for CacheTTL per (tenant,
// user). Every role or assignment write through Store bumps the tenant's
// generation, so this instance sees the change at once; other instances
// see it when their entry expires. Site and employee writes through the API
// call InvalidateTenant too. User status changes are
// not tracked; they take effect within CacheTTL.
//
// Do not call Grants inside db.InTx (it opens its own transaction); inside
// a transaction use LoadGrants.
type Resolver struct {
	db  *db.DB
	now func() time.Time

	mu      sync.Mutex
	entries map[cacheKey]cacheEntry
	gens    map[tenant.ID]uint64
}

// NewResolver returns a Resolver.
func NewResolver(database *db.DB) *Resolver {
	return &Resolver{db: database, now: time.Now, entries: map[cacheKey]cacheEntry{}, gens: map[tenant.ID]uint64{}}
}

// Grants returns what user may do in the tenant of ctx.
func (r *Resolver) Grants(ctx context.Context, user uuid.UUID) (authz.Grants, error) {
	t, err := tenant.FromContext(ctx)
	if err != nil {
		return authz.Grants{}, fmt.Errorf("access: %w", err)
	}
	key := cacheKey{t, user}

	r.mu.Lock()
	gen := r.gens[t]
	e, ok := r.entries[key]
	r.mu.Unlock()
	if ok && e.gen == gen && r.now().Before(e.expires) {
		return e.grants, nil
	}

	var g authz.Grants
	if err := r.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		g, err = LoadGrants(ctx, tx, user)
		return err
	}); err != nil {
		return authz.Grants{}, fmt.Errorf("access: load grants: %w", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	// Stored under the generation read before loading: if a write bumped
	// it meanwhile, the entry is already stale and the next call reloads.
	if len(r.entries) >= maxCacheEntries {
		r.entries = map[cacheKey]cacheEntry{}
	}
	r.entries[key] = cacheEntry{grants: g, gen: gen, expires: r.now().Add(CacheTTL)}
	return g, nil
}

// InvalidateTenant drops this instance's cached grants of t.
func (r *Resolver) InvalidateTenant(t tenant.ID) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.gens[t]++
	r.mu.Unlock()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

// linkedEmployee reads the active employee linked to user. No link, or a
// deactivated employee, is the zero Employee (deny by default).
func linkedEmployee(ctx context.Context, tx db.Tx, user uuid.UUID) (authz.Employee, error) {
	var e authz.Employee
	err := tx.QueryRow(ctx, `
		SELECT e.id, e.department_id
		  FROM public.users u
		  JOIN public.employees e ON e.tenant_id = u.tenant_id AND e.id = u.employee_id
		 WHERE u.id = $1 AND e.is_active`, user).Scan(&e.ID, &e.DepartmentID)
	if errors.Is(err, db.ErrNoRows) {
		return authz.Employee{}, nil
	}
	return e, err
}
