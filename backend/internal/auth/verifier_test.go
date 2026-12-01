package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const (
	testIssuer   = "https://id.example.test/realms/nonameproject"
	testAudience = "nonameproject-api"
	testTenant   = "0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01"
)

var testNow = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// fakeIdP serves a JWKS and signs tokens with the matching key, like a
// Keycloak realm would.
type fakeIdP struct {
	key  *rsa.PrivateKey
	jwks *httptest.Server
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(srv.Close)
	return &fakeIdP{key: key, jwks: srv}
}

func (p *fakeIdP) verifier() *Verifier {
	return NewVerifier(VerifierConfig{
		IssuerURL: testIssuer,
		Audience:  testAudience,
		JWKSURL:   p.jwks.URL,
		Clients:   []string{"nonameproject-web"},
		Now:       func() time.Time { return testNow },
	})
}

// token signs claims with the realm key.
func (p *fakeIdP) token(t *testing.T, claims map[string]any) string {
	t.Helper()
	return sign(t, p.key, jose.RS256, claims)
}

// validClaims is what Keycloak puts in an access token for a tenant user.
func validClaims() map[string]any {
	return map[string]any{
		"iss":            testIssuer,
		"aud":            []string{testAudience, "account"},
		"sub":            "6a3c1b0e-9f0d-4c55-8f3e-0d2a6b7c8e91",
		"exp":            testNow.Add(5 * time.Minute).Unix(),
		"iat":            testNow.Add(-time.Minute).Unix(),
		"typ":            "Bearer",
		"azp":            "nonameproject-web",
		"tenant_id":      testTenant,
		"email":          "alice@demo-a.test",
		"email_verified": true,
		"name":           "Alice Demo",
	}
}

func TestVerifyDropsUnverifiedEmail(t *testing.T) {
	idp := newFakeIdP(t)
	got, err := idp.verifier().Verify(context.Background(),
		idp.token(t, with(func(c map[string]any) { c["email_verified"] = false; c["email"] = "boss@victim.test" })))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if got.Email != "" {
		t.Fatalf("unverified email %q was kept", got.Email)
	}
}

func sign(t *testing.T, key *rsa.PrivateKey, alg jose.SignatureAlgorithm, claims map[string]any) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func with(change func(map[string]any)) map[string]any {
	c := maps.Clone(validClaims())
	change(c)
	return c
}

func TestVerifyAcceptsValidAccessToken(t *testing.T) {
	idp := newFakeIdP(t)
	got, err := idp.verifier().Verify(context.Background(), idp.token(t, validClaims()))
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	want := Identity{
		Issuer:  testIssuer,
		Subject: "6a3c1b0e-9f0d-4c55-8f3e-0d2a6b7c8e91",
		Tenant:  tenant.MustParse(testTenant),
		Email:   "alice@demo-a.test",
		Name:    "Alice Demo",
	}
	if got != want {
		t.Fatalf("identity = %+v, want %+v", got, want)
	}
}

func TestVerifyRejects(t *testing.T) {
	idp := newFakeIdP(t)
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawURLEncoding.EncodeToString
	payload, err := json.Marshal(validClaims())
	if err != nil {
		t.Fatal(err)
	}
	unsigned := b64([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + b64(payload) + "."

	tests := []struct {
		name  string
		token string
	}{
		{"empty", ""},
		{"not a JWT", "hello"},
		{"forged: signed by another key", sign(t, otherKey, jose.RS256, validClaims())},
		{"forged: alg none", unsigned},
		{"forged: payload swapped to another tenant", tamper(t, idp.token(t, validClaims()))},
		{"algorithm outside the allow list (PS256)", sign(t, idp.key, jose.PS256, validClaims())},
		{"expired", idp.token(t, with(func(c map[string]any) { c["exp"] = testNow.Add(-time.Second).Unix() }))},
		{"no expiry", idp.token(t, with(func(c map[string]any) { delete(c, "exp") }))},
		{"wrong issuer", idp.token(t, with(func(c map[string]any) { c["iss"] = "https://id.example.test/realms/other" }))},
		{"wrong audience", idp.token(t, with(func(c map[string]any) { c["aud"] = []string{"account"} }))},
		{"ID token instead of access token", idp.token(t, with(func(c map[string]any) { c["typ"] = "ID" }))},
		{"refresh token instead of access token", idp.token(t, with(func(c map[string]any) { c["typ"] = "Refresh" }))},
		{"issued to a client that is not allowed", idp.token(t, with(func(c map[string]any) { c["azp"] = "some-other-client" }))},
		{"no issuing client", idp.token(t, with(func(c map[string]any) { delete(c, "azp") }))},
		{"not yet valid", idp.token(t, with(func(c map[string]any) { c["nbf"] = testNow.Add(time.Hour).Unix() }))},
		{"no subject", idp.token(t, with(func(c map[string]any) { delete(c, "sub") }))},
		{"no tenant", idp.token(t, with(func(c map[string]any) { delete(c, "tenant_id") }))},
		{"tenant not a UUID", idp.token(t, with(func(c map[string]any) { c["tenant_id"] = "demo-a" }))},
		{"tenant is the nil UUID", idp.token(t, with(func(c map[string]any) { c["tenant_id"] = "00000000-0000-0000-0000-000000000000" }))},
		{"tenant as a list", idp.token(t, with(func(c map[string]any) { c["tenant_id"] = []string{testTenant} }))},
	}

	v := idp.verifier()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := v.Verify(context.Background(), tt.token)
			if !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("err = %v, want ErrInvalidToken", err)
			}
		})
	}
}

// tamper swaps the payload for one with another tenant and keeps the
// original signature.
func tamper(t *testing.T, raw string) string {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("not a compact JWT: %q", raw)
	}
	payload, err := json.Marshal(with(func(c map[string]any) { c["tenant_id"] = "7d1e8f0a-1111-4c2b-9a3d-5e6f7a8b9c0d" }))
	if err != nil {
		t.Fatal(err)
	}
	return parts[0] + "." + base64.RawURLEncoding.EncodeToString(payload) + "." + parts[2]
}
