// Package organization keeps the organization master data: companies, the
// site tree of each company, and departments (issue #5, ADR-0002, ADR-0017).
//
// The site tree rules are enforced by the database (migrations/
// 00003_organization.sql): a parent is in the same company, a move cannot
// create a cycle, and the site_paths closure table is rewritten by triggers
// in the same transaction as the change. This package maps those failures
// to the errors below and never writes site_paths itself.
package organization

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such record in this tenant.
	ErrNotFound = errors.New("organization: not found")
	// ErrCompanyNotFound: the company named in the input does not exist.
	ErrCompanyNotFound = errors.New("organization: company not found")
	// ErrCodeTaken: another record in the same scope already uses the code.
	ErrCodeTaken = errors.New("organization: code already used")
	// ErrVersionConflict: the record changed since the caller read it.
	ErrVersionConflict = errors.New("organization: record changed since it was read")
	// ErrInvalidParent: the parent site does not exist in the same company.
	ErrInvalidParent = errors.New("organization: parent site not found in this company")
	// ErrCycle: the new parent is the site itself or one of its descendants.
	ErrCycle = errors.New("organization: a site cannot move under itself or its descendants")
	// ErrInUse: other records still point at this one (child sites,
	// sites or departments of a company).
	ErrInUse = errors.New("organization: still referenced by other records")
	// ErrBusy: the change waited too long for a lock (another change to
	// the same site tree), or lost a deadlock. Safe to retry.
	ErrBusy = errors.New("organization: busy, try again")
)

// lockTimeout bounds how long a request waits for the site tree lock or a
// row lock, so a burst of tree changes cannot hold pool connections
// indefinitely.
const lockTimeout = "5s"

// Store reads and writes organization data, always through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

// inTx is db.InTx with a lock timeout for this transaction only.
func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "55P03", "40P01": // lock_not_available, deadlock_detected
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
	}
	return err
}

// lockSiteTree takes the per-company tree lock (public.sites_lock_for_change)
// before the statement that locks a sites row. Its triggers take it too,
// but only after the row lock, which can deadlock two concurrent moves.
func lockSiteTree(ctx context.Context, tx db.Tx, companyID uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT public.sites_lock_for_change($1)`, companyID)
	return err
}

// lockSiteTreeOf is lockSiteTree for an existing site. A plain SELECT
// takes no row lock; an unknown id locks nothing and the caller's
// statement reports not found.
func lockSiteTreeOf(ctx context.Context, tx db.Tx, siteID uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT public.sites_lock_for_change(company_id) FROM public.sites WHERE id = $1`, siteID)
	return err
}

// Company is a legal entity (PT) of the tenant.
type Company struct {
	ID        uuid.UUID
	Code      string
	Name      string
	IsActive  bool
	Version   int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Site is an office. ParentSiteID is nil for a root site.
type Site struct {
	ID           uuid.UUID
	CompanyID    uuid.UUID
	ParentSiteID *uuid.UUID
	Code         string
	Name         string
	IsActive     bool
	Version      int32
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Department belongs to one company.
type Department struct {
	ID        uuid.UUID
	CompanyID uuid.UUID
	Code      string
	Name      string
	IsActive  bool
	Version   int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ---------------------------------------------------------------- companies

const companyColumns = `id, code, name, is_active, version, created_at, updated_at`

func scanCompany(row pgx.Row) (Company, error) {
	var c Company
	err := row.Scan(&c.ID, &c.Code, &c.Name, &c.IsActive, &c.Version, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

// ListCompanies returns the companies in scope, ordered by code.
func (s *Store) ListCompanies(ctx context.Context, scope authz.Scoped) ([]Company, error) {
	cond, args := where(scope)
	var out []Company
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+companyColumns+` FROM public.companies WHERE `+cond+` ORDER BY code`, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Company, error) { return scanCompany(r) })
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("organization: list companies: %w", err)
	}
	return out, nil
}

// GetCompany returns one company in scope, else ErrNotFound.
func (s *Store) GetCompany(ctx context.Context, scope authz.Scoped, id uuid.UUID) (Company, error) {
	cond, args := where(scope, id)
	var c Company
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		c, err = scanCompany(tx.QueryRow(ctx, `SELECT `+companyColumns+` FROM public.companies WHERE id = $1 AND `+cond, args...))
		return err
	})
	return c, mapRead(err, "get company")
}

