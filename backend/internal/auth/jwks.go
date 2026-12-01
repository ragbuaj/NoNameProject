package auth

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
)

// allowedAlgs is the only signature algorithm accepted. Keycloak signs
// access tokens with RS256 by default; a fixed list rules out "none" and
// HMAC algorithm-confusion tricks.
var allowedAlgs = []jose.SignatureAlgorithm{jose.RS256}

const (
	// maxJWKSBytes bounds the key set response; a realm publishes a few keys.
	maxJWKSBytes = 1 << 20
	// fetchTimeout bounds one JWKS download.
	fetchTimeout = 5 * time.Second
	// keyMaxAge: cached keys are refreshed after this, so a key removed from
	// the realm (rotated out, or revoked after a leak) stops being trusted.
	keyMaxAge = 10 * time.Minute
	// keyGrace: if Keycloak cannot be reached, keys fetched within this
	// window are still used, so a short Keycloak outage does not log
	// everyone out. Past it, tokens are refused.
	keyGrace = time.Hour
	// coldRetry is the refetch limit while no key was ever loaded (Keycloak
	// still booting), shorter than minRefresh so the API recovers quickly.
	coldRetry = 2 * time.Second
)

var errUnknownKey = errors.New("auth: token signed with an unknown key")

// keySet verifies token signatures against the realm's published keys
// (JWKS). Keys are cached for keyMaxAge. A token with an unknown key id, or
// a stale cache, triggers a refetch, but at most once per minRefresh, so a
// flood of tokens with made-up key ids cannot become a flood of requests to
// Keycloak.
type keySet struct {
	url        string
	client     *http.Client
	minRefresh time.Duration
	now        func() time.Time

	mu        sync.RWMutex
	keys      map[string]jose.JSONWebKey
	fetchedAt time.Time

	// fetching serializes fetches; a channel (not a mutex) so a waiting
	// request can give up when its client goes away.
	fetching    chan struct{}
	lastAttempt time.Time // guarded by fetching
}

func newKeySet(url string, client *http.Client, minRefresh time.Duration) *keySet {
	return &keySet{url: url, client: client, minRefresh: minRefresh, now: time.Now, fetching: make(chan struct{}, 1)}
}

// VerifySignature implements oidc.KeySet. It returns the signed payload.
func (s *keySet) VerifySignature(ctx context.Context, raw string) ([]byte, error) {
	sig, err := jose.ParseSignedCompact(raw, allowedAlgs)
	if err != nil {
		return nil, fmt.Errorf("auth: parse token: %w", err)
	}
	if len(sig.Signatures) != 1 {
		return nil, errors.New("auth: token must carry exactly one signature")
	}
	kid := sig.Signatures[0].Header.KeyID
	if kid == "" {
		return nil, errors.New("auth: token has no key id")
	}
	key, err := s.key(ctx, kid)
	if err != nil {
		return nil, err
	}
	payload, err := sig.Verify(key.Key)
	if err != nil {
		return nil, fmt.Errorf("auth: verify signature: %w", err)
	}
	return payload, nil
}

type lookup struct {
	key   jose.JSONWebKey
	found bool
	age   time.Duration
	empty bool // no key was ever loaded
}

func (s *keySet) lookup(kid string) lookup {
	s.mu.RLock()
	defer s.mu.RUnlock()
	k, ok := s.keys[kid]
	return lookup{key: k, found: ok, age: s.now().Sub(s.fetchedAt), empty: s.keys == nil}
}

func (s *keySet) key(ctx context.Context, kid string) (jose.JSONWebKey, error) {
	if l := s.lookup(kid); l.found && l.age < keyMaxAge {
		return l.key, nil
	}

	select {
	case s.fetching <- struct{}{}:
		defer func() { <-s.fetching }()
	case <-ctx.Done():
		return jose.JSONWebKey{}, fmt.Errorf("auth: waiting for jwks: %w", ctx.Err())
	}

	// Another request may have refreshed the cache while this one waited.
	l := s.lookup(kid)
	if l.found && l.age < keyMaxAge {
		return l.key, nil
	}
	wait := s.minRefresh
	if l.empty {
		wait = coldRetry
	}
	if !s.lastAttempt.IsZero() && s.now().Sub(s.lastAttempt) < wait {
		return s.stale(l)
	}
	s.lastAttempt = s.now()

	// Detached from the request: one client hanging up must not fail the
	// fetch for everyone else waiting on it.
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
	defer cancel()
	keys, err := s.fetch(fetchCtx)
	if err != nil {
		if l.found && l.age < keyGrace {
			return l.key, nil // Keycloak unreachable; keep using a recent key
		}
		return jose.JSONWebKey{}, err
	}
	s.mu.Lock()
	s.keys, s.fetchedAt = keys, s.now()
	s.mu.Unlock()

	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return jose.JSONWebKey{}, errUnknownKey
}

// stale answers while a refetch is throttled: a known key still inside the
// grace window is used, anything else is refused.
func (s *keySet) stale(l lookup) (jose.JSONWebKey, error) {
	if l.found && l.age < keyGrace {
		return l.key, nil
	}
	return jose.JSONWebKey{}, errUnknownKey
}

// fetch downloads the JWKS and keeps only public RSA signing keys usable
// with RS256 (Keycloak also publishes an encryption key).
func (s *keySet) fetch(ctx context.Context) (map[string]jose.JSONWebKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, fmt.Errorf("auth: jwks request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth: fetch jwks: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: fetch jwks: status %d", resp.StatusCode)
	}

	var set jose.JSONWebKeySet
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxJWKSBytes)).Decode(&set); err != nil {
		return nil, fmt.Errorf("auth: decode jwks: %w", err)
	}
	keys := make(map[string]jose.JSONWebKey, len(set.Keys))
	for _, k := range set.Keys {
		if _, isRSA := k.Key.(*rsa.PublicKey); !isRSA || k.KeyID == "" || !k.Valid() {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if k.Algorithm != "" && k.Algorithm != string(jose.RS256) {
			continue
		}
		keys[k.KeyID] = k
	}
	if len(keys) == 0 {
		return nil, errors.New("auth: jwks has no usable signing key")
	}
	return keys, nil
}
