// Package access keeps roles, their permissions, and role assignments
// (issue #9, spec 3.9, ADR-0015/0016/0017), and loads the grants that
// internal/authz evaluates.
//
// Every write runs in one transaction that first takes the tenant's
// authorization lock (public.lock_tenant_authz), then reloads the acting
// user's grants and checks, in this order:
//
//  1. the actor may manage roles (role.manage over the whole tenant);
//  2. the actor holds every permission it grants or revokes (no
//     escalation, authz.Grants.CanGrant);
//  3. a role with a sensitive permission is only assigned tenant-wide;
//  4. at least one active Admin Tenant remains;
//  5. built-in roles are not changed, and a role in use is not deleted.
//
// Rules 3 and 4 and the built-in lock are also enforced by triggers in
// migrations/00004_access_control.sql, for writers that skip this package.
package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	// ErrForbidden: the actor may not manage roles.
	ErrForbidden = errors.New("access: not allowed to manage roles")
	// ErrNotFound: no such role or assignment in this tenant.
	ErrNotFound = errors.New("access: not found")
	// ErrNameTaken: another role of the tenant has this name.
	ErrNameTaken = errors.New("access: role name already used")
	// ErrVersionConflict: the role changed since the caller read it.
	ErrVersionConflict = errors.New("access: role changed since it was read")
	// ErrBuiltinLocked: built-in roles cannot be changed or deleted.
	ErrBuiltinLocked = errors.New("access: built-in role is locked")
	// ErrInUse: the role is still assigned.
	ErrInUse = errors.New("access: role is still assigned")
	// ErrEscalation: the actor does not hold a permission it tries to
	// grant or revoke. Returned as *EscalationError.
	ErrEscalation = errors.New("access: cannot grant a permission you do not hold")
	// ErrSensitiveScope: a sensitive permission outside a tenant-wide
	// assignment.
	ErrSensitiveScope = errors.New("access: sensitive permissions need a tenant-wide assignment")
	// ErrLastAdmin: the change would leave no active Admin Tenant.
	ErrLastAdmin = errors.New("access: the tenant needs at least one active Admin Tenant")
	// ErrDuplicate: the same assignment exists already.
	ErrDuplicate = errors.New("access: assignment already exists")
	// ErrInvalid: input failed validation. Returned as *ValidationError.
	ErrInvalid = errors.New("access: invalid input")
	// ErrBusy: another role change of the tenant held the lock too long.
	ErrBusy = errors.New("access: busy, try again")
)

// EscalationError lists the permissions the actor lacks.
type EscalationError struct {
	Permissions []authz.Permission
}

func (e *EscalationError) Error() string {
	return fmt.Sprintf("%v: %v", ErrEscalation, e.Permissions)
}

func (e *EscalationError) Is(target error) bool { return target == ErrEscalation }

// FieldErrors maps a JSON field to a problem code.
type FieldErrors map[string]string

// ValidationError carries per-field problems.
type ValidationError struct {
	Fields FieldErrors
}

func (e *ValidationError) Error() string { return fmt.Sprintf("%v: %v", ErrInvalid, e.Fields) }

func (e *ValidationError) Is(target error) bool { return target == ErrInvalid }

func invalid(field, code string) error {
	return &ValidationError{Fields: FieldErrors{field: code}}
}

// RolePermission is one permission of a role.
type RolePermission struct {
	Code      authz.Permission
	DataScope authz.DataScope
}

// Role is a built-in (BuiltinKey set, locked) or custom role.
type Role struct {
	ID          uuid.UUID
	Name        string
	Description string
	BuiltinKey  string
	Permissions []RolePermission
	// AssignedUsers is how many users hold the role, shown before a change.
	AssignedUsers int
	Version       int32
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Assignment is a role given to a user at a scope.
type Assignment struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	UserEmail   string
	UserName    string
	RoleID      uuid.UUID
	RoleName    string
	Scope       authz.Scope
	CreatedBy   *uuid.UUID
	CreatedAt   time.Time
	RoleBuiltin string
}

// User is a login account, for picking whom to assign.
type User struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	Status      string
}

