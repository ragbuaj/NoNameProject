package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/importfile"
)

const lockTimeout = "5s"

// Store reads and writes import_jobs and import_rows, always through
// db.InTx. Jobs belong to the user who uploaded them: a read names the actor
// and finds nothing of anyone else's.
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
	if errors.As(err, &pg) && (pg.Code == "55P03" || pg.Code == "40P01") {
		return fmt.Errorf("%w: %w", ErrBusy, err)
	}
	return err
}

const jobColumns = `id, kind, status, file_name, format, size_bytes, object_key, coalesce(content_sha256, ''),
	total_rows, valid_rows, error_rows, applied_rows, skip_error_rows, coalesce(failure_code, ''),
	created_by, created_at, updated_at, validated_at, applied_at`

func scanJob(row pgx.Row) (Job, error) {
	var j Job
	var kind, status, format string
	err := row.Scan(&j.ID, &kind, &status, &j.FileName, &format, &j.SizeBytes, &j.ObjectKey, &j.SHA256,
		&j.TotalRows, &j.ValidRows, &j.ErrorRows, &j.AppliedRows, &j.SkipErrors, &j.FailureCode,
		&j.CreatedBy, &j.CreatedAt, &j.UpdatedAt, &j.ValidatedAt, &j.AppliedAt)
	j.Kind, j.Status, j.Format = Kind(kind), Status(status), importfile.Format(format)
	return j, err
}

func mapNotFound(err error) error {
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// create inserts a new import in UPLOADING.
func (s *Store) create(ctx context.Context, id uuid.UUID, key string, actor uuid.UUID, kind Kind, name string, format importfile.Format, size int64) (Job, error) {
	var j Job
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		j, err = scanJob(tx.QueryRow(ctx, `
			INSERT INTO public.import_jobs (id, kind, file_name, format, size_bytes, object_key, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+jobColumns,
			id, string(kind), name, string(format), size, key, actor))
		if err != nil {
			return err
		}
		return recordCreated(ctx, tx, j)
	})
	return j, err
}

// ImportOf returns an import of the actor.
func (s *Store) ImportOf(ctx context.Context, actor, id uuid.UUID) (Job, error) {
	var j Job
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		j, err = scanJob(tx.QueryRow(ctx,
			`SELECT `+jobColumns+` FROM public.import_jobs WHERE id = $1 AND created_by = $2`, id, actor))
		return err
	})
	return j, mapNotFound(err)
}

// RecentOf returns the newest imports of the actor.
func (s *Store) RecentOf(ctx context.Context, actor uuid.UUID, limit int) ([]Job, error) {
	var out []Job
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+jobColumns+` FROM public.import_jobs
			WHERE created_by = $1 ORDER BY created_at DESC, id DESC LIMIT $2`, actor, limit)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Job, error) { return scanJob(r) })
		return err
	})
	return out, err
}

// RowFilter narrows ResultRowsOf.
type RowFilter struct {
	Status string // "": all; RowError to see only the problems
	After  int    // cursor: the last row number of the previous page
	Limit  int    // 0: DefaultRowLimit; capped at MaxRowLimit
}

// Page sizes of ResultRowsOf.
const (
	DefaultRowLimit = 100
	MaxRowLimit     = 500
)

// RowPage is one page of results; Next is the cursor of the following page.
type RowPage struct {
	Items []Row
	Next  *int
}

func scanRow(r pgx.Row) (Row, error) {
	var row Row
	var raw []byte
	if err := r.Scan(&row.No, &row.Status, &raw); err != nil {
		return Row{}, err
	}
	row.Errors = []RowProblem{}
	if err := json.Unmarshal(raw, &row.Errors); err != nil {
		return Row{}, err
	}
	return row, nil
}

// ResultRowsOf returns the result rows of an import of the actor, by row
// number. Rows are results only: row numbers, statuses, and error codes.
func (s *Store) ResultRowsOf(ctx context.Context, actor, id uuid.UUID, f RowFilter) (RowPage, error) {
	limit := f.Limit
	switch {
	case limit <= 0:
		limit = DefaultRowLimit
	case limit > MaxRowLimit:
		limit = MaxRowLimit
	}
	var page RowPage
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT r.row_no, r.status, r.errors
			  FROM public.import_rows r JOIN public.import_jobs j ON j.tenant_id = r.tenant_id AND j.id = r.import_id
			 WHERE r.import_id = $1 AND j.created_by = $2 AND r.row_no > $3 AND ($4 = '' OR r.status = $4)
			 ORDER BY r.row_no LIMIT $5`, id, actor, f.After, f.Status, limit+1)
		if err != nil {
			return err
		}
		page.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Row, error) { return scanRow(r) })
		return err
	})
	if err != nil {
		return RowPage{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := page.Items[limit-1].No
		page.Next = &next
	}
	return page, nil
}

// load returns any import of the tenant; for the workers, which act for the
// user who started it.
func (s *Store) load(ctx context.Context, id uuid.UUID) (Job, error) {
	var j Job
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		j, err = scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM public.import_jobs WHERE id = $1`, id))
		return err
	})
	return j, mapNotFound(err)
}

// fail ends an import that cannot go on, with a code that says why. It
// moves only an import that is not final yet.
func (s *Store) fail(ctx context.Context, id uuid.UUID, code string) error {
	return s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE public.import_jobs SET status = 'FAILED', failure_code = $2, updated_at = now()
			 WHERE id = $1 AND status IN ('UPLOADING', 'VALIDATING', 'APPLYING')`, id, code)
		return err
	})
}

// allRows returns every result row of an import, for the result file.
func (s *Store) allRows(ctx context.Context, actor, id uuid.UUID) ([]Row, error) {
	var out []Row
	for after := 0; ; {
		page, err := s.ResultRowsOf(ctx, actor, id, RowFilter{After: after, Limit: MaxRowLimit})
		if err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if page.Next == nil {
			return out, nil
		}
		after = *page.Next
	}
}