// CreateCompany inserts a company. Errors: ErrCodeTaken.
func (s *Store) CreateCompany(ctx context.Context, in CompanyInput) (Company, error) {
	in = in.Normalize()
	var c Company
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		c, err = scanCompany(tx.QueryRow(ctx, `
			INSERT INTO public.companies (code, name, is_active) VALUES ($1, $2, $3)
			RETURNING `+companyColumns, in.Code, in.Name, in.IsActive))
		return err
	})
	return c, mapWrite(err, "create company")
}

// UpdateCompany changes a company if it is still at version. Errors:
// ErrNotFound, ErrVersionConflict, ErrCodeTaken.
func (s *Store) UpdateCompany(ctx context.Context, id uuid.UUID, version int32, in CompanyInput) (Company, error) {
	in = in.Normalize()
	var c Company
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		c, err = scanCompany(tx.QueryRow(ctx, `
			UPDATE public.companies
			   SET code = $3, name = $4, is_active = $5, version = version + 1, updated_at = now()
			 WHERE id = $1 AND version = $2
			RETURNING `+companyColumns, id, version, in.Code, in.Name, in.IsActive))
		if errors.Is(err, db.ErrNoRows) {
			return missingOrConflict(ctx, tx, "companies", id)
		}
		return err
	})
	return c, mapWrite(err, "update company")
}

// DeleteCompany removes a company that has no sites or departments.
// Errors: ErrNotFound, ErrInUse.
func (s *Store) DeleteCompany(ctx context.Context, id uuid.UUID) error {
	return s.deleteRow(ctx, "companies", id)
}

// -------------------------------------------------------------------- sites

const siteColumns = `id, company_id, parent_site_id, code, name, is_active, version, created_at, updated_at`

func scanSite(row pgx.Row) (Site, error) {
	var x Site
	err := row.Scan(&x.ID, &x.CompanyID, &x.ParentSiteID, &x.Code, &x.Name, &x.IsActive, &x.Version, &x.CreatedAt, &x.UpdatedAt)
	return x, err
}

// ListSites returns every site of a company, ordered by code; the caller
// builds the tree from ParentSiteID. Errors: ErrCompanyNotFound.
func (s *Store) ListSites(ctx context.Context, scope authz.Scoped, companyID uuid.UUID) ([]Site, error) {
	cond, args := where(scope, companyID)
	var out []Site
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := companyExists(ctx, tx, companyID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+siteColumns+` FROM public.sites WHERE company_id = $1 AND `+cond+` ORDER BY code`, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Site, error) { return scanSite(r) })
		return err
	})
	if err != nil {
		if errors.Is(err, ErrCompanyNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("organization: list sites: %w", err)
	}
	return out, nil
}

// GetSite returns one site in scope, else ErrNotFound.
func (s *Store) GetSite(ctx context.Context, scope authz.Scoped, id uuid.UUID) (Site, error) {
	cond, args := where(scope, id)
	var x Site
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		x, err = scanSite(tx.QueryRow(ctx, `SELECT `+siteColumns+` FROM public.sites WHERE id = $1 AND `+cond, args...))
		return err
	})
	return x, mapRead(err, "get site")
}

// CreateSite inserts a site under in.ParentSiteID (nil for a root).
// Errors: ErrCompanyNotFound, ErrInvalidParent, ErrCodeTaken.
func (s *Store) CreateSite(ctx context.Context, companyID uuid.UUID, in SiteInput) (Site, error) {
	in = in.Normalize()
	var x Site
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		// Checked first so a missing company is not reported as a bad parent.
		if err := companyExists(ctx, tx, companyID); err != nil {
			return err
		}
		if err := lockSiteTree(ctx, tx, companyID); err != nil {
			return err
		}
		var err error
		x, err = scanSite(tx.QueryRow(ctx, `
			INSERT INTO public.sites (company_id, parent_site_id, code, name, is_active) VALUES ($1, $2, $3, $4, $5)
			RETURNING `+siteColumns, companyID, in.ParentSiteID, in.Code, in.Name, in.IsActive))
		return err
	})
	return x, mapWrite(err, "create site")
}