// RoleInput is what a client may set on a custom role.
type RoleInput struct {
	Name        string
	Description string
	Permissions []RolePermission
}

const (
	maxRoleName        = 100
	maxRoleDescription = 500
)

// Normalize trims the text fields.
func (in RoleInput) Normalize() RoleInput {
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	return in
}

// Validate reports every invalid field after Normalize. Permission
// problems are keyed "permissions.<code>".
func (in RoleInput) Validate() FieldErrors {
	in = in.Normalize()
	errs := FieldErrors{}
	switch n := utf8.RuneCountInString(in.Name); {
	case n == 0:
		errs["name"] = "required"
	case n > maxRoleName:
		errs["name"] = "too_long"
	case !utf8.ValidString(in.Name) || strings.ContainsFunc(in.Name, invisible):
		errs["name"] = "invalid_characters"
	}
	switch {
	case utf8.RuneCountInString(in.Description) > maxRoleDescription:
		errs["description"] = "too_long"
	case !utf8.ValidString(in.Description) || strings.ContainsFunc(in.Description, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n'
	}):
		errs["description"] = "invalid_characters"
	}
	seen := map[authz.Permission]bool{}
	for _, p := range in.Permissions {
		// The key echoes client input back; keep it short.
		code := string(p.Code)
		if len(code) > 64 {
			code = code[:64]
		}
		key := "permissions." + code
		info, ok := authz.Lookup(p.Code)
		switch {
		case !ok:
			errs[key] = "unknown"
		case seen[p.Code]:
			errs[key] = "duplicate"
		case p.DataScope == "":
			errs[key] = "required"
		case !p.DataScope.Valid():
			errs[key] = "invalid_data_scope"
		case p.DataScope == authz.DataScopeOwn && !info.HasDataScope:
			errs[key] = "own_not_allowed"
		}
		seen[p.Code] = true
	}
	return errs
}

// invisible reports control and format characters (zero-width, bidi
// overrides): a role name with them can pass for another role.
func invisible(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

// AssignmentInput is a new assignment. For a SITE scope the company is
// looked up from the site.
type AssignmentInput struct {
	UserID uuid.UUID
	RoleID uuid.UUID
	Scope  authz.Scope
}

// lockTimeout bounds the wait for the tenant's authorization lock.
const lockTimeout = "5s"

// Store reads and writes roles and assignments, always through db.InTx.
type Store struct {
	db       *db.DB
	resolver *Resolver
}

// NewStore returns a Store. Writes invalidate resolver's cache (may be nil).
func NewStore(database *db.DB, resolver *Resolver) *Store {
	return &Store{db: database, resolver: resolver}
}

// write runs fn under the tenant's authorization lock with the actor's
// fresh grants, after checking the actor may manage roles.
func (s *Store) write(ctx context.Context, actor uuid.UUID, fn func(ctx context.Context, tx db.Tx, g authz.Grants) error) error {
	t, err := tenant.FromContext(ctx)
	if err != nil {
		return fmt.Errorf("access: %w", err)
	}
	err = s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return fmt.Errorf("set lock timeout: %w", err)
		}
		if _, err := tx.Exec(ctx, `SELECT public.lock_tenant_authz(public.current_tenant_id())`); err != nil {
			return fmt.Errorf("lock tenant authz: %w", err)
		}
		g, err := LoadGrants(ctx, tx, actor)
		if err != nil {
			return fmt.Errorf("actor grants: %w", err)
		}
		if !g.HasTenantWide(authz.RoleManage, authz.DataScopeAll) {
			return ErrForbidden
		}
		return fn(ctx, tx, g)
	})
	if err == nil {
		// Changes are committed: drop cached grants of this tenant.
		s.resolver.InvalidateTenant(t)
	}
	return mapErr(err)
}

func (s *Store) read(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return mapErr(s.db.InTx(ctx, fn))
}

// ------------------------------------------------------------------- roles

// builtinOrder lists built-in roles first, in the order of spec 3.9.
const roleOrder = `array_position(ARRAY['tenant_admin','site_manager','supervisor','technician',
	'warehouse_clerk','stocktake_clerk','viewer'], r.builtin_key) NULLS LAST, lower(r.name)`

