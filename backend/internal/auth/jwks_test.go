package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// rotatingJWKS serves whatever keys it currently holds and counts fetches.
type rotatingJWKS struct {
	mu      sync.Mutex
	keys    []jose.JSONWebKey
	fetches atomic.Int32
	srv     *httptest.Server
}

func newRotatingJWKS(t *testing.T) *rotatingJWKS {
	t.Helper()
	r := &rotatingJWKS{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.fetches.Add(1)
		r.mu.Lock()
		set := jose.JSONWebKeySet{Keys: r.keys}
		r.mu.Unlock()
		_ = json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *rotatingJWKS) publish(kid string, key *rsa.PrivateKey, use string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.keys = append(r.keys, jose.JSONWebKey{Key: &key.PublicKey, KeyID: kid, Algorithm: "RS256", Use: use})
}

func signKID(t *testing.T, key *rsa.PrivateKey, kid string) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", kid))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(map[string]any{"sub": "x"}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestKeySetPicksUpRotatedKey(t *testing.T) {
	jwks := newRotatingJWKS(t)
	oldKey, newKey := newRSAKey(t), newRSAKey(t)
	jwks.publish("old", oldKey, "sig")

	now := time.Unix(0, 0)
	ks := newKeySet(jwks.srv.URL, jwks.srv.Client(), 30*time.Second)
	ks.now = func() time.Time { return now }
	ctx := context.Background()

	if _, err := ks.VerifySignature(ctx, signKID(t, oldKey, "old")); err != nil {
		t.Fatalf("old key: %v", err)
	}
	// Cached: no second fetch for a known key.
	if _, err := ks.VerifySignature(ctx, signKID(t, oldKey, "old")); err != nil {
		t.Fatalf("old key again: %v", err)
	}
	if got := jwks.fetches.Load(); got != 1 {
		t.Fatalf("fetches = %d, want 1", got)
	}

	jwks.publish("new", newKey, "sig")
	now = now.Add(31 * time.Second)
	if _, err := ks.VerifySignature(ctx, signKID(t, newKey, "new")); err != nil {
		t.Fatalf("rotated key: %v", err)
	}
}

func TestKeySetThrottlesUnknownKeyIDs(t *testing.T) {
	jwks := newRotatingJWKS(t)
	key := newRSAKey(t)
	jwks.publish("k1", key, "sig")

	now := time.Unix(0, 0)
	ks := newKeySet(jwks.srv.URL, jwks.srv.Client(), 30*time.Second)
	ks.now = func() time.Time { return now }
	ctx := context.Background()

	for i := range 50 {
		_, err := ks.VerifySignature(ctx, signKID(t, key, "made-up"))
		if !errors.Is(err, errUnknownKey) {
			t.Fatalf("attempt %d: err = %v, want errUnknownKey", i, err)
		}
	}
	if got := jwks.fetches.Load(); got != 1 {
		t.Fatalf("50 unknown key ids caused %d fetches, want 1", got)
	}
}

func TestKeySetStopsTrustingRemovedKey(t *testing.T) {
	jwks := newRotatingJWKS(t)
	leaked, fresh := newRSAKey(t), newRSAKey(t)
	jwks.publish("leaked", leaked, "sig")
	jwks.publish("fresh", fresh, "sig")

	now := time.Unix(0, 0)
	ks := newKeySet(jwks.srv.URL, jwks.srv.Client(), 30*time.Second)
	ks.now = func() time.Time { return now }
	ctx := context.Background()
	if _, err := ks.VerifySignature(ctx, signKID(t, leaked, "leaked")); err != nil {
		t.Fatal(err)
	}

	// The admin removes the leaked key from the realm.
	jwks.mu.Lock()
	jwks.keys = jwks.keys[1:]
	jwks.mu.Unlock()

	now = now.Add(keyMaxAge + time.Second)
	if _, err := ks.VerifySignature(ctx, signKID(t, leaked, "leaked")); !errors.Is(err, errUnknownKey) {
		t.Fatalf("removed key after max age: err = %v, want errUnknownKey", err)
	}
	if _, err := ks.VerifySignature(ctx, signKID(t, fresh, "fresh")); err != nil {
		t.Fatalf("remaining key: %v", err)
	}
}

func TestKeySetKeepsRecentKeysWhileKeycloakIsDown(t *testing.T) {
	jwks := newRotatingJWKS(t)
	key := newRSAKey(t)
	jwks.publish("k1", key, "sig")

	now := time.Unix(0, 0)
	ks := newKeySet(jwks.srv.URL, jwks.srv.Client(), 30*time.Second)
	ks.now = func() time.Time { return now }
	ctx := context.Background()
	if _, err := ks.VerifySignature(ctx, signKID(t, key, "k1")); err != nil {
		t.Fatal(err)
	}

	jwks.srv.Close()
	now = now.Add(keyMaxAge + time.Second)
	if _, err := ks.VerifySignature(ctx, signKID(t, key, "k1")); err != nil {
		t.Fatalf("within grace while Keycloak is down: %v", err)
	}
	now = now.Add(keyGrace)
	if _, err := ks.VerifySignature(ctx, signKID(t, key, "k1")); err == nil {
		t.Fatal("key past the grace window was still trusted")
	}
}

func TestKeySetIgnoresEncryptionKeys(t *testing.T) {
	jwks := newRotatingJWKS(t)
	sigKey, encKey := newRSAKey(t), newRSAKey(t)
	jwks.publish("sig", sigKey, "sig")
	jwks.publish("enc", encKey, "enc")

	ks := newKeySet(jwks.srv.URL, jwks.srv.Client(), 30*time.Second)
	if _, err := ks.VerifySignature(context.Background(), signKID(t, encKey, "enc")); err == nil {
		t.Fatal("token signed with the encryption key was accepted")
	}
}