// UpdateSite changes a site if it is still at version. Changing
// ParentSiteID moves the site with its whole subtree; site_paths follows in
// the same transaction. Errors: ErrNotFound, ErrVersionConflict,
// ErrInvalidParent, ErrCycle, ErrCodeTaken.
func (s *Store) UpdateSite(ctx context.Context, id uuid.UUID, version int32, in SiteInput) (Site, error) {
	in = in.Normalize()
	var x Site
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := lockSiteTreeOf(ctx, tx, id); err != nil {
			return err
		}
		var err error
		x, err = scanSite(tx.QueryRow(ctx, `
			UPDATE public.sites
			   SET parent_site_id = $3, code = $4, name = $5, is_active = $6, version = version + 1, updated_at = now()
			 WHERE id = $1 AND version = $2
			RETURNING `+siteColumns, id, version, in.ParentSiteID, in.Code, in.Name, in.IsActive))
		if errors.Is(err, db.ErrNoRows) {
			return missingOrConflict(ctx, tx, "sites", id)
		}
		return err
	})
	return x, mapWrite(err, "update site")
}

// DeleteSite removes a site without child sites. Errors: ErrNotFound,
// ErrInUse.
func (s *Store) DeleteSite(ctx context.Context, id uuid.UUID) error {
	return s.deleteRow(ctx, "sites", id)
}

// SiteSubtree returns id and the ids of every site below it that are in
// scope, nearest first. id itself must be in scope.
// Errors: ErrNotFound.
func (s *Store) SiteSubtree(ctx context.Context, scope authz.Scoped, id uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		ids, err := SubtreeIDs(ctx, tx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		cond, args := where(scope, ids)
		rows, err := tx.Query(ctx, `SELECT id FROM public.sites WHERE id = ANY($1) AND `+cond, args...)
		if err != nil {
			return err
		}
		visible, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if !slices.Contains(visible, id) {
			return ErrNotFound
		}
		// Keep the nearest-first order of ids.
		out = slices.DeleteFunc(ids, func(x uuid.UUID) bool { return !slices.Contains(visible, x) })
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("organization: site subtree: %w", err)
	}
	return out, nil
}