const roleColumns = `r.id, r.name, r.description, r.builtin_key, r.version, r.created_at, r.updated_at,
	(SELECT count(DISTINCT a.user_id) FROM public.user_role_assignments a WHERE a.role_id = r.id)::int`

func scanRole(row pgx.Row) (Role, error) {
	var (
		r       Role
		builtin *string
	)
	err := row.Scan(&r.ID, &r.Name, &r.Description, &builtin, &r.Version, &r.CreatedAt, &r.UpdatedAt, &r.AssignedUsers)
	r.BuiltinKey = deref(builtin)
	return r, err
}

// rolePermissions returns the permissions of the given roles (all roles
// when ids is nil), keyed by role.
func rolePermissions(ctx context.Context, tx db.Tx, ids []uuid.UUID) (map[uuid.UUID][]RolePermission, error) {
	rows, err := tx.Query(ctx, `
		SELECT rp.role_id, rp.permission_code, rp.data_scope
		  FROM public.role_permissions rp
		 WHERE $1::uuid[] IS NULL OR rp.role_id = ANY ($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]RolePermission{}
	var (
		id       uuid.UUID
		code, ds string
	)
	_, err = pgx.ForEachRow(rows, []any{&id, &code, &ds}, func() error {
		out[id] = append(out[id], RolePermission{Code: authz.Permission(code), DataScope: authz.DataScope(ds)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for k := range out {
		sortPermissions(out[k])
	}
	return out, nil
}

// sortPermissions orders permissions as the catalog does.
func sortPermissions(ps []RolePermission) {
	pos := func(p authz.Permission) int {
		return slices.IndexFunc(authz.Catalog, func(i authz.PermissionInfo) bool { return i.Code == p })
	}
	slices.SortFunc(ps, func(a, b RolePermission) int { return pos(a.Code) - pos(b.Code) })
}

// ListRoles returns every role of the tenant, built-in roles first.
func (s *Store) ListRoles(ctx context.Context) ([]Role, error) {
	var out []Role
	err := s.read(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+roleColumns+` FROM public.roles r ORDER BY `+roleOrder)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Role, error) { return scanRole(r) })
		if err != nil {
			return err
		}
		perms, err := rolePermissions(ctx, tx, nil)
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Permissions = perms[out[i].ID]
		}
		return nil
	})
	return out, err
}

// GetRole returns one role. Errors: ErrNotFound.
func (s *Store) GetRole(ctx context.Context, id uuid.UUID) (Role, error) {
	var r Role
	err := s.read(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		r, err = getRole(ctx, tx, id)
		return err
	})
	return r, err
}

func getRole(ctx context.Context, tx db.Tx, id uuid.UUID) (Role, error) {
	r, err := scanRole(tx.QueryRow(ctx, `SELECT `+roleColumns+` FROM public.roles r WHERE r.id = $1`, id))
	if errors.Is(err, db.ErrNoRows) {
		return Role{}, ErrNotFound
	}
	if err != nil {
		return Role{}, err
	}
	perms, err := rolePermissions(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return Role{}, err
	}
	r.Permissions = perms[id]
	return r, nil
}

// CreateRole creates a custom role. Errors: ErrForbidden, *ValidationError,
// *EscalationError, ErrNameTaken.
func (s *Store) CreateRole(ctx context.Context, actor uuid.UUID, in RoleInput) (Role, error) {
	in = in.Normalize()
	if errs := in.Validate(); len(errs) > 0 {
		return Role{}, &ValidationError{Fields: errs}
	}
	var r Role
	err := s.write(ctx, actor, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		var err error
		r, err = createRole(ctx, tx, g, actor, in)
		return err
	})
	return r, err
}

// permissionCodes lists "code:scope" for the audit trail.
func permissionCodes(ps []RolePermission) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, string(p.Code)+":"+string(p.DataScope))
	}
	slices.Sort(out)
	return out
}

// scopeData describes an assignment scope for the audit trail: ids only.
func scopeData(sc authz.Scope) map[string]any {
	d := map[string]any{"type": string(sc.Type), "department_mode": string(sc.DepartmentMode)}
	if sc.CompanyID != uuid.Nil {
		d["company_id"] = sc.CompanyID.String()
	}
	if sc.SiteID != uuid.Nil {
		d["site_id"] = sc.SiteID.String()
		d["include_descendants"] = sc.IncludeDescendants
	}
	if sc.DepartmentID != uuid.Nil {
		d["department_id"] = sc.DepartmentID.String()
	}
	return d
}

func createRole(ctx context.Context, tx db.Tx, g authz.Grants, actor uuid.UUID, in RoleInput) (Role, error) {
	if err := checkRoleGrants(g, in.Permissions); err != nil {
		return Role{}, err
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx,
		`INSERT INTO public.roles (name, description) VALUES ($1, $2) RETURNING id`,
		in.Name, in.Description).Scan(&id); err != nil {
		return Role{}, err
	}
	if err := insertPermissions(ctx, tx, id, in.Permissions); err != nil {
		return Role{}, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Actor: actor, Action: "role.created", EntityType: "role", EntityID: id,
		Data: map[string]any{"name": in.Name, "permissions": permissionCodes(in.Permissions)},
	}); err != nil {
		return Role{}, err
	}
	return getRole(ctx, tx, id)
}

// DuplicateRole copies a role (built-in or custom) into a new custom role
// named name. Errors: ErrNotFound, ErrForbidden, *ValidationError,
// *EscalationError, ErrNameTaken.
func (s *Store) DuplicateRole(ctx context.Context, actor, id uuid.UUID, name string) (Role, error) {
	name = strings.TrimSpace(name)
	var r Role
	err := s.write(ctx, actor, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		src, err := getRole(ctx, tx, id)
		if err != nil {
			return err
		}
		in := RoleInput{Name: name, Description: src.Description, Permissions: src.Permissions}.Normalize()
		if errs := in.Validate(); len(errs) > 0 {
			return &ValidationError{Fields: errs}
		}
		r, err = createRole(ctx, tx, g, actor, in)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor: actor, Action: "role.duplicated", EntityType: "role", EntityID: r.ID,
			Data: map[string]any{"from_role_id": id.String()},
		})
	})
	return r, err
}

// UpdateRole replaces a custom role's name, description, and permissions
// if it is still at version. Every added, removed, or changed permission
// must be one the actor could grant. Errors: ErrNotFound, ErrForbidden,
// ErrBuiltinLocked, ErrVersionConflict, *ValidationError, *EscalationError,
// ErrSensitiveScope, ErrNameTaken.
func (s *Store) UpdateRole(ctx context.Context, actor, id uuid.UUID, version int32, in RoleInput) (Role, error) {
	in = in.Normalize()
	if errs := in.Validate(); len(errs) > 0 {
		return Role{}, &ValidationError{Fields: errs}
	}
	var r Role
	err := s.write(ctx, actor, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		cur, err := lockRole(ctx, tx, id)
		if err != nil {
			return err
		}
		if cur.Version != version {
			return ErrVersionConflict
		}

		// Changes in either direction need the permission: revoking what
		// one could not grant is an escalation too.
		old := map[authz.Permission]authz.DataScope{}
		for _, p := range cur.Permissions {
			old[p.Code] = p.DataScope
		}
		var changed []RolePermission
		for _, p := range in.Permissions {
			if ds, ok := old[p.Code]; !ok || ds != p.DataScope {
				changed = append(changed, RolePermission{p.Code, wider(ds, p.DataScope)})
			}
			delete(old, p.Code)
		}
		for code, ds := range old {
			changed = append(changed, RolePermission{code, ds})
		}
		if err := checkRoleGrants(g, changed); err != nil {
			return err
		}
		if err := checkSensitiveForRole(ctx, tx, id, in.Permissions); err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.roles SET name = $2, description = $3, version = version + 1, updated_at = now()
			 WHERE id = $1`, id, in.Name, in.Description); err != nil {
			return err
		}
		codes := make([]string, 0, len(in.Permissions))
		for _, p := range in.Permissions {
			codes = append(codes, string(p.Code))
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM public.role_permissions WHERE role_id = $1 AND permission_code <> ALL ($2)`, id, codes); err != nil {
			return err
		}
		if err := insertPermissions(ctx, tx, id, in.Permissions); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor: actor, Action: "role.updated", EntityType: "role", EntityID: id,
			Data: map[string]any{
				"before": permissionCodes(cur.Permissions), "after": permissionCodes(in.Permissions),
				"assigned_users": cur.AssignedUsers, "renamed": cur.Name != in.Name,
			},
		}); err != nil {
			return err
		}
		r, err = getRole(ctx, tx, id)
		return err
	})
	return r, err
}

// DeleteRole deletes an unassigned custom role. Errors: ErrNotFound,
// ErrForbidden, ErrBuiltinLocked, ErrInUse.
func (s *Store) DeleteRole(ctx context.Context, actor, id uuid.UUID) error {
	return s.write(ctx, actor, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		cur, err := lockRole(ctx, tx, id)
		if err != nil {
			return err
		}
		if cur.AssignedUsers > 0 {
			return ErrInUse
		}
		// Same rule as removing these permissions with UpdateRole.
		if err := checkRoleGrants(g, cur.Permissions); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM public.roles WHERE id = $1`, id)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" { // assigned meanwhile
			return ErrInUse
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor: actor, Action: "role.deleted", EntityType: "role", EntityID: id,
			Data: map[string]any{"name": cur.Name},
		})
	})
}

