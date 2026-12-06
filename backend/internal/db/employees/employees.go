// Package employees keeps the employee master data and its one-to-one link
// to login accounts (issue #7, spec 3.7, ADR-0014).
//
// Employee records are personal data: never put names or employee numbers in
// errors or logs. Employees are deactivated, never deleted.
//
// The link (users.employee_id) and a linked employee's department decide
// what a FOLLOW_EMPLOYEE role assignment covers (#10), so every write runs
// under public.lock_tenant_authz with the actor's rights re-read from the
// database. Every change writes an audit row (internal/db/audit) in the same
// transaction, with ids and field names only, never names or numbers.
//
// Nothing cached depends on the link yet. If #10 puts the employee's
// department into cached grants, invalidate them after these writes.
package employees

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

var (
	// ErrNotFound: no such employee in this tenant.
	ErrNotFound = errors.New("employees: not found")
	// ErrForbidden: the actor lacks the permission for this change.
	ErrForbidden = errors.New("employees: forbidden")
	// ErrCompanyNotFound, ErrSiteNotFound, ErrDepartmentNotFound: the record
	// named in the input does not exist in the employee's company.
	ErrCompanyNotFound    = errors.New("employees: company not found")
	ErrSiteNotFound       = errors.New("employees: site not found in this company")
	ErrDepartmentNotFound = errors.New("employees: department not found in this company")
	// ErrNumberTaken: the company already uses this employee number.
	ErrNumberTaken = errors.New("employees: employee number already used")
	// ErrVersionConflict: the record changed since the caller read it.
	ErrVersionConflict = errors.New("employees: record changed since it was read")
	// ErrInactive: a deactivated employee cannot be picked for anything new.
	ErrInactive = errors.New("employees: employee is not active")
	// ErrUserNotFound: no such user in this tenant.
	ErrUserNotFound = errors.New("employees: user not found")
	// ErrUserInactive: a disabled account cannot be linked.
	ErrUserInactive = errors.New("employees: user is disabled")
	// ErrEmployeeLinked: the employee already has another account.
	ErrEmployeeLinked = errors.New("employees: employee already linked to an account")
	// ErrUserLinked: the account already belongs to another employee.
	ErrUserLinked = errors.New("employees: account already linked to an employee")
	// ErrBusy: waited too long for a lock or lost a deadlock. Safe to retry.
	ErrBusy = errors.New("employees: busy, try again")
)

const (
	lockTimeout = "5s"
	// DefaultLimit and MaxLimit bound one page of List.
	DefaultLimit = 50
	MaxLimit     = 200
)

// Employee is one person. UserID is nil when no account is linked.
type Employee struct {
	ID           uuid.UUID
	CompanyID    uuid.UUID
	SiteID       uuid.UUID
	DepartmentID uuid.UUID
	EmployeeNo   string
	Name         string
	Position     string
	IsActive     bool
	Version      int32
	CreatedAt    time.Time
	UpdatedAt    time.Time

	UserID    *uuid.UUID
	UserEmail string
	UserName  string
}

// User is an account that can still be linked.
type User struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
}

// Filter narrows List. The zero value lists everyone, first page.
type Filter struct {
	CompanyID uuid.UUID // uuid.Nil: every company
	Active    *bool     // nil: both
	Query     string    // part of the name or employee number
	After     uuid.UUID // cursor: the last id of the previous page
	Limit     int       // 0: DefaultLimit; capped at MaxLimit
}

// Page is one page of employees; Next is the cursor of the following page,
// nil on the last one.
type Page struct {
	Items []Employee
	Next  *uuid.UUID
}

// Store reads and writes employees, always through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

const selectEmployee = `
SELECT e.id, e.company_id, e.site_id, e.department_id, e.employee_no, e.name, e.position,
       e.is_active, e.version, e.created_at, e.updated_at,
       u.id, coalesce(u.email, ''), coalesce(u.display_name, '')
  FROM public.employees e
  LEFT JOIN public.users u ON u.tenant_id = e.tenant_id AND u.employee_id = e.id`

