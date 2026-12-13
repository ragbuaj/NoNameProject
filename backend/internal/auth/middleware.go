package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// Errors a Resolver returns. Middleware maps them to HTTP status codes.
var (
	// ErrUnknownTenant: the token names a tenant the database does not have.
	ErrUnknownTenant = errors.New("auth: unknown tenant")
	// ErrTenantMismatch: the account is already linked to another tenant.
	ErrTenantMismatch = errors.New("auth: account belongs to another tenant")
	// ErrTenantInactive: the tenant exists but is suspended.
	ErrTenantInactive = errors.New("auth: tenant is not active")
	// ErrUserInactive: the user is disabled, or has no account in this
	// tenant and automatic sign-up is off (invitations come in issue #4).
	ErrUserInactive = errors.New("auth: user has no active account")
	// ErrUnavailable: a transient database failure prevented resolving the user.
	ErrUnavailable = errors.New("auth: service unavailable")
)

// User is the application account behind a token (table users).
type User struct {
	ID          uuid.UUID
	EmployeeID  *uuid.UUID // nil until linked to an employee (issue #7)
	Email       string
	DisplayName string
}

// Principal is the authenticated caller of a request.
type Principal struct {
	Identity Identity
	User     User
}

// TokenVerifier checks a raw access token. *Verifier implements it.
type TokenVerifier interface {
	Verify(ctx context.Context, raw string) (Identity, error)
}

// Resolver finds (or, on first login, creates) the user behind an identity.
// It runs with the token's tenant already in ctx, so it reads the database
// through db.InTx under that tenant's Row-Level Security.
type Resolver interface {
	Resolve(ctx context.Context, id Identity) (User, error)
}

// maxAuthHeader bounds the Authorization header. Keycloak access tokens are
// a few KB; anything far larger is not worth parsing.
const maxAuthHeader = 8 << 10

type principalKey struct{}

// PrincipalFrom returns the caller of an authenticated request.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// Middleware lets a request through only with a valid access token for an
// active user of an active tenant. It puts the tenant (tenant.FromContext)
// and the Principal into the request context.
//
// Responses carry no reason, so a caller cannot probe which check failed;
// the reason goes to the log, never the token itself.
func Middleware(v TokenVerifier, r Resolver, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()

			raw, ok := bearerToken(req)
			if !ok {
				unauthorized(w, false)
				return
			}
			id, err := v.Verify(ctx, raw)
			if err != nil {
				log.DebugContext(ctx, "access token rejected", slog.Any("error", err))
				unauthorized(w, true)
				return
			}

			ctx = withVerifiedTenant(ctx, id)
			user, err := r.Resolve(ctx, id)
			switch {
			case err == nil:
			case errors.Is(err, ErrUnknownTenant), errors.Is(err, ErrTenantMismatch):
				log.WarnContext(ctx, "token tenant rejected", slog.String("subject", id.Subject), slog.Any("error", err))
				unauthorized(w, true)
				return
			case errors.Is(err, ErrTenantInactive), errors.Is(err, ErrUserInactive):
				log.InfoContext(ctx, "account not active", slog.String("subject", id.Subject), slog.Any("error", err))
				writeError(w, http.StatusForbidden, "forbidden")
				return
			case isTransientResolveError(err):
				log.WarnContext(ctx, "resolve user unavailable", slog.Any("error", err))
				writeError(w, http.StatusServiceUnavailable, "unavailable")
				return
			default:
				log.ErrorContext(ctx, "resolve user", slog.Any("error", err))
				writeError(w, http.StatusInternalServerError, "internal")
				return
			}

			ctx = context.WithValue(ctx, principalKey{}, Principal{Identity: id, User: user})
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	}
}

func isTransientResolveError(err error) bool {
	return errors.Is(err, ErrUnavailable) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// bearerToken reads "Authorization: Bearer <token>". Tokens in the query
// string or cookies are not accepted: they leak into logs and invite CSRF.
func bearerToken(r *http.Request) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 || len(values[0]) > maxAuthHeader {
		return "", false
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

func unauthorized(w http.ResponseWriter, invalidToken bool) {
	challenge := `Bearer realm="nonameproject"`
	if invalidToken {
		challenge += `, error="invalid_token"`
	}
	w.Header().Set("WWW-Authenticate", challenge)
	writeError(w, http.StatusUnauthorized, "unauthorized")
}

func writeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}