// lockRole reads a custom role FOR UPDATE.
func lockRole(ctx context.Context, tx db.Tx, id uuid.UUID) (Role, error) {
	var locked uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM public.roles WHERE id = $1 FOR UPDATE`, id).Scan(&locked)
	if errors.Is(err, db.ErrNoRows) {
		return Role{}, ErrNotFound
	}
	if err != nil {
		return Role{}, err
	}
	r, err := getRole(ctx, tx, id)
	if err != nil {
		return Role{}, err
	}
	if r.BuiltinKey != "" {
		return Role{}, ErrBuiltinLocked
	}
	return r, nil
}

func insertPermissions(ctx context.Context, tx db.Tx, role uuid.UUID, ps []RolePermission) error {
	if len(ps) == 0 {
		return nil
	}
	codes := make([]string, 0, len(ps))
	scopes := make([]string, 0, len(ps))
	for _, p := range ps {
		codes = append(codes, string(p.Code))
		scopes = append(scopes, string(p.DataScope))
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO public.role_permissions (role_id, permission_code, data_scope)
		SELECT $1, c, d FROM unnest($2::text[], $3::text[]) AS x (c, d)
		ON CONFLICT (tenant_id, role_id, permission_code)
		DO UPDATE SET data_scope = EXCLUDED.data_scope
		 WHERE public.role_permissions.data_scope IS DISTINCT FROM EXCLUDED.data_scope`,
		role, codes, scopes)
	return err
}

