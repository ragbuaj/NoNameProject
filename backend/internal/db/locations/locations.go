// Package locations keeps the location tree of each site (issue #6, ADR-0002,
// ADR-0014): buildings, floors, rooms, areas and warehouses.
//
// The tree rules are enforced by the database (migrations/00007_locations.sql):
// a parent is in the same site, a move cannot create a cycle, and
// warehouse_location_id follows the tree. This package maps those failures to
// the errors below and never writes the derived column. docs/lokasi.md says
// what asset (#12) and stock (#22) code must respect.
package locations

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such location in scope.
	ErrNotFound = errors.New("locations: not found")
	// ErrSiteNotFound: the site named in the input is not there (or not in
	// scope).
	ErrSiteNotFound = errors.New("locations: site not found")
	// ErrCodeTaken: another location of the site already uses the code.
	ErrCodeTaken = errors.New("locations: code already used")
	// ErrVersionConflict: the record changed since the caller read it.
	ErrVersionConflict = errors.New("locations: record changed since it was read")
	// ErrInvalidParent: the parent does not exist in the same site.
	ErrInvalidParent = errors.New("locations: parent location not found in this site")
	// ErrCycle: the new parent is the location itself or one of its
	// descendants.
	ErrCycle = errors.New("locations: a location cannot move under itself or its descendants")
	// ErrTooDeep: the tree would pass the depth limit.
	ErrTooDeep = errors.New("locations: tree too deep")
	// ErrInUse: other records still point at this one (child locations; later
	// assets and stock).
	ErrInUse = errors.New("locations: still referenced by other records")
	// ErrBusy: the change waited too long for a lock or lost a deadlock.
	// Safe to retry.
	ErrBusy = errors.New("locations: busy, try again")
)

// Data places a location row for authorization (docs/authz.md): it belongs to
// its site and has no department or owner (spec 3.9).
var Data = authz.DataType{Companies: []string{"company_id"}, Sites: []string{"site_id"}}

// SiteData places the sites row a location is created under (see GetSite).
var SiteData = authz.DataType{Companies: []string{"company_id"}, Sites: []string{"id"}}

// Location is one place. WarehouseID is the nearest GUDANG at or above it;
// nil means it cannot hold stock.
type Location struct {
	ID               uuid.UUID
	CompanyID        uuid.UUID
	SiteID           uuid.UUID
	ParentLocationID *uuid.UUID
	Type             string
	WarehouseID      *uuid.UUID
	Code             string
	Name             string
	IsActive         bool
	Version          int32
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Record places a location for authorization.
func (l Location) Record() authz.Record {
	return authz.Record{CompanyIDs: []uuid.UUID{l.CompanyID}, SiteIDs: []uuid.UUID{l.SiteID}}
}

// Site is the site a location lives in, as far as authorization cares.
type Site struct {
	ID        uuid.UUID
	CompanyID uuid.UUID
}

// Record places a location of this site for authorization.
func (s Site) Record() authz.Record {
	return authz.Record{CompanyIDs: []uuid.UUID{s.CompanyID}, SiteIDs: []uuid.UUID{s.ID}}
}

// lockTimeout bounds how long a request waits for the tree lock or a row lock.
const lockTimeout = "5s"

// Store reads and writes locations, always through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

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

// lockTreeOf takes the tree lock of an existing location's site before any
// row lock. An unknown id locks nothing and the caller's statement reports
// not found.
func lockTreeOf(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT public.locations_lock_for_change(site_id) FROM public.locations WHERE id = $1`, id)
	return err
}

const columns = `id, company_id, site_id, parent_location_id, type, warehouse_location_id, code, name, is_active, version, created_at, updated_at`

func scan(row pgx.Row) (Location, error) {
	var l Location
	err := row.Scan(&l.ID, &l.CompanyID, &l.SiteID, &l.ParentLocationID, &l.Type, &l.WarehouseID,
		&l.Code, &l.Name, &l.IsActive, &l.Version, &l.CreatedAt, &l.UpdatedAt)
	return l, err
}

// where renders scope into a WHERE condition after the given arguments.
func where(scope authz.Scoped, args ...any) (string, []any) {
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	return cond, args
}

// GetSite returns the site if it is in scope (built from SiteData), else
// ErrSiteNotFound. It lets location permissions work without org.read.
func (s *Store) GetSite(ctx context.Context, scope authz.Scoped, id uuid.UUID) (Site, error) {
	cond, args := where(scope, id)
	var x Site
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, company_id FROM public.sites WHERE id = $1 AND `+cond, args...).Scan(&x.ID, &x.CompanyID)
	})
	switch {
	case errors.Is(err, db.ErrNoRows):
		return Site{}, ErrSiteNotFound
	case err != nil:
		return Site{}, fmt.Errorf("locations: get site: %w", err)
	}
	return x, nil
}

