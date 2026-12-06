package imports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/importfile"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// Runner does the work of the two jobs. The tenant is in ctx (the worker
// restored it from the job); every database call goes through db.InTx.
type Runner struct {
	store *Store
	files storage.FileStorage
	log   *slog.Logger
}

// NewRunner returns a Runner.
func NewRunner(store *Store, files storage.FileStorage, log *slog.Logger) *Runner {
	return &Runner{store: store, files: files, log: log}
}

var (
	errDryRun     = errors.New("imports: dry run, roll back")
	errNotAllowed = errors.New("imports: user may no longer import this kind")
	errRowFailed  = errors.New("imports: row refused")
	errRowStale   = errors.New("imports: row already handled")
	errStale      = errors.New("imports: import is no longer in the expected state")
)

// failureOf names why a file could not be read.
func failureOf(err error) string {
	switch {
	case errors.Is(err, importfile.ErrTooLarge), errors.Is(err, storage.ErrTooLarge):
		return "file_too_large"
	case errors.Is(err, importfile.ErrTooManyRows):
		return "too_many_rows"
	case errors.Is(err, importfile.ErrTooManyColumns):
		return "too_many_columns"
	case errors.Is(err, importfile.ErrCellTooLong):
		return "cell_too_long"
	case errors.Is(err, importfile.ErrMacro):
		return "macro_not_allowed"
	case errors.Is(err, importfile.ErrEmpty):
		return "empty"
	case errors.Is(err, storage.ErrNotFound):
		return "file_missing"
	default:
		return "unreadable"
	}
}

// readFile fetches and parses the file of an import. failure is a code when
// the file cannot be used (and the import should end); err is a problem of
// the moment (storage down), for the job to retry.
func (r *Runner) readFile(ctx context.Context, job Job) (table importfile.Table, sum, failure string, err error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return importfile.Table{}, "", "", err
	}
	if err := storage.CheckKey(uuid.MustParse(tid.String()), job.ObjectKey); err != nil {
		return importfile.Table{}, "", "", fmt.Errorf("import %s: %w", job.ID, err)
	}
	data, err := r.files.Read(ctx, job.ObjectKey, importfile.MaxFileBytes)
	switch {
	case errors.Is(err, storage.ErrNotFound), errors.Is(err, storage.ErrTooLarge):
		return importfile.Table{}, "", failureOf(err), nil
	case err != nil:
		return importfile.Table{}, "", "", err
	}
	if int64(len(data)) != job.SizeBytes || !importfile.Sniff(job.Format, data[:min(len(data), 512)]) {
		return importfile.Table{}, "", "file_mismatch", nil
	}
	digest := sha256.Sum256(data)
	table, err = importfile.Parse(job.Format, data)
	if err != nil {
		return importfile.Table{}, "", failureOf(err), nil
	}
	return table, hex.EncodeToString(digest[:]), "", nil
}

// session prepares a transaction to act as the uploader: the tenant
// authorization lock where the kind needs it, then their grants as they are
// now. errNotAllowed if they may no longer import this kind.
func (r *Runner) session(ctx context.Context, tx db.Tx, job Job, sp spec) (*env, context.Context, error) {
	if sp.lockAuthz {
		if _, err := tx.Exec(ctx, `SELECT public.lock_tenant_authz(public.current_tenant_id())`); err != nil {
			return nil, ctx, err
		}
	}
	g, err := access.LoadGrants(ctx, tx, job.CreatedBy)
	if err != nil {
		return nil, ctx, fmt.Errorf("grants of the uploader: %w", err)
	}
	if !sp.allowed(g) {
		return nil, ctx, errNotAllowed
	}
	return &env{actor: job.CreatedBy, importID: job.ID, grants: g}, authz.WithGrants(ctx, g), nil
}