// checkRoleGrants: a role can be assigned anywhere later, so each
// permission put into (or taken out of) it must be grantable tenant-wide.
func checkRoleGrants(g authz.Grants, ps []RolePermission) error {
	var missing []authz.Permission
	for _, p := range ps {
		if !g.CanGrantInRole(p.Code, p.DataScope) {
			missing = append(missing, p.Code)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return &EscalationError{Permissions: missing}
	}
	return nil
}

// checkSensitiveForRole refuses sensitive permissions for a role that is
// assigned anywhere narrower than the whole tenant.
func checkSensitiveForRole(ctx context.Context, tx db.Tx, role uuid.UUID, ps []RolePermission) error {
	if !slices.ContainsFunc(ps, func(p RolePermission) bool {
		info, _ := authz.Lookup(p.Code)
		return info.Sensitive
	}) {
		return nil
	}
	var narrow bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM public.user_role_assignments
		                WHERE role_id = $1 AND NOT (scope_type = 'TENANT' AND department_mode = 'ALL'))`,
		role).Scan(&narrow); err != nil {
		return err
	}
	if narrow {
		return ErrSensitiveScope
	}
	return nil
}

func wider(a, b authz.DataScope) authz.DataScope {
	if a == authz.DataScopeAll || b == authz.DataScopeAll {
		return authz.DataScopeAll
	}
	return authz.DataScopeOwn
}

// ------------------------------------------------------------- assignments

const assignmentColumns = `a.id, a.user_id, coalesce(u.email, ''), coalesce(u.display_name, ''),
	a.role_id, r.name, r.builtin_key, a.scope_type, a.company_id, a.site_id, a.include_descendants,
	a.department_mode, a.department_id, a.created_by, a.created_at`

const assignmentFrom = ` FROM public.user_role_assignments a
	JOIN public.users u ON u.id = a.user_id
	JOIN public.roles r ON r.id = a.role_id`

func scanAssignment(row pgx.Row) (Assignment, error) {
	var (
		a                   Assignment
		builtin             *string
		scopeType, mode     string
		company, site, dept *uuid.UUID
	)
	err := row.Scan(&a.ID, &a.UserID, &a.UserEmail, &a.UserName, &a.RoleID, &a.RoleName, &builtin,
		&scopeType, &company, &site, &a.Scope.IncludeDescendants, &mode, &dept, &a.CreatedBy, &a.CreatedAt)
	a.RoleBuiltin = deref(builtin)
	a.Scope.Type = authz.ScopeType(scopeType)
	a.Scope.CompanyID = derefID(company)
	a.Scope.SiteID = derefID(site)
	a.Scope.DepartmentMode = authz.DepartmentMode(mode)
	a.Scope.DepartmentID = derefID(dept)
	return a, err
}

// ListAssignments returns the tenant's assignments, or only those of user
// when it is not nil.
func (s *Store) ListAssignments(ctx context.Context, user *uuid.UUID) ([]Assignment, error) {
	var out []Assignment
	err := s.read(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+assignmentColumns+assignmentFrom+`
			 WHERE $1::uuid IS NULL OR a.user_id = $1
			 ORDER BY lower(coalesce(u.display_name, u.email, '')), a.user_id, `+roleOrder+`, a.id`, user)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Assignment, error) { return scanAssignment(r) })
		return err
	})
	return out, err
}

func getAssignment(ctx context.Context, tx db.Tx, id uuid.UUID) (Assignment, error) {
	a, err := scanAssignment(tx.QueryRow(ctx, `SELECT `+assignmentColumns+assignmentFrom+` WHERE a.id = $1`, id))
	if errors.Is(err, db.ErrNoRows) {
		return Assignment{}, ErrNotFound
	}
	return a, err
}

// CheckAssignmentTx validates that g may grant roleID at rawScope inside tx
// and returns the resolved scope (with CompanyID populated for SITE scopes).
// Errors: *ValidationError, ErrSensitiveScope, *EscalationError.
func CheckAssignmentTx(ctx context.Context, tx db.Tx, g authz.Grants, roleID uuid.UUID, rawScope authz.Scope) (authz.Scope, error) {
	if errs := rawScope.Validate(); len(errs) > 0 {
		return authz.Scope{}, &ValidationError{Fields: FieldErrors(errs)}
	}
	scope, err := resolveScope(ctx, tx, rawScope)
	if err != nil {
		return authz.Scope{}, err
	}
	var roleOK bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.roles WHERE id = $1)`, roleID).Scan(&roleOK); err != nil {
		return authz.Scope{}, err
	}
	if !roleOK {
		return authz.Scope{}, invalid("role_id", "not_found")
	}
	perms, err := rolePermissions(ctx, tx, []uuid.UUID{roleID})
	if err != nil {
		return authz.Scope{}, err
	}
	var builtin *string
	if err := tx.QueryRow(ctx, `SELECT builtin_key FROM public.roles WHERE id = $1`, roleID).Scan(&builtin); err != nil {
		return authz.Scope{}, err
	}
	if err := checkAdminRole(g, deref(builtin)); err != nil {
		return authz.Scope{}, err
	}
	if err := checkAssignment(g, perms[roleID], scope); err != nil {
		return authz.Scope{}, err
	}
	return scope, nil
}