// ListLocations returns the locations of a site that are in scope, ordered by
// code; the caller builds the tree from ParentLocationID.
func (s *Store) ListLocations(ctx context.Context, scope authz.Scoped, siteID uuid.UUID) ([]Location, error) {
	cond, args := where(scope, siteID)
	var out []Location
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+columns+` FROM public.locations WHERE site_id = $1 AND `+cond+` ORDER BY code`, args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Location, error) { return scan(r) })
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("locations: list: %w", err)
	}
	return out, nil
}

// GetLocation returns one location in scope, else ErrNotFound.
func (s *Store) GetLocation(ctx context.Context, scope authz.Scoped, id uuid.UUID) (Location, error) {
	cond, args := where(scope, id)
	var l Location
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		l, err = scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM public.locations WHERE id = $1 AND `+cond, args...))
		return err
	})
	switch {
	case errors.Is(err, db.ErrNoRows):
		return Location{}, ErrNotFound
	case err != nil:
		return Location{}, fmt.Errorf("locations: get: %w", err)
	}
	return l, nil
}

// CreateLocation inserts a location in a site. Errors: ErrSiteNotFound,
// ErrInvalidParent, ErrTooDeep, ErrCodeTaken, ErrBusy.
func (s *Store) CreateLocation(ctx context.Context, siteID uuid.UUID, in Input) (Location, error) {
	var l Location
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		l, err = CreateIn(ctx, tx, siteID, in)
		return err
	})
	return l, mapWrite(err, "create")
}

// CreateIn is CreateLocation inside a transaction the caller owns, for work
// that must commit together with other rows (bulk import). The caller sets
// lock_timeout. Errors are the ones of CreateLocation, already mapped.
func CreateIn(ctx context.Context, tx db.Tx, siteID uuid.UUID, in Input) (Location, error) {
	in = in.Normalize()
	if _, err := tx.Exec(ctx, `SELECT public.locations_lock_for_change($1)`, siteID); err != nil {
		return Location{}, mapWrite(err, "create")
	}
	l, err := scan(tx.QueryRow(ctx, `
		INSERT INTO public.locations (company_id, site_id, parent_location_id, type, code, name, is_active)
		SELECT company_id, id, $2, $3, $4, $5, $6 FROM public.sites WHERE id = $1
		RETURNING `+columns, siteID, in.ParentLocationID, in.Type, in.Code, in.Name, in.IsActive))
	if errors.Is(err, db.ErrNoRows) {
		return Location{}, ErrSiteNotFound
	}
	return l, mapWrite(err, "create")
}

// UpdateLocation changes a location if it is still at version. A different
// ParentLocationID moves it with its subtree; warehouse_location_id follows
// in the same transaction. Errors: ErrNotFound, ErrVersionConflict,
// ErrInvalidParent, ErrCycle, ErrTooDeep, ErrCodeTaken, ErrBusy.
func (s *Store) UpdateLocation(ctx context.Context, id uuid.UUID, version int32, in Input) (Location, error) {
	in = in.Normalize()
	var l Location
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := lockTreeOf(ctx, tx, id); err != nil {
			return err
		}
		var err error
		l, err = scan(tx.QueryRow(ctx, `
			UPDATE public.locations
			   SET parent_location_id = $3, type = $4, code = $5, name = $6, is_active = $7,
			       version = version + 1, updated_at = now()
			 WHERE id = $1 AND version = $2
			RETURNING `+columns, id, version, in.ParentLocationID, in.Type, in.Code, in.Name, in.IsActive))
		if !errors.Is(err, db.ErrNoRows) {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.locations WHERE id = $1)`, id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrVersionConflict
		}
		return ErrNotFound
	})
	return l, mapWrite(err, "update")
}

// DeleteLocation removes a location nothing points at. Errors: ErrNotFound,
// ErrInUse, ErrBusy.
func (s *Store) DeleteLocation(ctx context.Context, id uuid.UUID) error {
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := lockTreeOf(ctx, tx, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM public.locations WHERE id = $1`, id)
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
	case err == nil, errors.Is(err, ErrNotFound), errors.Is(err, ErrBusy):
		return err
	case errors.As(err, &pg) && pg.Code == "23503": // foreign_key_violation
		return ErrInUse
	default:
		return fmt.Errorf("locations: delete: %w", err)
	}
}

// constraintErrors maps the constraints a write can trip to the error the
// caller can act on.
var constraintErrors = map[string]error{
	"locations_code_key":       ErrCodeTaken,
	"locations_site_fk":        ErrSiteNotFound,
	"locations_parent_fk":      ErrInvalidParent,
	"locations_not_own_parent": ErrCycle,
	"locations_no_cycle":       ErrCycle,
	"locations_max_depth":      ErrTooDeep,
}

func mapWrite(err error, op string) error {
	if err == nil {
		return nil
	}
	for _, known := range []error{ErrNotFound, ErrSiteNotFound, ErrVersionConflict, ErrBusy} {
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
	return fmt.Errorf("locations: %s: %w", op, err)
}
