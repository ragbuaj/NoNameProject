package tenant

import (
	"context"
)

// Job is embedded in the arguments of every background job that works on
// tenant data, so the tenant travels with the job:
//
//	type ReindexArgs struct {
//		tenant.Job
//		AssetID string `json:"asset_id"`
//	}
//
//	// enqueue, inside a request:
//	job, err := tenant.JobFor(ctx)
//	args := ReindexArgs{Job: job, AssetID: id}
//
//	// first line of the worker:
//	ctx, err := args.Context(ctx)
//
// Marshalling fails when TenantID is empty, so a job cannot be enqueued
// without a tenant.
type Job struct {
	TenantID ID `json:"tenant_id"`
}

// JobFor captures the tenant from ctx for a job that is about to be enqueued.
func JobFor(ctx context.Context) (Job, error) {
	id, err := FromContext(ctx)
	if err != nil {
		return Job{}, err
	}
	return Job{TenantID: id}, nil
}

// NewJob builds a Job for a verified tenant ID (e.g. from a cross-tenant periodic dispatcher).
func NewJob(id ID) Job {
	return Job{TenantID: id}
}

// Context restores the job's tenant into ctx for the worker. On error it
// returns ctx unchanged (never nil), still without a tenant.
func (j Job) Context(ctx context.Context) (context.Context, error) {
	if j.TenantID.IsZero() {
		return ctx, ErrMissing
	}
	return WithID(ctx, j.TenantID), nil
}
