package pm

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const (
	dispatchMaxAttempts = 3
	generateMaxAttempts = 5
	workerJobTimeout    = 5 * time.Minute
	periodicInterval    = time.Hour
)

// DirectEnqueuer is the subset of *db.Jobs needed by the periodic PM dispatcher.
type DirectEnqueuer interface {
	EnqueueDirect(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error
}

// TenantLister lists tenant IDs with active PM schedules. *db.DB satisfies it.
type TenantLister interface {
	ListActivePMTenantIDs(ctx context.Context) ([]tenant.ID, error)
}

// DispatchArgs triggers a periodic cross-tenant fan-out that enqueues one
// GenerateArgs job per tenant having at least one active PM schedule.
type DispatchArgs struct{}

func (DispatchArgs) Kind() string { return "pm_wo_dispatch" }

func (DispatchArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: dispatchMaxAttempts,
	}
}

// GenerateArgs runs idempotent PM work order generation for a single tenant.
type GenerateArgs struct {
	tenant.Job
	RunBucket string `json:"run_bucket"`
}

func (GenerateArgs) Kind() string { return "pm_wo_generate" }

func (GenerateArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: generateMaxAttempts,
		UniqueOpts:  river.UniqueOpts{ByArgs: true},
	}
}

type dispatchWorker struct {
	river.WorkerDefaults[DispatchArgs]
	tenants TenantLister
	store   *Store
	log     *slog.Logger
	now     func() time.Time
}

func (w *dispatchWorker) Timeout(*river.Job[DispatchArgs]) time.Duration {
	return workerJobTimeout
}

func (w *dispatchWorker) Work(ctx context.Context, job *river.Job[DispatchArgs]) error {
	enq := w.store.directEnqueuer()
	if enq == nil {
		return errors.New("pm: job enqueuer not configured")
	}
	if w.tenants == nil {
		return errors.New("pm: tenant lister not configured")
	}

	tenantIDs, err := w.tenants.ListActivePMTenantIDs(ctx)
	if err != nil {
		return err
	}

	nowFn := w.now
	if nowFn == nil {
		nowFn = time.Now
	}
	bucket := nowFn().UTC().Format("2006-01-02T15")

	for _, tid := range tenantIDs {
		args := GenerateArgs{
			Job:       tenant.NewJob(tid),
			RunBucket: bucket,
		}
		opts := args.InsertOpts()
		if err := enq.EnqueueDirect(ctx, args, &opts); err != nil {
			if w.log != nil {
				w.log.ErrorContext(ctx, "pm dispatch failed to enqueue tenant generation job",
					slog.Int64("river_job_id", job.ID),
					slog.String("tenant_id", tid.String()),
					slog.String("run_bucket", bucket),
					slog.Any("error", err))
			}
			return err
		}
	}
	return nil
}

type generateWorker struct {
	river.WorkerDefaults[GenerateArgs]
	store *Store
	log   *slog.Logger
}

func (w *generateWorker) Timeout(*river.Job[GenerateArgs]) time.Duration {
	return workerJobTimeout
}

func (w *generateWorker) Work(ctx context.Context, job *river.Job[GenerateArgs]) error {
	ctx, err := job.Args.Context(ctx)
	if err != nil {
		if w.log != nil {
			w.log.ErrorContext(ctx, "pm wo generate job has invalid tenant context",
				slog.String("kind", job.Args.Kind()),
				slog.Int64("river_job_id", job.ID),
				slog.String("tenant_id", job.Args.TenantID.String()),
				slog.Any("error", err))
		}
		return river.JobCancel(err)
	}

	res, err := w.store.GenerateDueWorkOrders(ctx, nil, uuid.Nil, TriggerPeriodic)
	if err != nil {
		return err
	}
	if w.log != nil && len(res.Generated) > 0 {
		w.log.InfoContext(ctx, "pm wo generator created work orders",
			slog.Int("generated", len(res.Generated)),
			slog.Int("skipped", res.SkippedCount),
			slog.Int("checked", res.CheckedCount),
			slog.String("run_bucket", job.Args.RunBucket))
	}
	return nil
}

// RegisterWorkers registers the periodic PM dispatcher and tenant WO generator
// workers onto a shared River worker registry.
func RegisterWorkers(w *river.Workers, database TenantLister, store *Store, log *slog.Logger) {
	river.AddWorker(w, &dispatchWorker{tenants: database, store: store, log: log})
	river.AddWorker(w, &generateWorker{store: store, log: log})
}

// PeriodicJobs returns the River periodic job definitions for automatic PM WO
// generation. River's leader election ensures the dispatcher runs once per
// interval across all API replicas.
func PeriodicJobs() []*river.PeriodicJob {
	return []*river.PeriodicJob{
		river.NewPeriodicJob(
			river.PeriodicInterval(periodicInterval),
			func() (river.JobArgs, *river.InsertOpts) {
				opts := (DispatchArgs{}).InsertOpts()
				return DispatchArgs{}, &opts
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		),
	}
}