func scanEmployee(row pgx.Row) (Employee, error) {
	var e Employee
	err := row.Scan(&e.ID, &e.CompanyID, &e.SiteID, &e.DepartmentID, &e.EmployeeNo, &e.Name, &e.Position,
		&e.IsActive, &e.Version, &e.CreatedAt, &e.UpdatedAt, &e.UserID, &e.UserEmail, &e.UserName)
	return e, err
}

func get(ctx context.Context, tx db.Tx, id uuid.UUID) (Employee, error) {
	e, err := scanEmployee(tx.QueryRow(ctx, selectEmployee+` WHERE e.id = $1`, id))
	if errors.Is(err, db.ErrNoRows) {
		return Employee{}, ErrNotFound
	}
	return e, err
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// List returns the employees in scope (authz.Filter over Data("e")) ordered
// by name, one page at a time. Search and cursor stay inside scope.
func (s *Store) List(ctx context.Context, scope authz.Scoped, f Filter) (Page, error) {
	limit := f.Limit
	switch {
	case limit <= 0:
		limit = DefaultLimit
	case limit > MaxLimit:
		limit = MaxLimit
	}

	// Only the filters in use go into the query. The cursor follows the
	// cursor row's current name, so a rename between two pages can skip or
	// repeat rows.
	var where []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where = append(where, scope.SQL(arg))
	if f.CompanyID != uuid.Nil {
		where = append(where, "e.company_id = "+arg(f.CompanyID))
	}
	if f.Active != nil {
		where = append(where, "e.is_active = "+arg(*f.Active))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		p := arg("%" + likeEscaper.Replace(q) + "%")
		where = append(where, "(e.name ILIKE "+p+" OR e.employee_no ILIKE "+p+")")
	}
	if f.After != uuid.Nil {
		where = append(where, "(e.name, e.id) > (SELECT e.name, e.id FROM public.employees e WHERE e.id = "+arg(f.After)+" AND "+scope.SQL(arg)+")")
	}
	query := selectEmployee
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY e.name, e.id LIMIT " + arg(limit+1)

	var page Page
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		page.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Employee, error) { return scanEmployee(r) })
		return err
	})
	if err != nil {
		return Page{}, mapErr(err, "list")
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := page.Items[limit-1].ID
		page.Next = &next
	}
	return page, nil
}