// CreateAssignmentTx inserts a role assignment inside an existing write
// transaction (which must already hold lock_tenant_authz and fresh grants g).
func CreateAssignmentTx(ctx context.Context, tx db.Tx, actor, userID, roleID uuid.UUID, g authz.Grants, rawScope authz.Scope) (Assignment, error) {
	scope, err := CheckAssignmentTx(ctx, tx, g, roleID, rawScope)
	if err != nil {
		return Assignment{}, err
	}
	var userOK bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.users WHERE id = $1)`, userID).Scan(&userOK); err != nil {
		return Assignment{}, err
	}
	if !userOK {
		return Assignment{}, invalid("user_id", "not_found")
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO public.user_role_assignments
		       (user_id, role_id, scope_type, company_id, site_id, include_descendants,
		        department_mode, department_id, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id`,
		userID, roleID, string(scope.Type), nullID(scope.CompanyID), nullID(scope.SiteID),
		scope.IncludeDescendants, string(scope.DepartmentMode), nullID(scope.DepartmentID), actor,
	).Scan(&id); err != nil {
		return Assignment{}, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Actor: actor, Action: "role_assignment.created", EntityType: "role_assignment", EntityID: id,
		Data: map[string]any{"user_id": userID.String(), "role_id": roleID.String(), "scope": scopeData(scope)},
	}); err != nil {
		return Assignment{}, err
	}
	return getAssignment(ctx, tx, id)
}

