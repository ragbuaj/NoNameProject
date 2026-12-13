package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// stubResolver records the tenant it saw in ctx and returns err.
type stubResolver struct {
	err        error
	sawTenant  tenant.ID
	sawTenantE error
}

func (s *stubResolver) Resolve(ctx context.Context, _ Identity) (User, error) {
	s.sawTenant, s.sawTenantE = tenant.FromContext(ctx)
	if s.err != nil {
		return User{}, s.err
	}
	return User{ID: uuid.MustParse("11111111-2222-4333-8444-555555555555"), Email: "alice@demo-a.test"}, nil
}

func newTestHandler(t *testing.T, idp *fakeIdP, res Resolver) (http.Handler, *bool) {
	t.Helper()
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		p, ok := PrincipalFrom(r.Context())
		if !ok {
			t.Error("no principal in context")
		}
		got, err := tenant.FromContext(r.Context())
		if err != nil || got != p.Identity.Tenant {
			t.Errorf("tenant in context = %v (%v), want %v", got, err, p.Identity.Tenant)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return Middleware(idp.verifier(), res, slog.New(slog.DiscardHandler))(next), &reached
}

func serve(h http.Handler, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/me", nil)
	for _, v := range header {
		req.Header.Add("Authorization", v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMiddlewareLetsValidTokenThrough(t *testing.T) {
	idp := newFakeIdP(t)
	res := &stubResolver{}
	h, reached := newTestHandler(t, idp, res)

	rec := serve(h, "Bearer "+idp.token(t, validClaims()))
	if rec.Code != http.StatusNoContent || !*reached {
		t.Fatalf("status = %d, reached = %v; want 204, true", rec.Code, *reached)
	}
	if res.sawTenantE != nil || res.sawTenant != tenant.MustParse(testTenant) {
		t.Fatalf("resolver saw tenant %v (%v), want %s", res.sawTenant, res.sawTenantE, testTenant)
	}
}

func TestMiddlewareRejectsMissingOrMalformedCredentials(t *testing.T) {
	idp := newFakeIdP(t)
	valid := idp.token(t, validClaims())
	expired := idp.token(t, with(func(c map[string]any) { c["exp"] = testNow.Add(-time.Second).Unix() }))

	tests := []struct {
		name    string
		headers []string
	}{
		{"no header", nil},
		{"empty bearer", []string{"Bearer "}},
		{"basic auth", []string{"Basic YWxpY2U6c2VjcmV0"}},
		{"token without scheme", []string{valid}},
		{"two headers", []string{"Bearer " + valid, "Bearer " + valid}},
		{"oversized header", []string{"Bearer " + strings.Repeat("a", maxAuthHeader)}},
		{"expired token", []string{"Bearer " + expired}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, reached := newTestHandler(t, idp, &stubResolver{})
			rec := serve(h, tt.headers...)
			if rec.Code != http.StatusUnauthorized || *reached {
				t.Fatalf("status = %d, reached = %v; want 401, false", rec.Code, *reached)
			}
			if !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Bearer") {
				t.Fatalf("WWW-Authenticate = %q", rec.Header().Get("WWW-Authenticate"))
			}
			if body := rec.Body.String(); strings.Contains(body, "expired") || strings.Contains(body, "tenant") {
				t.Fatalf("response leaks the reason: %s", body)
			}
		})
	}
}

func TestMiddlewareMapsResolverErrors(t *testing.T) {
	idp := newFakeIdP(t)
	tests := []struct {
		name     string
		err      error
		want     int
		wantCode string
	}{
		{"unknown tenant", ErrUnknownTenant, http.StatusUnauthorized, "unauthorized"},
		{"tenant mismatch", ErrTenantMismatch, http.StatusUnauthorized, "unauthorized"},
		{"tenant inactive", ErrTenantInactive, http.StatusForbidden, "forbidden"},
		{"user inactive", ErrUserInactive, http.StatusForbidden, "forbidden"},
		{"wrapped user inactive", fmt.Errorf("users: %w", ErrUserInactive), http.StatusForbidden, "forbidden"},
		{"deadline exceeded", context.DeadlineExceeded, http.StatusServiceUnavailable, "unavailable"},
		{"context canceled", context.Canceled, http.StatusServiceUnavailable, "unavailable"},
		{"unavailable", ErrUnavailable, http.StatusServiceUnavailable, "unavailable"},
		{"wrapped unavailable", fmt.Errorf("users: %w", ErrUnavailable), http.StatusServiceUnavailable, "unavailable"},
		{"unexpected db error", errors.New("database down"), http.StatusInternalServerError, "internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, reached := newTestHandler(t, idp, &stubResolver{err: tt.err})
			rec := serve(h, "Bearer "+idp.token(t, validClaims()))
			if rec.Code != tt.want || *reached {
				t.Fatalf("status = %d, reached = %v; want %d, false", rec.Code, *reached, tt.want)
			}
			if !strings.Contains(rec.Body.String(), `"`+tt.wantCode+`"`) {
				t.Fatalf("body = %q, want error code %q", rec.Body.String(), tt.wantCode)
			}
			if strings.Contains(rec.Body.String(), "database") {
				t.Fatalf("response leaks the reason: %s", rec.Body.String())
			}
		})
	}
}
