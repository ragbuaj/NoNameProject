// Package tenantconfig keeps the per-tenant configuration of issue #17
// (spec 3.6, 4.1): the asset code format and its running numbers, the list
// of asset conditions, and the failure code catalogue. Rules:
// docs/konfigurasi-tenant.md.
//
// All of it is tenant-level reference data: reads take no authz.Scoped, and
// writes need tenant.settings.manage over the whole tenant (checked by the
// route). Audit rows for these changes are a follow-up of #13 (see
// docs/riwayat-audit.md): the store methods do not take the actor yet.
package tenantconfig

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such record in this tenant.
	ErrNotFound = errors.New("tenantconfig: not found")
	// ErrCodeTaken: another record already has the code.
	ErrCodeTaken = errors.New("tenantconfig: code already used")
	// ErrVersionConflict: the record changed since the caller read it.
	ErrVersionConflict = errors.New("tenantconfig: record changed since it was read")
	// ErrInUse: other records still point at this one (children, assets,
	// work orders).
	ErrInUse = errors.New("tenantconfig: still referenced by other records")
	// ErrBadParent: the parent does not exist or is not one level up.
	ErrBadParent = errors.New("tenantconfig: parent missing or of the wrong level")
	// ErrInactive: a deactivated condition cannot be picked for anything new.
	ErrInactive = errors.New("tenantconfig: not active")
	// ErrBadCodePart: a site or category code does not fit an asset code.
	ErrBadCodePart = errors.New("tenantconfig: site or category code is not valid in an asset code")
	// ErrCodeTooLong: the generated asset code exceeds MaxCodeLen.
	ErrCodeTooLong = errors.New("tenantconfig: asset code too long")
	// ErrBusy: the change waited too long for a lock. Safe to retry.
	ErrBusy = errors.New("tenantconfig: busy, try again")
)

const lockTimeout = "5s"

// Store reads and writes the configuration, always through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

// inTx is db.InTx with a lock timeout for this transaction only.
func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

// wrap maps database errors to the ones callers act on. PgError's message
// names the constraint, not the row values.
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
		case pg.ConstraintName == "asset_conditions_code_key", pg.ConstraintName == "failure_codes_code_key":
			return ErrCodeTaken
		case pg.ConstraintName == "failure_codes_parent_fk":
			// On insert the parent is wrong; on delete children remain.
			return fmt.Errorf("%w: %w", errParentFK, err)
		case pg.Code == "55P03" || pg.Code == "40P01": // lock_not_available, deadlock_detected
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
	}
	return fmt.Errorf("tenantconfig: %s: %w", op, err)
}

// errParentFK is turned into ErrBadParent (insert) or ErrInUse (delete) by
// the caller, which knows which one it was doing.
var errParentFK = errors.New("failure code parent key")

// isFKViolation: foreign_key_violation, or restrict_violation from
// ON DELETE RESTRICT.
func isFKViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23001")
}
