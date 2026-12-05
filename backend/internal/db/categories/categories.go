// Package categories keeps the asset categories of a tenant and the extra
// field definitions of each (issue #11, docs/kategori-aset.md).
//
// Categories are tenant-level reference data (spec 3.9): reads take no
// authz.Scoped, anyone holding a route permission sees all of them, and
// writes need masterdata.manage over the whole tenant (docs/authz.md).
package categories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/customfields"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such category in this tenant.
	ErrNotFound = errors.New("categories: not found")
	// ErrCodeTaken: another category already uses the code.
	ErrCodeTaken = errors.New("categories: code already used")
	// ErrVersionConflict: the category changed since the caller read it.
	ErrVersionConflict = errors.New("categories: record changed since it was read")
	// ErrInUse: other records (assets) still point at this category.
	ErrInUse = errors.New("categories: still referenced by other records")
	// ErrBusy: the change waited too long for a lock. Safe to retry.
	ErrBusy = errors.New("categories: busy, try again")
	// ErrLimit: the tenant already has MaxPerTenant categories.
	ErrLimit = errors.New("categories: too many categories")
)

// FieldsError rejects an update of the field definitions that would change
// what stored values mean (customfields.CheckChange).
type FieldsError struct{ Fields map[string]string }

func (e *FieldsError) Error() string { return "categories: field definitions cannot change that way" }

const (
	lockTimeout = "5s"
	maxNameLen  = 200
	// MaxPerTenant keeps the unpaginated list, which anyone working with
	// assets may call, from growing without bound. Creates running at the
	// same moment may pass it by a few.
	MaxPerTenant = 500
)

// Same rules as the CHECK constraints in 00006_asset_categories.sql.
var codePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$`)

// Category is a group of assets with the extra fields they carry.
type Category struct {
	ID        uuid.UUID
	Code      string
	Name      string
	Fields    []customfields.Def
	IsActive  bool
	Version   int32
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Input is what a client may set on a category.
type Input struct {
	Code     string
	Name     string
	Fields   []customfields.Def
	IsActive bool
}

// Normalize trims the text and makes Fields a non-nil slice.
func (in Input) Normalize() Input {
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	in.Fields = customfields.Normalize(in.Fields)
	return in
}

// Validate reports every invalid field after Normalize, keyed by JSON field
// name. Empty means valid.
func (in Input) Validate() map[string]string {
	in = in.Normalize()
	errs := map[string]string{}
	if !codePattern.MatchString(in.Code) {
		errs["code"] = "invalid_format"
	}
	switch {
	case in.Name == "":
		errs["name"] = "required"
	case !utf8.ValidString(in.Name) || strings.ContainsFunc(in.Name, invisible):
		errs["name"] = "invalid_characters"
	case utf8.RuneCountInString(in.Name) > maxNameLen:
		errs["name"] = "too_long"
	}
	maps.Copy(errs, customfields.ValidateDefs(in.Fields))
	return errs
}

func invisible(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

// Store reads and writes categories, always through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

const columns = `id, code, name, fields, is_active, version, created_at, updated_at`

func scan(row pgx.Row) (Category, error) {
	var c Category
	var fields []byte
	if err := row.Scan(&c.ID, &c.Code, &c.Name, &fields, &c.IsActive, &c.Version, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return Category{}, err
	}
	if err := json.Unmarshal(fields, &c.Fields); err != nil {
		return Category{}, fmt.Errorf("decode fields of %s: %w", c.ID, err)
	}
	return c, nil
}

// inTx is db.InTx with a lock timeout for this transaction only.
func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && isLockFailure(pg) {
		return fmt.Errorf("%w: %w", ErrBusy, err)
	}
	return err
}

// isLockFailure: lock_not_available or deadlock_detected.
func isLockFailure(pg *pgconn.PgError) bool { return pg.Code == "55P03" || pg.Code == "40P01" }

// ListCategories returns every category of the tenant, ordered by code.
func (s *Store) ListCategories(ctx context.Context) ([]Category, error) {
	var out []Category
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+columns+` FROM public.asset_categories ORDER BY code`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Category, error) { return scan(r) })
		return err
	})
	if err != nil {
		return nil, wrap(err, "list")
	}
	return out, nil
}

// GetCategory returns one category, else ErrNotFound.
func (s *Store) GetCategory(ctx context.Context, id uuid.UUID) (Category, error) {
	var c Category
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		c, err = scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM public.asset_categories WHERE id = $1`, id))
		return err
	})
	if err != nil {
		return Category{}, wrap(err, "get")
	}
	return c, nil
}