// Get returns one employee in scope, else ErrNotFound.
func (s *Store) Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (Employee, error) {
	args := []any{id}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var e Employee
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		e, err = scanEmployee(tx.QueryRow(ctx, selectEmployee+` WHERE e.id = $1 AND `+cond, args...))
		if errors.Is(err, db.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return e, mapErr(err, "get")
}

// Data names where an employee sits, for authz.Filter: the site they work at,
// their department, and themselves as owner. alias is the employees table in
// the query.
func Data(alias string) authz.DataType {
	return authz.DataType{
		Companies:  []string{alias + ".company_id"},
		Sites:      []string{alias + ".site_id"},
		Department: alias + ".department_id",
		Owner:      alias + ".id = {me}",
	}
}

// Record is the same for one employee.
func (e Employee) Record() authz.Record {
	return record(e.CompanyID, e.SiteID, e.DepartmentID, e.ID)
}

func record(company, site, department, self uuid.UUID) authz.Record {
	return authz.Record{
		CompanyIDs: []uuid.UUID{company}, SiteIDs: []uuid.UUID{site},
		DepartmentID: department, OwnerEmployeeIDs: []uuid.UUID{self},
	}
}

// LinkableUsers lists active accounts without an employee.
func (s *Store) LinkableUsers(ctx context.Context) ([]User, error) {
	var out []User
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, coalesce(email, ''), coalesce(display_name, '')
			  FROM public.users
			 WHERE employee_id IS NULL AND status = 'active'
			 ORDER BY lower(coalesce(display_name, email, '')), id`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[User])
		return err
	})
	if err != nil {
		return nil, mapErr(err, "linkable users")
	}
	return out, nil
}

// write runs a change under the tenant's authorization lock with the actor's
// grants read fresh from the database. allowed is the coarse check; fn checks
// the records it touches.
func (s *Store) write(ctx context.Context, actor uuid.UUID, allowed func(authz.Grants) bool,
	fn func(ctx context.Context, tx db.Tx, g authz.Grants) error,
) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return fmt.Errorf("set lock timeout: %w", err)
		}
		if _, err := tx.Exec(ctx, `SELECT public.lock_tenant_authz(public.current_tenant_id())`); err != nil {
			return fmt.Errorf("lock tenant authz: %w", err)
		}
		g, err := access.LoadGrants(ctx, tx, actor)
		if err != nil {
			return fmt.Errorf("actor grants: %w", err)
		}
		if !allowed(g) {
			return ErrForbidden
		}
		return fn(ctx, tx, g)
	})
}

// Create adds an employee to a company; the actor needs masterdata.manage
// where the employee will sit. Errors: ErrForbidden,
// ErrCompanyNotFound, ErrSiteNotFound, ErrDepartmentNotFound,
// ErrNumberTaken.
func (s *Store) Create(ctx context.Context, actor, companyID uuid.UUID, in Input) (Employee, error) {
	var e Employee
	err := s.write(ctx, actor, canManage, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		var err error
		e, err = CreateIn(ctx, tx, g, actor, companyID, in)
		return err
	})
	return e, mapErr(err, "create")
}

// CreateIn is Create inside a transaction the caller owns, for work that
// must commit together with other rows (bulk import). g are the actor's
// grants as loaded by the caller under the tenant authorization lock (see
// write), and the caller sets lock_timeout. Errors are those of Create.
func CreateIn(ctx context.Context, tx db.Tx, g authz.Grants, actor, companyID uuid.UUID, in Input) (Employee, error) {
	in = in.Normalize()
	e, err := createIn(ctx, tx, g, actor, companyID, in)
	return e, mapErr(err, "create")
}

func createIn(ctx context.Context, tx db.Tx, g authz.Grants, actor, companyID uuid.UUID, in Input) (Employee, error) {
	if !canManage(g) {
		return Employee{}, ErrForbidden
	}
	// Before any lookup, so a refusal says nothing about what exists.
	if !g.Can(authz.MasterdataManage, record(companyID, in.SiteID, in.DepartmentID, uuid.Nil)) {
		return Employee{}, ErrForbidden
	}
	// Checked first so a missing company is not reported as a bad site.
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.companies WHERE id = $1)`, companyID).Scan(&exists); err != nil {
		return Employee{}, err
	}
	if !exists {
		return Employee{}, ErrCompanyNotFound
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO public.employees (company_id, site_id, department_id, employee_no, name, position, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		companyID, in.SiteID, in.DepartmentID, in.EmployeeNo, in.Name, in.Position, in.IsActive,
	).Scan(&id); err != nil {
		return Employee{}, err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		Actor: actor, Action: "employee.created", EntityType: "employee", EntityID: id,
		Data: map[string]any{
			"company_id": companyID.String(), "site_id": in.SiteID.String(), "department_id": in.DepartmentID.String(),
		},
	}); err != nil {
		return Employee{}, err
	}
	return get(ctx, tx, id)
}

