package imports

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// jobTimeout bounds one run of either job. River's default is a minute, too
// short for two thousand rows.
const jobTimeout = 10 * time.Minute

// maxAttempts: a job that keeps failing for reasons of the moment (database
// busy, storage down) is tried this many times, then the import is marked
// FAILED so the user is not left waiting.
const maxAttempts = 3

// ValidateArgs is the validate job (ADR-0007: it carries its tenant).
type ValidateArgs struct {
	tenant.Job
	ImportID uuid.UUID `json:"import_id"`
}

func (ValidateArgs) Kind() string { return "import.validate" }

// InsertOpts: one validate job per import at a time (the queue refuses the
// same args twice), however often the request is repeated.
func (ValidateArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: maxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// ApplyArgs is the apply job.
type ApplyArgs struct {
	tenant.Job
	ImportID uuid.UUID `json:"import_id"`
}

func (ApplyArgs) Kind() string { return "import.apply" }

func (ApplyArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: maxAttempts, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

type validateWorker struct {
	river.WorkerDefaults[ValidateArgs]
	runner *Runner
}

func (w *validateWorker) Timeout(*river.Job[ValidateArgs]) time.Duration { return jobTimeout }

func (w *validateWorker) Work(ctx context.Context, job *river.Job[ValidateArgs]) error {
	// First line: the tenant of the job goes back into ctx (docs/multi-tenancy.md).
	ctx, err := job.Args.Context(ctx)
	if err != nil {
		return w.runner.cancelBadContext(ctx, job.Args.Kind(), job.ID, job.Args.Job, job.Args.ImportID, err)
	}
	err = w.runner.Validate(ctx, job.Args.ImportID)
	if err != nil && job.Attempt >= job.MaxAttempts {
		w.runner.giveUp(ctx, job.Args.ImportID)
	}
	return err
}

type applyWorker struct {
	river.WorkerDefaults[ApplyArgs]
	runner *Runner
}

func (w *applyWorker) Timeout(*river.Job[ApplyArgs]) time.Duration { return jobTimeout }

func (w *applyWorker) Work(ctx context.Context, job *river.Job[ApplyArgs]) error {
	ctx, err := job.Args.Context(ctx)
	if err != nil {
		return w.runner.cancelBadContext(ctx, job.Args.Kind(), job.ID, job.Args.Job, job.Args.ImportID, err)
	}
	err = w.runner.Apply(ctx, job.Args.ImportID)
	if err != nil && job.Attempt >= job.MaxAttempts {
		w.runner.giveUp(ctx, job.Args.ImportID)
	}
	return err
}

// RegisterWorkers registers the import jobs onto a shared River registry.
func RegisterWorkers(w *river.Workers, runner *Runner) {
	river.AddWorker(w, &validateWorker{runner: runner})
	river.AddWorker(w, &applyWorker{runner: runner})
}

// Workers registers the import jobs on a new registry.
func Workers(runner *Runner) *river.Workers {
	w := river.NewWorkers()
	RegisterWorkers(w, runner)
	return w
}

func (r *Runner) cancelBadContext(ctx context.Context, kind string, riverJobID int64, tj tenant.Job, importID uuid.UUID, err error) error {
	if r.log != nil {
		r.log.ErrorContext(ctx, "import job has invalid tenant context",
			slog.String("kind", kind),
			slog.Int64("river_job_id", riverJobID),
			slog.String("tenant_id", tj.TenantID.String()),
			slog.String("import_id", importID.String()),
			slog.Any("error", err))
	}
	return river.JobCancel(err)
}

// giveUp ends an import whose job ran out of attempts. The cause is in the
// job's own error log; the import only says that it failed.
func (r *Runner) giveUp(ctx context.Context, id uuid.UUID) {
	ctx = context.WithoutCancel(ctx)
	if err := r.store.fail(ctx, id, "internal_error"); err != nil && r.log != nil {
		r.log.ErrorContext(ctx, "could not mark import as failed", "import_id", id.String(), "error", err)
	}
}
