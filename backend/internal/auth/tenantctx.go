package auth

import (
	"context"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// withVerifiedTenant puts the tenant of a verified token into ctx. It is the
// only production caller of tenant.WithID (forbidigo allows this file and
// nothing else), so a tenant can only come from a token Verifier accepted.
func withVerifiedTenant(ctx context.Context, id Identity) context.Context {
	return tenant.WithID(ctx, id.Tenant)
}
