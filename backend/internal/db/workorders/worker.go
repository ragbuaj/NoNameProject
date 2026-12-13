package workorders

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const (
	workerJobTimeout  = 2 * time.Minute
	workerMaxAttempts = 5
)

// HoldTimeoutArgs schedules an escalation check for a work order placed on hold (DITUNDA).
type HoldTimeoutArgs struct {
	tenant.Job
	WorkOrderID uuid.UUID `json:"work_order_id"`
	HoldSeq     int32     `json:"hold_seq"`
}

func (HoldTimeoutArgs) Kind() string { return "wo_hold_timeout" }

func (HoldTimeoutArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: workerMaxAttempts,
		UniqueOpts:  river.UniqueOpts{ByArgs: true},
	}
}

type holdTimeoutWorker struct {
	river.WorkerDefaults[HoldTimeoutArgs]
	store *Store
	log   *slog.Logger
}

func (w *holdTimeoutWorker) Timeout(*river.Job[HoldTimeoutArgs]) time.Duration {
	return workerJobTimeout
}

func (w *holdTimeoutWorker) Work(ctx context.Context, job *river.Job[HoldTimeoutArgs]) error {
	ctx, err := job.Args.Context(ctx)
	if err != nil {
		if w.log != nil {
			w.log.ErrorContext(ctx, "work order hold timeout job has invalid tenant context",
				slog.String("kind", job.Args.Kind()),
				slog.Int64("river_job_id", job.ID),
				slog.String("tenant_id", job.Args.TenantID.String()),
				slog.String("work_order_id", job.Args.WorkOrderID.String()),
				slog.Any("error", err))
		}
		return river.JobCancel(err)
	}
	return w.store.ProcessHoldTimeout(ctx, job.Args)
}

// RegisterWorkers registers work order background workers onto a shared River registry.
func RegisterWorkers(w *river.Workers, store *Store, log *slog.Logger) {
	river.AddWorker(w, &holdTimeoutWorker{store: store, log: log})
}

// ProcessHoldTimeout idempotently escalates a work order that is still on hold for the same hold sequence.
func (s *Store) ProcessHoldTimeout(ctx context.Context, args HoldTimeoutArgs) error {
	return s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var (
			woNo            string
			statusStr       string
			holdSeq         int32
			holdEscalatedAt *time.Time
		)
		err := tx.QueryRow(ctx, `
			SELECT wo_no, status, hold_seq, hold_escalated_at
			  FROM public.work_orders
			 WHERE id = $1
			   FOR UPDATE`, args.WorkOrderID).Scan(&woNo, &statusStr, &holdSeq, &holdEscalatedAt)
		if errors.Is(err, db.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		if Status(statusStr) != StatusDitunda || holdSeq != args.HoldSeq || holdEscalatedAt != nil {
			return nil
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.work_orders
			   SET hold_escalated_at = now(),
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, args.WorkOrderID); err != nil {
			return err
		}

		return audit.Record(ctx, tx, audit.Entry{
			Actor:      uuid.Nil,
			Action:     "work_order.hold_escalated",
			EntityType: "work_order",
			EntityID:   args.WorkOrderID,
			Data: map[string]any{
				"wo_no":    woNo,
				"hold_seq": holdSeq,
			},
		})
	})
}