// SubtreeIDs returns the given sites plus every site below them, without
// duplicates, nearest first. It runs inside the caller's transaction, so
// authorization (#9, #10) can expand a role assignment "with descendants"
// into the list of sites used in `site_id = ANY($1)` filters. Unknown ids
// (or ids of another tenant, hidden by RLS) contribute nothing.
func SubtreeIDs(ctx context.Context, tx db.Tx, roots []uuid.UUID) ([]uuid.UUID, error) {
	if len(roots) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT descendant_id
		  FROM public.site_paths
		 WHERE ancestor_id = ANY ($1)
		 GROUP BY descendant_id
		 ORDER BY min(depth), descendant_id`, roots)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// -------------------------------------------------------------- departments

const departmentColumns = `id, company_id, code, name, is_active, version, created_at, updated_at`

func scanDepartment(row pgx.Row) (Department, error) {
	var d Department
	err := row.Scan(&d.ID, &d.CompanyID, &d.Code, &d.Name, &d.IsActive, &d.Version, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

// ListDepartments returns every department of a company, ordered by code.
// Errors: ErrCompanyNotFound.
func (s *Store) ListDepartments(ctx context.Context, scope authz.Scoped, companyID uuid.UUID) ([]Department, error) {
	cond, args := where(scope, companyID)
	var out []Department
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := companyExists(ctx, tx, companyID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+departmentColumns+` FROM public.departments WHERE company_id = $1 AND `+cond+` ORDER BY code`, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Department, error) { return scanDepartment(r) })
		return err
	})
	if err != nil {
		if errors.Is(err, ErrCompanyNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("organization: list departments: %w", err)
	}
	return out, nil
}

// GetDepartment returns one department in scope, else ErrNotFound.
func (s *Store) GetDepartment(ctx context.Context, scope authz.Scoped, id uuid.UUID) (Department, error) {
	cond, args := where(scope, id)
	var d Department
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		d, err = scanDepartment(tx.QueryRow(ctx, `SELECT `+departmentColumns+` FROM public.departments WHERE id = $1 AND `+cond, args...))
		return err
	})
	return d, mapRead(err, "get department")
}

// CreateDepartment inserts a department. Errors: ErrCompanyNotFound,
// ErrCodeTaken.
func (s *Store) CreateDepartment(ctx context.Context, companyID uuid.UUID, in DepartmentInput) (Department, error) {
	in = in.Normalize()
	var d Department
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		d, err = scanDepartment(tx.QueryRow(ctx, `
			INSERT INTO public.departments (company_id, code, name, is_active) VALUES ($1, $2, $3, $4)
			RETURNING `+departmentColumns, companyID, in.Code, in.Name, in.IsActive))
		return err
	})
	return d, mapWrite(err, "create department")
}

// UpdateDepartment changes a department if it is still at version.
// Errors: ErrNotFound, ErrVersionConflict, ErrCodeTaken.
func (s *Store) UpdateDepartment(ctx context.Context, id uuid.UUID, version int32, in DepartmentInput) (Department, error) {
	in = in.Normalize()
	var d Department
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		d, err = scanDepartment(tx.QueryRow(ctx, `
			UPDATE public.departments
			   SET code = $3, name = $4, is_active = $5, version = version + 1, updated_at = now()
			 WHERE id = $1 AND version = $2
			RETURNING `+departmentColumns, id, version, in.Code, in.Name, in.IsActive))
		if errors.Is(err, db.ErrNoRows) {
			return missingOrConflict(ctx, tx, "departments", id)
		}
		return err
	})
	return d, mapWrite(err, "update department")
}

// DeleteDepartment removes a department. Errors: ErrNotFound, ErrInUse.
func (s *Store) DeleteDepartment(ctx context.Context, id uuid.UUID) error {
	return s.deleteRow(ctx, "departments", id)
}

// ------------------------------------------------------------------ helpers

// tables is the closed set deleteRow and missingOrConflict accept, so a
// table name is never built from input.
var tables = map[string]string{
	"companies":   `public.companies`,
	"sites":       `public.sites`,
	"departments": `public.departments`,
}

func tableName(table string) string {
	name, ok := tables[table]
	if !ok {
		panic("organization: unknown table " + table)
	}
	return name
}

func (s *Store) deleteRow(ctx context.Context, table string, id uuid.UUID) error {
	name := tableName(table)
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if table == "sites" {
			if err := lockSiteTreeOf(ctx, tx, id); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `DELETE FROM `+name+` WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	var pg *pgconn.PgError
	switch {
	case err == nil, errors.Is(err, ErrNotFound):
		return err
	case errors.As(err, &pg) && pg.Code == "23503": // foreign_key_violation
		return ErrInUse
	default:
		return fmt.Errorf("organization: delete %s: %w", table, err)
	}
}

// missingOrConflict explains an UPDATE ... WHERE id AND version that hit no
// row: the record is gone, or it moved on to another version.
func missingOrConflict(ctx context.Context, tx db.Tx, table string, id uuid.UUID) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+tableName(table)+` WHERE id = $1)`, id).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrVersionConflict
	}
	return ErrNotFound
}

func companyExists(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.companies WHERE id = $1)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrCompanyNotFound
	}
	return nil
}

func mapRead(err error, op string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, db.ErrNoRows):
		return ErrNotFound
	default:
		return fmt.Errorf("organization: %s: %w", op, err)
	}
}

// constraintErrors maps the constraints a write can trip to the error the
// caller can act on. Anything else is unexpected (input is validated before
// it reaches the database) and comes back wrapped as is.
var constraintErrors = map[string]error{
	"companies_code_key":     ErrCodeTaken,
	"sites_code_key":         ErrCodeTaken,
	"departments_code_key":   ErrCodeTaken,
	"sites_company_fk":       ErrCompanyNotFound,
	"departments_company_fk": ErrCompanyNotFound,
	"sites_parent_fk":        ErrInvalidParent,
	"sites_not_own_parent":   ErrCycle,
	"sites_no_cycle":         ErrCycle,
}

func mapWrite(err error, op string) error {
	if err == nil {
		return nil
	}
	for _, known := range []error{ErrNotFound, ErrVersionConflict, ErrCompanyNotFound, ErrBusy} {
		if errors.Is(err, known) {
			return known
		}
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		if mapped, ok := constraintErrors[pg.ConstraintName]; ok {
			return mapped
		}
	}
	return fmt.Errorf("organization: %s: %w", op, err)
}
