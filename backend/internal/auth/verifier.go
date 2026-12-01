// Package auth checks who is calling the API.
//
// Keycloak (ADR-0006) logs the user in and issues a signed access token. The
// backend trusts a request only after Verifier has checked that token
// (signature against the realm's published keys, issuer, audience, expiry,
// token type, issuing client) and read the tenant from it. Middleware then
// puts that tenant into the request context; withVerifiedTenant
// (tenantctx.go) is the only place outside tests allowed to call
// tenant.WithID (forbidigo in .golangci.yml).
//
// Roles and permissions are not in the token on purpose: they live in the
// application database and are checked per request (issues #9 and #10).
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// TenantClaim is the access token claim that carries the tenant UUID. The
// Keycloak realm maps it from the admin-only user attribute "tenant_id".
const TenantClaim = "tenant_id"

// ErrInvalidToken means the token cannot be trusted. The reason is wrapped
// for logs; never send it to the client.
var ErrInvalidToken = errors.New("auth: invalid token")

// Identity is what a verified access token says about the caller.
type Identity struct {
	Issuer  string    // the realm ("iss"); subjects are unique per issuer
	Subject string    // Keycloak user id ("sub")
	Tenant  tenant.ID // from the tenant_id claim
	// Email is set only when the token says email_verified=true. Display
	// only: never use it to match or link accounts (invitations, #4, match
	// by invitation token).
	Email string
	Name  string // display only
}

// Verifier checks access tokens issued by one Keycloak realm.
type Verifier struct {
	v       *oidc.IDTokenVerifier
	clients []string
}

// VerifierConfig says which tokens to accept.
type VerifierConfig struct {
	IssuerURL string // must equal the "iss" claim exactly
	Audience  string // must be in the "aud" claim
	JWKSURL   string // the realm's signing keys
	// Clients lists the client ids ("azp") whose tokens are accepted, so a
	// token another client of the realm obtained is refused even if it
	// carries the API audience.
	Clients []string
	// Now overrides the clock (tests only).
	Now func() time.Time
}

// NewVerifier prepares a verifier. Nothing is fetched here, so the backend
// starts even while Keycloak is still booting; keys are fetched on the first
// token and cached (see keySet).
func NewVerifier(cfg VerifierConfig) *Verifier {
	client := &http.Client{
		Timeout: fetchTimeout,
		// Never follow a redirect: the keys must come from OIDC_JWKS_URL
		// itself (validated as https outside development), not wherever a
		// redirect points.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	keys := newKeySet(cfg.JWKSURL, client, 30*time.Second)
	algs := make([]string, len(allowedAlgs))
	for i, a := range allowedAlgs {
		algs[i] = string(a)
	}
	return &Verifier{
		v: oidc.NewVerifier(cfg.IssuerURL, keys, &oidc.Config{
			ClientID:             cfg.Audience,
			SupportedSigningAlgs: algs,
			Now:                  cfg.Now,
		}),
		clients: slices.Clone(cfg.Clients),
	}
}

// accessClaims are the claims read beyond what go-oidc already checks.
type accessClaims struct {
	Type          string `json:"typ"`
	Client        string `json:"azp"`
	Tenant        string `json:"tenant_id"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
}

// Verify checks raw and returns the caller's identity. Every failure wraps
// ErrInvalidToken.
func (v *Verifier) Verify(ctx context.Context, raw string) (Identity, error) {
	// go-oidc checks the signature (keySet), iss, aud, exp, and nbf.
	tok, err := v.v.Verify(ctx, raw)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}

	var c accessClaims
	if err := tok.Claims(&c); err != nil {
		return Identity{}, fmt.Errorf("%w: claims: %w", ErrInvalidToken, err)
	}
	// Keycloak marks access tokens "Bearer" and ID tokens "ID". An ID token
	// is meant for the web app, not as an API credential.
	if c.Type != "Bearer" {
		return Identity{}, fmt.Errorf("%w: typ is %q, want an access token", ErrInvalidToken, c.Type)
	}
	if !slices.Contains(v.clients, c.Client) {
		return Identity{}, fmt.Errorf("%w: client %q is not allowed", ErrInvalidToken, c.Client)
	}
	if strings.TrimSpace(tok.Subject) == "" {
		return Identity{}, fmt.Errorf("%w: no subject", ErrInvalidToken)
	}
	id, err := tenant.Parse(c.Tenant)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %s claim: %w", ErrInvalidToken, TenantClaim, err)
	}

	ident := Identity{Issuer: tok.Issuer, Subject: tok.Subject, Tenant: id, Name: c.Name}
	if c.EmailVerified {
		ident.Email = c.Email
	}
	return ident, nil
}