// Update replaces the editable fields if the record is still at version.
// Deactivating (is_active false) is how an employee leaves; the account
// link stays, and a deactivated employee gives it no department (#10).
//
// Changing the department or active state of an employee with an account
// changes that account's access, so it also needs user.manage.
//
// Errors: ErrForbidden, ErrNotFound, ErrVersionConflict, ErrSiteNotFound,
// ErrDepartmentNotFound, ErrNumberTaken.
func (s *Store) Update(ctx context.Context, actor, id uuid.UUID, version int32, in Input) (Employee, error) {
	in = in.Normalize()
	var e Employee
	err := s.write(ctx, actor, canManage, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		cur, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		// Both where the employee is now (outside it: not found) and where
		// the change puts them must be covered.
		if !g.Can(authz.MasterdataManage, cur.Record()) {
			return ErrNotFound
		}
		if !g.Can(authz.MasterdataManage, record(cur.CompanyID, in.SiteID, in.DepartmentID, cur.ID)) {
			return ErrForbidden
		}
		if cur.Version != version {
			return ErrVersionConflict
		}
		if cur.UserID != nil && (cur.DepartmentID != in.DepartmentID || cur.IsActive != in.IsActive) {
			if !g.HasTenantWide(authz.UserManage, authz.DataScopeAll) {
				return ErrForbidden
			}
			if err := checkAccessChange(ctx, tx, g, actor, *cur.UserID); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `
			UPDATE public.employees
			   SET site_id = $3, department_id = $4, employee_no = $5, name = $6, position = $7,
			       is_active = $8, version = version + 1, updated_at = now()
			 WHERE id = $1 AND version = $2`,
			id, version, in.SiteID, in.DepartmentID, in.EmployeeNo, in.Name, in.Position, in.IsActive)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrVersionConflict
		}
		// Names of the changed fields only: the values are personal data.
		var fields []string
		for _, c := range []struct {
			name    string
			changed bool
		}{
			{"site_id", cur.SiteID != in.SiteID},
			{"department_id", cur.DepartmentID != in.DepartmentID},
			{"employee_no", cur.EmployeeNo != in.EmployeeNo},
			{"name", cur.Name != in.Name},
			{"position", cur.Position != in.Position},
			{"is_active", cur.IsActive != in.IsActive},
		} {
			if c.changed {
				fields = append(fields, c.name)
			}
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor: actor, Action: "employee.updated", EntityType: "employee", EntityID: id,
			Data: map[string]any{"fields": fields},
		}); err != nil {
			return err
		}
		e, err = get(ctx, tx, id)
		return err
	})
	return e, mapErr(err, "update")
}

// checkAccessChange guards a change to which employee an account follows
// (link, unlink, or the linked employee's department or active state). That
// changes what the account's FOLLOW_EMPLOYEE and "only my own" grants
// reach, so the actor must be able to give those grants (spec 3.9, no
// escalation; the same rule as revoking an assignment). On their own
// account the actor needs them for all data, or relinking would hand them
// another person's records.
func checkAccessChange(ctx context.Context, tx db.Tx, g authz.Grants, actor, user uuid.UUID) error {
	target, err := access.LoadGrants(ctx, tx, user)
	if err != nil {
		return fmt.Errorf("account grants: %w", err)
	}
	for _, x := range target.All() {
		if x.Scope.DepartmentMode != authz.DeptFollowEmployee && x.DataScope != authz.DataScopeOwn {
			continue
		}
		ds := x.DataScope
		if actor == user {
			ds = authz.DataScopeAll
		}
		if !g.CanGrant(x.Permission, ds, x.Scope) {
			return ErrForbidden
		}
	}
	return nil
}

