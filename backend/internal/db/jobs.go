package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// Jobs is the background job queue (ADR-0007, River on the same PostgreSQL).
//
// It lives in this package for the same reason InTx does: the connection
// pool does not leave it. A job is enqueued with Enqueue inside the
// transaction that InTx gives you, so it exists exactly when the change that
// needs it does. A job carries its tenant (tenant.Job) and its worker runs
// its database work through InTx again, so River's tables are the only ones
// without a tenant column and they hold no business data.
type Jobs struct {
	client *river.Client[pgx.Tx]
}

// NewJobs builds the queue client. workers holds the job types this process
// can run; optional periodic jobs run on a River leader schedule; Start begins
// running them.
func (d *DB) NewJobs(workers *river.Workers, log *slog.Logger, periodic ...*river.PeriodicJob) (*Jobs, error) {
	client, err := river.NewClient(riverpgxv5.New(d.pool), &river.Config{
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 4}},
		Workers:      workers,
		PeriodicJobs: periodic,
		Logger:       log,
	})
	if err != nil {
		return nil, fmt.Errorf("db: create job client: %w", err)
	}
	return &Jobs{client: client}, nil
}

// Start begins working jobs until ctx ends or Stop is called.
func (j *Jobs) Start(ctx context.Context) error {
	if err := j.client.Start(ctx); err != nil {
		return fmt.Errorf("db: start jobs: %w", err)
	}
	return nil
}

// Stop waits for running jobs to finish, until ctx ends.
func (j *Jobs) Stop(ctx context.Context) error {
	if err := j.client.Stop(ctx); err != nil {
		return fmt.Errorf("db: stop jobs: %w", err)
	}
	return nil
}

// Enqueue adds a job in tx; it is worked only after tx commits, and is gone
// if tx rolls back. Pass the Tx that InTx handed you.
func (j *Jobs) Enqueue(ctx context.Context, tx Tx, args river.JobArgs, opts *river.InsertOpts) error {
	ptx, ok := tx.(pgx.Tx)
	if !ok {
		return errors.New("db: Enqueue needs the transaction from InTx")
	}
	if _, err := j.client.InsertTx(ctx, ptx, args, opts); err != nil {
		return fmt.Errorf("db: enqueue %s: %w", args.Kind(), err)
	}
	return nil
}

// EnqueueDirect inserts a job outside a tenant transaction, for periodic
// dispatcher jobs that fan out tenant-scoped jobs.
func (j *Jobs) EnqueueDirect(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) error {
	if _, err := j.client.Insert(ctx, args, opts); err != nil {
		return fmt.Errorf("db: enqueue direct %s: %w", args.Kind(), err)
	}
	return nil
}

// ListActivePMTenantIDs returns tenant IDs that have at least one active
// maintenance schedule, using the SECURITY DEFINER helper function.
func (d *DB) ListActivePMTenantIDs(ctx context.Context) ([]tenant.ID, error) {
	rows, err := d.pool.Query(ctx, `SELECT public.list_active_pm_tenant_ids()::text`)
	if err != nil {
		return nil, fmt.Errorf("db: list active pm tenants: %w", err)
	}
	defer rows.Close()

	var ids []tenant.ID
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("db: scan active pm tenant: %w", err)
		}
		tid, err := tenant.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("db: parse active pm tenant: %w", err)
		}
		ids = append(ids, tid)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: list active pm tenants: %w", err)
	}
	return ids, nil
}