// CreateAssignment gives a role to a user at a scope. Errors: ErrForbidden,
// *ValidationError (unknown user, role, company, site, department, or a bad
// scope shape), ErrSensitiveScope, *EscalationError, ErrDuplicate.
func (s *Store) CreateAssignment(ctx context.Context, actor uuid.UUID, in AssignmentInput) (Assignment, error) {
	if errs := in.Scope.Validate(); len(errs) > 0 {
		return Assignment{}, &ValidationError{Fields: FieldErrors(errs)}
	}
	var a Assignment
	err := s.write(ctx, actor, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		var err error
		a, err = CreateAssignmentTx(ctx, tx, actor, in.UserID, in.RoleID, g, in.Scope)
		return err
	})
	return a, err
}

// DeleteAssignment removes an assignment the actor could have created.
// Errors: ErrNotFound, ErrForbidden, *EscalationError, ErrLastAdmin.
func (s *Store) DeleteAssignment(ctx context.Context, actor, id uuid.UUID) error {
	return s.write(ctx, actor, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		a, err := getAssignment(ctx, tx, id)
		if err != nil {
			return err
		}
		perms, err := rolePermissions(ctx, tx, []uuid.UUID{a.RoleID})
		if err != nil {
			return err
		}
		// Revoking is checked like granting, so a narrower role manager
		// cannot strip access it could never have given (e.g. an admin's).
		if err := checkAdminRole(g, a.RoleBuiltin); err != nil {
			return err
		}
		if err := checkGrants(g, perms[a.RoleID], a.Scope); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM public.user_role_assignments WHERE id = $1`, id); err != nil {
			return err
		}
		if a.RoleBuiltin == authz.BuiltinTenantAdmin && a.Scope.TenantWide() {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT public.tenant_has_active_admin(public.current_tenant_id())`).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrLastAdmin
			}
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor: actor, Action: "role_assignment.deleted", EntityType: "role_assignment", EntityID: id,
			Data: map[string]any{"user_id": a.UserID.String(), "role_id": a.RoleID.String(), "scope": scopeData(a.Scope)},
		})
	})
}