// LockForUse reads a category inside the caller's transaction and keeps its
// definitions from changing until that transaction ends. Asset writes (#12)
// call it before customfields.ValidateValues; whether an inactive category
// may be used is theirs to decide. The caller sets lock_timeout and keeps
// the transaction short: share locks that keep overlapping can hold off a
// category change. Errors: ErrNotFound, ErrBusy.
func LockForUse(ctx context.Context, tx db.Tx, id uuid.UUID) (Category, error) {
	c, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM public.asset_categories WHERE id = $1 FOR SHARE`, id))
	if err != nil {
		return Category{}, wrap(err, "lock")
	}
	return c, nil
}

// CreateCategory inserts a category. in must be valid. Errors: ErrCodeTaken,
// ErrLimit.
func (s *Store) CreateCategory(ctx context.Context, in Input) (Category, error) {
	in = in.Normalize()
	fields, err := json.Marshal(in.Fields)
	if err != nil {
		return Category{}, wrap(err, "create")
	}
	var c Category
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.asset_categories`).Scan(&n); err != nil {
			return err
		}
		if n >= MaxPerTenant {
			return ErrLimit
		}
		var err error
		c, err = scan(tx.QueryRow(ctx, `
			INSERT INTO public.asset_categories (code, name, fields, is_active) VALUES ($1, $2, $3, $4)
			RETURNING `+columns, in.Code, in.Name, string(fields), in.IsActive))
		return err
	})
	if err != nil {
		return Category{}, wrap(err, "create")
	}
	return c, nil
}

// UpdateCategory replaces a category if it is still at version. Errors:
// ErrNotFound, ErrVersionConflict, ErrCodeTaken, ErrBusy, *FieldsError.
func (s *Store) UpdateCategory(ctx context.Context, id uuid.UUID, version int32, in Input) (Category, error) {
	in = in.Normalize()
	fields, err := json.Marshal(in.Fields)
	if err != nil {
		return Category{}, wrap(err, "update")
	}
	var c Category
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		cur, err := scan(tx.QueryRow(ctx, `SELECT `+columns+` FROM public.asset_categories WHERE id = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if cur.Version != version {
			return ErrVersionConflict
		}
		if problems := customfields.CheckChange(cur.Fields, in.Fields); problems != nil {
			return &FieldsError{problems}
		}
		c, err = scan(tx.QueryRow(ctx, `
			UPDATE public.asset_categories
			   SET code = $2, name = $3, fields = $4, is_active = $5, version = version + 1, updated_at = now()
			 WHERE id = $1
			RETURNING `+columns, id, in.Code, in.Name, string(fields), in.IsActive))
		return err
	})
	if err != nil {
		return Category{}, wrap(err, "update")
	}
	return c, nil
}

// DeleteCategory removes a category nothing points at. Errors: ErrNotFound,
// ErrInUse.
func (s *Store) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM public.asset_categories WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" { // foreign_key_violation
		return ErrInUse
	}
	if err != nil {
		return wrap(err, "delete")
	}
	return nil
}

// wrap maps database errors to the ones callers act on.
func wrap(err error, op string) error {
	var fields *FieldsError
	switch {
	case errors.Is(err, db.ErrNoRows):
		return ErrNotFound
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrVersionConflict), errors.Is(err, ErrBusy), errors.Is(err, ErrLimit), errors.As(err, &fields):
		return err
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch {
		case pg.ConstraintName == "asset_categories_code_key":
			return ErrCodeTaken
		case isLockFailure(pg):
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
	}
	return fmt.Errorf("categories: %s: %w", op, err)
}
