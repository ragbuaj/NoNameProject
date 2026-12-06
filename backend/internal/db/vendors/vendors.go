// Package vendors keeps the vendor / supplier master data of a tenant
// (issue #8, spec 3.8, ADR-0014, docs/vendor.md).
//
// Vendors are tenant-level reference data (spec 3.9): reads take no
// authz.Scoped, and writes need masterdata.manage over the whole tenant.
// Contact details and tax ids may be personal data: never put them in
// errors or logs. Audit rows for these changes are a follow-up of #13 (see
// docs/riwayat-audit.md): the store methods do not take the actor yet.
package vendors

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such vendor in this tenant.
	ErrNotFound = errors.New("vendors: not found")
	// ErrNameTaken: another vendor already has the name.
	ErrNameTaken = errors.New("vendors: name already used")
	// ErrVersionConflict: the vendor changed since the caller read it.
	ErrVersionConflict = errors.New("vendors: record changed since it was read")
	// ErrInUse: other records still point at this vendor.
	ErrInUse = errors.New("vendors: still referenced by other records")
	// ErrInactive: a deactivated vendor cannot be picked for anything new.
	ErrInactive = errors.New("vendors: vendor is not active")
	// ErrWrongRole: the vendor does not have the role the reference needs.
	ErrWrongRole = errors.New("vendors: vendor does not have that role")
	// ErrBusy: the change waited too long for a lock. Safe to retry.
	ErrBusy = errors.New("vendors: busy, try again")
)

const (
	lockTimeout = "5s"
	// DefaultLimit and MaxLimit bound one page of ListVendors.
	DefaultLimit = 50
	MaxLimit     = 200
)

// Vendor is an outside party the tenant buys from or hires.
type Vendor struct {
	ID           uuid.UUID
	Name         string
	Roles        []Role
	TaxID        string
	ContactName  string
	ContactPhone string
	ContactEmail string
	IsActive     bool
	Version      int32
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Filter narrows ListVendors. The zero value lists everything, first page.
type Filter struct {
	Query  string    // part of the name; contact details are not searched
	Role   Role      // "": any
	Active *bool     // nil: both
	After  uuid.UUID // cursor: the last id of the previous page
	Limit  int       // 0: DefaultLimit; capped at MaxLimit
}

// Page is one page of vendors; Next is the cursor of the following page,
// nil on the last one.
type Page struct {
	Items []Vendor
	Next  *uuid.UUID
}

// Store reads and writes vendors, always through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

const columns = `id, name, is_supplier, is_service, tax_id, contact_name, contact_phone, contact_email,
	is_active, version, created_at, updated_at`

func scan(row pgx.Row) (Vendor, error) {
	var v Vendor
	var supplier, service bool
	if err := row.Scan(&v.ID, &v.Name, &supplier, &service, &v.TaxID, &v.ContactName, &v.ContactPhone,
		&v.ContactEmail, &v.IsActive, &v.Version, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return Vendor{}, err
	}
	v.Roles = []Role{}
	if supplier {
		v.Roles = append(v.Roles, RoleSupplier)
	}
	if service {
		v.Roles = append(v.Roles, RoleService)
	}
	return v, nil
}

// values are the editable columns of in, in the order the writes use.
func values(in Input) []any {
	return []any{
		in.Name, slices.Contains(in.Roles, RoleSupplier), slices.Contains(in.Roles, RoleService),
		in.TaxID, in.ContactName, in.ContactPhone, in.ContactEmail, in.IsActive,
	}
}

// inTx is db.InTx with a lock timeout for this transaction only.
func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ListVendors returns one page of vendors ordered by name, ignoring case.
func (s *Store) ListVendors(ctx context.Context, f Filter) (Page, error) {
	limit := f.Limit
	switch {
	case limit <= 0:
		limit = DefaultLimit
	case limit > MaxLimit:
		limit = MaxLimit
	}

	var where []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	// Spaces are collapsed as in stored names (Normalize).
	if q := strings.Join(strings.Fields(f.Query), " "); q != "" {
		where = append(where, "name ILIKE "+arg("%"+likeEscaper.Replace(q)+"%"))
	}
	switch f.Role {
	case RoleSupplier:
		where = append(where, "is_supplier")
	case RoleService:
		where = append(where, "is_service")
	}
	if f.Active != nil {
		where = append(where, "is_active = "+arg(*f.Active))
	}
	// name_key is unique per tenant, so it is a complete cursor. It
	// follows the cursor row's current name: a rename between two pages can
	// skip or repeat rows, and a deleted cursor row ends the list.
	if f.After != uuid.Nil {
		where = append(where, "name_key > (SELECT name_key FROM public.vendors WHERE id = "+arg(f.After)+")")
	}
	query := `SELECT ` + columns + ` FROM public.vendors`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY name_key LIMIT " + arg(limit+1)

	var page Page
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		page.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Vendor, error) { return scan(r) })
		return err
	})
	if err != nil {
		return Page{}, wrap(err, "list")
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := page.Items[limit-1].ID
		page.Next = &next
	}
	return page, nil
}