// resolveScope checks that the scope's records exist and fills CompanyID
// of a SITE scope from the site.
func resolveScope(ctx context.Context, tx db.Tx, sc authz.Scope) (authz.Scope, error) {
	switch sc.Type {
	case authz.ScopeCompany:
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.companies WHERE id = $1)`, sc.CompanyID).Scan(&ok); err != nil {
			return sc, err
		}
		if !ok {
			return sc, invalid("scope_id", "not_found")
		}
	case authz.ScopeSite:
		err := tx.QueryRow(ctx, `SELECT company_id FROM public.sites WHERE id = $1`, sc.SiteID).Scan(&sc.CompanyID)
		if errors.Is(err, db.ErrNoRows) {
			return sc, invalid("scope_id", "not_found")
		}
		if err != nil {
			return sc, err
		}
	}
	if sc.DepartmentMode == authz.DeptFixed {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.departments WHERE id = $1 AND company_id = $2)`,
			sc.DepartmentID, sc.CompanyID).Scan(&ok); err != nil {
			return sc, err
		}
		if !ok {
			// Unknown, or a department of another company (ADR-0016).
			return sc, invalid("department_id", "not_found")
		}
	}
	return sc, nil
}

// checkAssignment applies the sensitive-permission rule, then the
// escalation rule, to giving perms at scope.
func checkAssignment(g authz.Grants, perms []RolePermission, scope authz.Scope) error {
	if !scope.TenantWide() && slices.ContainsFunc(perms, func(p RolePermission) bool {
		info, _ := authz.Lookup(p.Code)
		return info.Sensitive
	}) {
		return ErrSensitiveScope
	}
	return checkGrants(g, perms, scope)
}

// checkAdminRole: only an Admin Tenant gives or takes the built-in Admin
// Tenant role. Otherwise a holder of a duplicate of it (every permission
// tenant-wide, so CanGrant passes) could promote itself into the Admin
// exception of authz.Grants.CanGrant.
func checkAdminRole(g authz.Grants, builtinKey string) error {
	if builtinKey == authz.BuiltinTenantAdmin && !g.IsTenantAdmin() {
		return &EscalationError{Permissions: []authz.Permission{}}
	}
	return nil
}

func checkGrants(g authz.Grants, perms []RolePermission, scope authz.Scope) error {
	var missing []authz.Permission
	for _, p := range perms {
		if !g.CanGrant(p.Code, p.DataScope, scope) {
			missing = append(missing, p.Code)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return &EscalationError{Permissions: missing}
	}
	return nil
}

// ------------------------------------------------------------------- users

// ListUsers returns the tenant's accounts for the assignment picker.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	var out []User
	err := s.read(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, coalesce(email, ''), coalesce(display_name, ''), status
			  FROM public.users
			 ORDER BY lower(coalesce(display_name, email, '')), id`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) {
			var u User
			err := r.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Status)
			return u, err
		})
		return err
	})
	return out, err
}

// ----------------------------------------------------------------- errors

// constraintErrors maps database rule violations (a race past the checks
// above, or the triggers) to the store's errors.
// Each lookup builds a fresh error, so no caller can change another
// request's ValidationError.
var constraintErrors = map[string]func() error{
	"roles_name_key":               func() error { return ErrNameTaken },
	"ura_assignment_key":           func() error { return ErrDuplicate },
	"roles_builtin_locked":         func() error { return ErrBuiltinLocked },
	"sensitive_needs_tenant_scope": func() error { return ErrSensitiveScope },
	"tenant_needs_admin":           func() error { return ErrLastAdmin },
	"ura_user_fk":                  func() error { return invalid("user_id", "not_found") },
	"ura_role_fk":                  func() error { return invalid("role_id", "not_found") },
	"ura_company_fk":               func() error { return invalid("scope_id", "not_found") },
	"ura_site_fk":                  func() error { return invalid("scope_id", "not_found") },
	"ura_department_fk":            func() error { return invalid("department_id", "not_found") },
}

func mapErr(err error) error {
	if err == nil {
		return nil
	}
	for _, known := range []error{ErrForbidden, ErrNotFound, ErrVersionConflict, ErrBuiltinLocked, ErrInUse,
		ErrEscalation, ErrSensitiveScope, ErrLastAdmin, ErrDuplicate, ErrInvalid, ErrNameTaken} {
		if errors.Is(err, known) {
			return err
		}
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "55P03", "40P01": // lock_not_available, deadlock_detected
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
		if mapped, ok := constraintErrors[pg.ConstraintName]; ok {
			return mapped()
		}
	}
	return fmt.Errorf("access: %w", err)
}

func nullID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
