// Package tenant carries the current tenant through a request or job.
//
// The tenant is set once, from a verified source (the access token, or the
// arguments of a job that a tenant request enqueued), with WithID. Everything
// downstream reads it from the context: the database helper (internal/db),
// cache keys, object storage keys, background jobs, and log lines. Nothing
// takes a tenant ID as a free-form parameter, so a handler cannot pick
// another tenant by passing a different value.
package tenant

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// ID identifies a tenant. The zero value means "no tenant".
type ID struct{ u uuid.UUID }

// ErrMissing is returned when a context carries no tenant.
var ErrMissing = errors.New("tenant: no tenant in context")

// Parse reads a tenant ID in canonical UUID form. The nil UUID is rejected,
// because it would mean "no tenant".
func Parse(s string) (ID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return ID{}, fmt.Errorf("tenant: invalid id: %w", err)
	}
	if u == uuid.Nil {
		return ID{}, errors.New("tenant: id must not be the nil UUID")
	}
	return ID{u: u}, nil
}

// MustParse is Parse for constants in tests; it panics on bad input.
func MustParse(s string) ID {
	id, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return id
}

// IsZero reports whether id is the "no tenant" value.
func (id ID) IsZero() bool { return id.u == uuid.Nil }

// String returns the canonical UUID form.
func (id ID) String() string { return id.u.String() }

// MarshalText lets IDs travel in JSON job arguments. The zero ID is refused,
// so a job can never be enqueued without a tenant.
func (id ID) MarshalText() ([]byte, error) {
	if id.IsZero() {
		return nil, ErrMissing
	}
	return []byte(id.u.String()), nil
}

// UnmarshalText is the inverse of MarshalText and rejects the nil UUID.
func (id *ID) UnmarshalText(b []byte) error {
	parsed, err := Parse(string(b))
	if err != nil {
		return err
	}
	*id = parsed
	return nil
}

type ctxKey struct{}

// WithID returns a context that carries the tenant. Call it only where the
// tenant comes from a verified source.
func WithID(ctx context.Context, id ID) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// FromContext returns the tenant in ctx, or ErrMissing.
func FromContext(ctx context.Context) (ID, error) {
	id, ok := ctx.Value(ctxKey{}).(ID)
	if !ok || id.IsZero() {
		return ID{}, ErrMissing
	}
	return id, nil
}