// tryRow applies one row behind a savepoint. A row with problems is undone
// (its savepoint is rolled back) and comes back as an ERROR result; a clean
// row stays in the transaction, and its id is returned.
func (r *Runner) tryRow(ctx context.Context, tx db.Tx, e *env, sp spec, idx map[string]int, row importfile.Row) (Row, uuid.UUID, error) {
	if _, err := tx.Exec(ctx, `SAVEPOINT import_row`); err != nil {
		return Row{}, uuid.Nil, err
	}
	id, problems, err := sp.apply(ctx, tx, e, rowCells(idx, row.Cells))
	if err != nil {
		if transient(err) {
			return Row{}, uuid.Nil, err
		}
		// Logged without the row: PostgreSQL's message names a constraint,
		// not a value.
		r.log.WarnContext(ctx, "import row failed unexpectedly",
			slog.String("import_id", e.importID.String()), slog.Int("row", row.No), slog.Any("error", err))
		problems = []RowProblem{{Code: "unexpected"}}
	}
	if len(problems) > 0 {
		if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT import_row`); err != nil {
			return Row{}, uuid.Nil, err
		}
		return Row{No: row.No, Status: RowError, Errors: problems}, uuid.Nil, nil
	}
	if _, err := tx.Exec(ctx, `RELEASE SAVEPOINT import_row`); err != nil {
		return Row{}, uuid.Nil, err
	}
	return Row{No: row.No, Status: RowValid, Errors: []RowProblem{}}, id, nil
}

// Validate is the validate job: read the file, dry-run every row in one
// transaction that is rolled back, store the verdict. Running it again after
// it finished does nothing.
func (r *Runner) Validate(ctx context.Context, id uuid.UUID) error {
	job, err := r.store.load(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if job.Status != StatusValidating {
		return nil
	}
	sp := specs[job.Kind]

	table, sum, failure, err := r.readFile(ctx, job)
	if err != nil {
		return err
	}
	var idx map[string]int
	if failure == "" {
		idx, failure = header(sp, table.Header)
	}
	if failure != "" {
		return r.store.fail(ctx, id, failure)
	}

	results := make([]Row, 0, len(table.Rows))
	err = r.store.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		e, ctx, err := r.session(ctx, tx, job, sp)
		if err != nil {
			return err
		}
		for _, row := range table.Rows {
			res, _, err := r.tryRow(ctx, tx, e, sp, idx, row)
			if err != nil {
				return err
			}
			results = append(results, res)
		}
		return errDryRun // nothing the dry run created is kept
	})
	switch {
	case errors.Is(err, errNotAllowed):
		return r.store.fail(ctx, id, "forbidden")
	case !errors.Is(err, errDryRun):
		return err
	}
	return r.recordVerdict(ctx, job, sum, results)
}

// recordVerdict stores the per-row verdict and moves the import to VALIDATED.
func (r *Runner) recordVerdict(ctx context.Context, job Job, sum string, results []Row) error {
	nos := make([]int32, len(results))
	statuses := make([]string, len(results))
	errs := make([]string, len(results))
	valid := 0
	for i, res := range results {
		nos[i], statuses[i] = int32(res.No), res.Status //nolint:gosec // row numbers are bounded by the file limits
		raw, err := json.Marshal(res.Errors)
		if err != nil {
			return err
		}
		errs[i] = string(raw)
		if res.Status == RowValid {
			valid++
		}
	}
	err := r.store.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.import_rows (import_id, row_no, status, errors)
			SELECT $1, t.n, t.s, t.e::jsonb FROM unnest($2::int[], $3::text[], $4::text[]) AS t(n, s, e)
			ON CONFLICT (tenant_id, import_id, row_no)
			DO UPDATE SET status = EXCLUDED.status, errors = EXCLUDED.errors, entity_id = NULL`,
			job.ID, nos, statuses, errs); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE public.import_jobs
			   SET status = 'VALIDATED', content_sha256 = $2, total_rows = $3, valid_rows = $4, error_rows = $5,
			       validated_at = now(), updated_at = now()
			 WHERE id = $1 AND status = 'VALIDATING'`,
			job.ID, sum, len(results), valid, len(results)-valid)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errStale
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor: job.CreatedBy, Action: "import.validated", EntityType: "import", EntityID: job.ID,
			Data: map[string]any{"kind": string(job.Kind), "total": len(results), "valid": valid, "errors": len(results) - valid},
		})
	})
	if errors.Is(err, errStale) {
		return nil
	}
	return err
}

// rowStatuses returns the status of every stored result row by row number.
func (r *Runner) rowStatuses(ctx context.Context, id uuid.UUID) (map[int]string, error) {
	out := map[int]string{}
	err := r.store.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, `SELECT row_no, status FROM public.import_rows WHERE import_id = $1`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var no int
			var status string
			if err := rows.Scan(&no, &status); err != nil {
				return err
			}
			out[no] = status
		}
		return rows.Err()
	})
	return out, err
}

// Apply is the apply job: create the rows the preview called valid, one
// transaction each, with the mark that the row made its record in the same
// transaction. Rows already marked are skipped, so a rerun (after a crash,
// or a retry by the queue) never creates a record twice.
func (r *Runner) Apply(ctx context.Context, id uuid.UUID) error {
	job, err := r.store.load(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if job.Status != StatusApplying {
		return nil
	}
	sp := specs[job.Kind]

	table, sum, failure, err := r.readFile(ctx, job)
	if err != nil {
		return err
	}
	var idx map[string]int
	if failure == "" && sum != job.SHA256 {
		failure = "file_changed"
	}
	if failure == "" {
		idx, failure = header(sp, table.Header)
	}
	if failure != "" {
		return r.store.fail(ctx, id, failure)
	}

	statuses, err := r.rowStatuses(ctx, id)
	if err != nil {
		return err
	}
	for _, row := range table.Rows {
		if statuses[row.No] != RowValid {
			continue
		}
		switch err := r.applyOne(ctx, job, sp, idx, row); {
		case errors.Is(err, errNotAllowed):
			return r.store.fail(ctx, id, "forbidden")
		case err != nil:
			return err
		}
	}
	return r.finishApply(ctx, job)
}

// applyOne creates one row, or records why it could not be created.
func (r *Runner) applyOne(ctx context.Context, job Job, sp spec, idx map[string]int, row importfile.Row) error {
	var problems []RowProblem
	err := r.store.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		e, ctx, err := r.session(ctx, tx, job, sp)
		if err != nil {
			return err
		}
		id, probs, err := sp.apply(ctx, tx, e, rowCells(idx, row.Cells))
		if err != nil {
			if transient(err) {
				return err
			}
			r.log.WarnContext(ctx, "import row failed unexpectedly",
				slog.String("import_id", job.ID.String()), slog.Int("row", row.No), slog.Any("error", err))
			probs = []RowProblem{{Code: "unexpected"}}
		}
		if len(probs) > 0 {
			problems = probs
			return errRowFailed // rolls the whole row back
		}
		tag, err := tx.Exec(ctx, `
			UPDATE public.import_rows SET status = 'APPLIED', entity_id = $3
			 WHERE import_id = $1 AND row_no = $2 AND status = 'VALID'`, job.ID, row.No, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errRowStale
		}
		return nil
	})
	switch {
	case errors.Is(err, errRowStale):
		return nil
	case errors.Is(err, errRowFailed):
		raw, merr := json.Marshal(problems)
		if merr != nil {
			return merr
		}
		return r.store.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, `
				UPDATE public.import_rows SET status = 'ERROR', errors = $3::jsonb
				 WHERE import_id = $1 AND row_no = $2 AND status = 'VALID'`, job.ID, row.No, string(raw))
			return err
		})
	}
	return err
}

// finishApply counts what happened and ends the import.
func (r *Runner) finishApply(ctx context.Context, job Job) error {
	return r.store.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var applied, valid, failed int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FILTER (WHERE status = 'APPLIED'), count(*) FILTER (WHERE status = 'VALID'),
			       count(*) FILTER (WHERE status = 'ERROR')
			  FROM public.import_rows WHERE import_id = $1`, job.ID).Scan(&applied, &valid, &failed); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE public.import_jobs
			   SET status = 'APPLIED', applied_rows = $2, valid_rows = $3, error_rows = $4,
			       applied_at = now(), updated_at = now()
			 WHERE id = $1 AND status = 'APPLYING'`, job.ID, applied, applied+valid, failed)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return nil // another run of the same job got there first
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor: job.CreatedBy, Action: "import.applied", EntityType: "import", EntityID: job.ID,
			Data: map[string]any{"kind": string(job.Kind), "applied": applied, "errors": failed},
		})
	})
}