// GetVendor returns one vendor, else ErrNotFound.
func (s *Store) GetVendor(ctx context.Context, id uuid.UUID) (Vendor, error) {
	var v Vendor
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		v, err = scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM public.vendors WHERE id = $1`, id))
		return err
	})
	if err != nil {
		return Vendor{}, wrap(err, "get")
	}
	return v, nil
}

// CreateVendor inserts a vendor. in must be valid. Errors: ErrNameTaken.
func (s *Store) CreateVendor(ctx context.Context, in Input) (Vendor, error) {
	var v Vendor
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		v, err = CreateIn(ctx, tx, in)
		return err
	})
	if err != nil {
		return Vendor{}, err
	}
	return v, nil
}

// CreateIn is CreateVendor inside a transaction the caller owns, for work
// that must commit together with other rows (bulk import). Errors are the
// ones of CreateVendor, already mapped.
func CreateIn(ctx context.Context, tx db.Tx, in Input) (Vendor, error) {
	in = in.Normalize()
	v, err := scan(tx.QueryRow(ctx, `
		INSERT INTO public.vendors (name, is_supplier, is_service, tax_id, contact_name, contact_phone, contact_email, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING `+columns, values(in)...))
	if err != nil {
		return Vendor{}, wrap(err, "create")
	}
	return v, nil
}

// UpdateVendor replaces a vendor if it is still at version. Removing a role
// or deactivating leaves existing references as they are. Errors:
// ErrNotFound, ErrVersionConflict, ErrNameTaken, ErrBusy.
func (s *Store) UpdateVendor(ctx context.Context, id uuid.UUID, version int32, in Input) (Vendor, error) {
	in = in.Normalize()
	var v Vendor
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		v, err = scan(tx.QueryRow(ctx, `
			UPDATE public.vendors
			   SET name = $1, is_supplier = $2, is_service = $3, tax_id = $4, contact_name = $5,
			       contact_phone = $6, contact_email = $7, is_active = $8,
			       version = version + 1, updated_at = now()
			 WHERE id = $9 AND version = $10
			RETURNING `+columns, append(values(in), id, version)...))
		if !errors.Is(err, db.ErrNoRows) {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.vendors WHERE id = $1)`, id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrVersionConflict
		}
		return ErrNotFound
	})
	if err != nil {
		return Vendor{}, wrap(err, "update")
	}
	return v, nil
}

// DeleteVendor removes a vendor nothing points at, for one entered by
// mistake or a contact who asks to be erased. Errors: ErrNotFound,
// ErrInUse, ErrBusy.
func (s *Store) DeleteVendor(ctx context.Context, id uuid.UUID) error {
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM public.vendors WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	var pg *pgconn.PgError
	// foreign_key_violation, or restrict_violation from ON DELETE RESTRICT.
	if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23001") {
		return ErrInUse
	}
	if err != nil {
		return wrap(err, "delete")
	}
	return nil
}

// LockForUse is the check for every NEW reference to a vendor (asset
// supplier or service vendor, stock receipt, work order): it fails for an
// unknown or deactivated vendor or one without role, and holds the row
// until the caller's transaction ends, so that cannot change in between.
// Existing references stay valid. The caller sets lock_timeout. Errors:
// ErrNotFound, ErrInactive, ErrWrongRole.
func LockForUse(ctx context.Context, tx db.Tx, id uuid.UUID, role Role) error {
	v, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM public.vendors WHERE id = $1 FOR SHARE`, id))
	switch {
	case err != nil:
		return wrap(err, "lock")
	case !v.IsActive:
		return ErrInactive
	case !slices.Contains(v.Roles, role):
		return ErrWrongRole
	}
	return nil
}

// wrap maps database errors to the ones callers act on. PgError's message
// names the constraint but not the row values (those are in Detail, which
// Error() leaves out), so wrapping it does not put personal data in logs.
func wrap(err error, op string) error {
	switch {
	case errors.Is(err, db.ErrNoRows):
		return ErrNotFound
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrVersionConflict):
		return err
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch {
		case pg.ConstraintName == "vendors_name_key":
			return ErrNameTaken
		case pg.Code == "55P03" || pg.Code == "40P01": // lock_not_available, deadlock_detected
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
	}
	return fmt.Errorf("vendors: %s: %w", op, err)
}
