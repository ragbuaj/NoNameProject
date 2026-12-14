package pm

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeTenantLister struct {
	ids []tenant.ID
	err error
}

func (f fakeTenantLister) ListActivePMTenantIDs(context.Context) ([]tenant.ID, error) {
	return f.ids, f.err
}

type enqueuedCall struct {
	args river.JobArgs
	opts *river.InsertOpts
}

type fakeDirectEnqueuer struct {
	calls []enqueuedCall
	err   error
}

func (f *fakeDirectEnqueuer) EnqueueDirect(_ context.Context, args river.JobArgs, opts *river.InsertOpts) error {
	f.calls = append(f.calls, enqueuedCall{args: args, opts: opts})
	return f.err
}

func TestWorkerJobArgsAndOptions(t *testing.T) {
	if got := (DispatchArgs{}).Kind(); got != "pm_wo_dispatch" {
		t.Fatalf("DispatchArgs.Kind() = %q, want pm_wo_dispatch", got)
	}
	dispatchOpts := (DispatchArgs{}).InsertOpts()
	if dispatchOpts.MaxAttempts != dispatchMaxAttempts {
		t.Fatalf("DispatchArgs.MaxAttempts = %d, want %d", dispatchOpts.MaxAttempts, dispatchMaxAttempts)
	}

	if got := (GenerateArgs{}).Kind(); got != "pm_wo_generate" {
		t.Fatalf("GenerateArgs.Kind() = %q, want pm_wo_generate", got)
	}
	genOpts := (GenerateArgs{}).InsertOpts()
	if genOpts.MaxAttempts != generateMaxAttempts {
		t.Fatalf("GenerateArgs.MaxAttempts = %d, want %d", genOpts.MaxAttempts, generateMaxAttempts)
	}
	if !genOpts.UniqueOpts.ByArgs {
		t.Fatalf("GenerateArgs.InsertOpts().UniqueOpts.ByArgs = false, want true")
	}

	periodic := PeriodicJobs()
	if len(periodic) != 1 {
		t.Fatalf("len(PeriodicJobs()) = %d, want 1", len(periodic))
	}
}

func TestDispatchWorkerEnqueuesActiveTenants(t *testing.T) {
	t1 := tenant.MustParse(uuid.NewString())
	t2 := tenant.MustParse(uuid.NewString())
	store := NewStore(nil)
	enq := &fakeDirectEnqueuer{}
	store.SetJobs(enq)

	fixedTime := time.Date(2026, 12, 14, 15, 30, 0, 0, time.UTC)
	w := &dispatchWorker{
		tenants: fakeTenantLister{ids: []tenant.ID{t1, t2}},
		store:   store,
		now:     func() time.Time { return fixedTime },
	}

	job := &river.Job[DispatchArgs]{
		JobRow: &rivertype.JobRow{ID: 42},
		Args:   DispatchArgs{},
	}
	if err := w.Work(context.Background(), job); err != nil {
		t.Fatalf("dispatchWorker.Work() error = %v", err)
	}
	if len(enq.calls) != 2 {
		t.Fatalf("enqueued %d jobs, want 2", len(enq.calls))
	}
	for i, wantTID := range []tenant.ID{t1, t2} {
		args, ok := enq.calls[i].args.(GenerateArgs)
		if !ok {
			t.Fatalf("call[%d] args type = %T, want GenerateArgs", i, enq.calls[i].args)
		}
		if args.TenantID != wantTID {
			t.Fatalf("call[%d] tenant_id = %s, want %s", i, args.TenantID, wantTID)
		}
		if args.RunBucket != "2026-12-14T15" {
			t.Fatalf("call[%d] run_bucket = %q, want 2026-12-14T15", i, args.RunBucket)
		}
		if enq.calls[i].opts == nil || !enq.calls[i].opts.UniqueOpts.ByArgs || enq.calls[i].opts.MaxAttempts != generateMaxAttempts {
			t.Fatalf("call[%d] unexpected opts: %+v", i, enq.calls[i].opts)
		}
	}
}

func TestGenerateWorkerCancelsInvalidTenant(t *testing.T) {
	w := &generateWorker{store: NewStore(nil)}
	job := &river.Job[GenerateArgs]{
		JobRow: &rivertype.JobRow{ID: 99},
		Args:   GenerateArgs{RunBucket: "2026-12-14T15"},
	}

	err := w.Work(context.Background(), job)
	if err == nil {
		t.Fatal("expected error for missing tenant context, got nil")
	}
	var cancelErr *river.JobCancelError
	if !errors.As(err, &cancelErr) {
		t.Fatalf("expected river.JobCancelError, got %T: %v", err, err)
	}
}
