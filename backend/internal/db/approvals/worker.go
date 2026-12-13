package approvals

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

// ReminderArgs schedules an SLA reminder for a pending approval step.
type ReminderArgs struct {
	tenant.Job
	RequestID     uuid.UUID `json:"request_id"`
	StepNo        int       `json:"step_no"`
	Round         int       `json:"round"`
	EscalationSeq int       `json:"escalation_seq,omitempty"`
}

func (ReminderArgs) Kind() string { return "approval_reminder" }

func (ReminderArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: workerMaxAttempts,
		UniqueOpts:  river.UniqueOpts{ByArgs: true},
	}
}

// TimeoutArgs schedules an SLA timeout escalation for a pending approval step.
type TimeoutArgs struct {
	tenant.Job
	RequestID     uuid.UUID `json:"request_id"`
	StepNo        int       `json:"step_no"`
	Round         int       `json:"round"`
	EscalationSeq int       `json:"escalation_seq,omitempty"`
}

func (TimeoutArgs) Kind() string { return "approval_timeout" }

func (TimeoutArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: workerMaxAttempts,
		UniqueOpts:  river.UniqueOpts{ByArgs: true},
	}
}

type reminderWorker struct {
	river.WorkerDefaults[ReminderArgs]
	store *Store
	log   *slog.Logger
}

func (w *reminderWorker) Timeout(*river.Job[ReminderArgs]) time.Duration { return workerJobTimeout }

func (w *reminderWorker) Work(ctx context.Context, job *river.Job[ReminderArgs]) error {
	ctx, err := job.Args.Context(ctx)
	if err != nil {
		return cancelBadTenantJob(ctx, w.log, job.Args.Kind(), job.ID, job.Args.Job, job.Args.RequestID, err)
	}
	return w.store.ProcessReminder(ctx, job.Args)
}

type timeoutWorker struct {
	river.WorkerDefaults[TimeoutArgs]
	store *Store
	log   *slog.Logger
}

func (w *timeoutWorker) Timeout(*river.Job[TimeoutArgs]) time.Duration { return workerJobTimeout }

func (w *timeoutWorker) Work(ctx context.Context, job *river.Job[TimeoutArgs]) error {
	ctx, err := job.Args.Context(ctx)
	if err != nil {
		return cancelBadTenantJob(ctx, w.log, job.Args.Kind(), job.ID, job.Args.Job, job.Args.RequestID, err)
	}
	return w.store.ProcessTimeout(ctx, job.Args)
}

// RegisterWorkers registers the approval reminder and timeout workers onto a shared River registry.
func RegisterWorkers(w *river.Workers, store *Store, log *slog.Logger) {
	river.AddWorker(w, &reminderWorker{store: store, log: log})
	river.AddWorker(w, &timeoutWorker{store: store, log: log})
}

func cancelBadTenantJob(
	ctx context.Context,
	log *slog.Logger,
	kind string,
	riverJobID int64,
	tj tenant.Job,
	requestID uuid.UUID,
	err error,
) error {
	if log != nil {
		log.ErrorContext(ctx, "approval job has invalid tenant context",
			slog.String("kind", kind),
			slog.Int64("river_job_id", riverJobID),
			slog.String("tenant_id", tj.TenantID.String()),
			slog.String("request_id", requestID.String()),
			slog.Any("error", err))
	}
	return river.JobCancel(err)
}

// ProcessReminder idempotently records a reminder for a still-pending step.
func (s *Store) ProcessReminder(ctx context.Context, args ReminderArgs) error {
	return s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		req, err := lockRequestTx(ctx, tx, args.RequestID)
		if errors.Is(err, db.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if req.Status != StatusPending || int(req.CurrentStepNo) != args.StepNo || int(req.Round) != args.Round {
			return nil
		}

		step, err := getRequestStepTx(ctx, tx, req.ID, req.CurrentStepNo)
		if err != nil {
			return err
		}
		if step.Status != StepPending || step.RemindedAt != nil {
			return nil
		}

		var escCount int
		if err := tx.QueryRow(ctx, `
			SELECT count(*)
			  FROM public.approval_actions
			 WHERE request_id = $1 AND step_no = $2 AND action = 'ESCALATED'`,
			req.ID, req.CurrentStepNo,
		).Scan(&escCount); err != nil {
			return err
		}
		if escCount != args.EscalationSeq {
			return nil
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.approval_request_steps
			   SET reminded_at = now()
			 WHERE id = $1`, step.ID); err != nil {
			return err
		}
		if err := insertActionTx(ctx, tx, req.ID, req.CurrentStepNo, ActionReminded, nil, nil, "reminder"); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      uuid.Nil,
			Action:     "approval_request.reminded",
			EntityType: "approval_request",
			EntityID:   req.ID,
			Data: map[string]any{
				"document_type": string(req.DocumentType),
				"document_id":   req.DocumentID.String(),
				"step_no":       req.CurrentStepNo,
			},
		})
	})
}

// ProcessTimeout idempotently escalates a pending step whose due_at has elapsed.
func (s *Store) ProcessTimeout(ctx context.Context, args TimeoutArgs) error {
	return s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		req, err := lockRequestTx(ctx, tx, args.RequestID)
		if errors.Is(err, db.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if req.Status != StatusPending || int(req.CurrentStepNo) != args.StepNo || int(req.Round) != args.Round {
			return nil
		}

		step, err := getRequestStepTx(ctx, tx, req.ID, req.CurrentStepNo)
		if err != nil {
			return err
		}
		if step.Status != StepPending || step.DueAt == nil {
			return nil
		}

		var escCount int
		if err := tx.QueryRow(ctx, `
			SELECT count(*)
			  FROM public.approval_actions
			 WHERE request_id = $1 AND step_no = $2 AND action = 'ESCALATED'`,
			req.ID, req.CurrentStepNo,
		).Scan(&escCount); err != nil {
			return err
		}
		if escCount != args.EscalationSeq {
			return nil
		}

		var overdue bool
		if err := tx.QueryRow(ctx, `SELECT $1::timestamptz <= now()`, *step.DueAt).Scan(&overdue); err != nil {
			return err
		}
		if !overdue {
			return nil
		}

		if err := insertActionTx(ctx, tx, req.ID, req.CurrentStepNo, ActionEscalated, nil, nil, "timeout"); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      uuid.Nil,
			Action:     "approval_request.escalated",
			EntityType: "approval_request",
			EntityID:   req.ID,
			Data: map[string]any{
				"document_type": string(req.DocumentType),
				"document_id":   req.DocumentID.String(),
				"step_no":       req.CurrentStepNo,
				"reason":        "timeout",
			},
		}); err != nil {
			return err
		}
		return s.escalateStepTx(ctx, tx, req, step)
	})
}