// Link ties an active employee to an active account, one-to-one. Linking
// the same pair again changes nothing. Needs user.manage, and the actor
// must pass checkAccessChange. Errors: ErrForbidden, ErrNotFound,
// ErrInactive, ErrUserNotFound, ErrUserInactive, ErrEmployeeLinked,
// ErrUserLinked.
func (s *Store) Link(ctx context.Context, actor, employeeID, userID uuid.UUID) (Employee, error) {
	var e Employee
	err := s.write(ctx, actor, canLink, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		cur, err := get(ctx, tx, employeeID)
		if err != nil {
			return err
		}
		// An existing link stays valid even after deactivation.
		if cur.UserID != nil && *cur.UserID == userID {
			e = cur
			return nil
		}
		if err := LockActive(ctx, tx, employeeID); err != nil {
			return err
		}
		if cur.UserID != nil {
			return ErrEmployeeLinked
		}
		// Status changes take the same tenant lock (users_lock_on_status).
		var status string
		var linked *uuid.UUID
		err = tx.QueryRow(ctx, `SELECT status, employee_id FROM public.users WHERE id = $1`, userID).Scan(&status, &linked)
		switch {
		case errors.Is(err, db.ErrNoRows):
			return ErrUserNotFound
		case err != nil:
			return err
		case status != "active":
			return ErrUserInactive
		case linked != nil:
			return ErrUserLinked
		}
		if err := checkAccessChange(ctx, tx, g, actor, userID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE public.users SET employee_id = $2, updated_at = now()
			 WHERE id = $1 AND employee_id IS NULL`, userID, employeeID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrUserLinked
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor: actor, Action: "employee.linked", EntityType: "employee", EntityID: employeeID,
			Data: map[string]any{"user_id": userID.String()},
		}); err != nil {
			return err
		}
		e, err = get(ctx, tx, employeeID)
		return err
	})
	return e, mapErr(err, "link")
}

// Unlink removes the account link, if there is one. Needs user.manage, and
// the actor must pass checkAccessChange. Errors: ErrForbidden, ErrNotFound.
func (s *Store) Unlink(ctx context.Context, actor, employeeID uuid.UUID) error {
	err := s.write(ctx, actor, canLink, func(ctx context.Context, tx db.Tx, g authz.Grants) error {
		cur, err := get(ctx, tx, employeeID)
		if err != nil || cur.UserID == nil {
			return err
		}
		if err := checkAccessChange(ctx, tx, g, actor, *cur.UserID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `
			UPDATE public.users SET employee_id = NULL, updated_at = now() WHERE employee_id = $1`, employeeID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor: actor, Action: "employee.unlinked", EntityType: "employee", EntityID: employeeID,
			Data: map[string]any{"user_id": cur.UserID.String()},
		})
	})
	return mapErr(err, "unlink")
}

// LockActive is the check for every NEW reference to an employee (account
// link here; asset custodian and WO labor later): it fails for an unknown or
// deactivated employee and holds the row until the caller's transaction
// ends, so the employee cannot be deactivated in between. Existing
// references to deactivated employees stay valid. A transaction that also
// needs public.lock_tenant_authz must take it BEFORE calling this, or it
// can deadlock with Update. Errors: ErrNotFound,
// ErrInactive.
func LockActive(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	var active bool
	err := tx.QueryRow(ctx, `SELECT is_active FROM public.employees WHERE id = $1 FOR SHARE`, id).Scan(&active)
	switch {
	case errors.Is(err, db.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return err
	case !active:
		return ErrInactive
	}
	return nil
}

var constraintErrors = map[string]error{
	"employees_no_key":        ErrNumberTaken,
	"employees_company_fk":    ErrCompanyNotFound,
	"employees_site_fk":       ErrSiteNotFound,
	"employees_department_fk": ErrDepartmentNotFound,
	"users_employee_key":      ErrEmployeeLinked,
}

var knownErrors = []error{
	ErrNotFound, ErrForbidden, ErrCompanyNotFound, ErrVersionConflict, ErrInactive,
	ErrUserNotFound, ErrUserInactive, ErrEmployeeLinked, ErrUserLinked,
}

// mapErr turns database failures into the errors above. PgError's message
// names the constraint but not the row values (those are in Detail, which
// Error() leaves out), so wrapping it does not put personal data in logs.
func mapErr(err error, op string) error {
	if err == nil {
		return nil
	}
	for _, known := range knownErrors {
		if errors.Is(err, known) {
			return known
		}
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		if pg.Code == "55P03" || pg.Code == "40P01" { // lock_not_available, deadlock_detected
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
		if mapped, ok := constraintErrors[pg.ConstraintName]; ok {
			return mapped
		}
	}
	return fmt.Errorf("employees: %s: %w", op, err)
}

func canManage(g authz.Grants) bool { return g.Has(authz.MasterdataManage) }

// canLink: account links stay a tenant-wide user.manage action.
func canLink(g authz.Grants) bool { return g.HasTenantWide(authz.UserManage, authz.DataScopeAll) }
