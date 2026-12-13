// Package idp integrates with Keycloak's Admin REST API to provision user
// accounts during tenant onboarding and user invitations (issue #4, ADR-0006).
//
// Keycloak remains responsible only for authentication; roles and scopes live
// in PostgreSQL (ADR-0015). Every user created here receives the immutable
// tenant_id attribute matching the inviting tenant.
package idp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const defaultActionsClientID = "nonameproject-web"

var (
	// ErrNotConfigured means Keycloak Admin service-account credentials are
	// not configured in the environment.
	ErrNotConfigured = errors.New("idp: keycloak admin credentials are not configured")
	// ErrEmailAlreadyExists means Keycloak already has a user with this email
	// or username in the realm.
	ErrEmailAlreadyExists = errors.New("idp: user with this email already exists in identity provider")
	// ErrUnavailable means Keycloak could not be reached or returned an
	// unexpected error.
	ErrUnavailable = errors.New("idp: identity provider unavailable")
)

// CreateUserInput describes a user to provision in the identity provider.
type CreateUserInput struct {
	TenantID    tenant.ID
	Email       string
	DisplayName string
	RedirectURI string
}

// CreatedUser identifies the newly provisioned account.
type CreatedUser struct {
	Issuer  string
	Subject string
}

// IdentityAdmin provisions login accounts in the identity provider.
// *KeycloakAdmin is the production implementation; tests use a fake.
type IdentityAdmin interface {
	Configured() bool
	CreateUser(ctx context.Context, in CreateUserInput) (CreatedUser, error)
	DeleteUser(ctx context.Context, subject string) error
}

// KeycloakConfig holds the connection settings for KeycloakAdmin.
type KeycloakConfig struct {
	BaseURL         string
	Realm           string
	IssuerURL       string
	ClientID        string
	ClientSecret    config.Secret
	ActionsClientID string
	HTTPClient      *http.Client
	Logger          *slog.Logger
}

// KeycloakAdmin talks to Keycloak's Admin REST API using OAuth2
// client_credentials on a dedicated service-account client.
type KeycloakAdmin struct {
	baseURL         string
	realm           string
	issuerURL       string
	clientID        string
	clientSecret    config.Secret
	actionsClientID string
	client          *http.Client
	log             *slog.Logger
}

func noRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// NewKeycloakAdmin constructs a KeycloakAdmin client. When ClientID or
// ClientSecret is empty, Configured() returns false and CreateUser returns
// ErrNotConfigured.
func NewKeycloakAdmin(cfg KeycloakConfig) *KeycloakAdmin {
	var c *http.Client
	if cfg.HTTPClient == nil {
		c = &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: noRedirect,
		}
	} else {
		copied := *cfg.HTTPClient
		if copied.CheckRedirect == nil {
			copied.CheckRedirect = noRedirect
		}
		c = &copied
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	realm := strings.TrimSpace(cfg.Realm)
	issuer := strings.TrimRight(strings.TrimSpace(cfg.IssuerURL), "/")
	if issuer == "" && base != "" && realm != "" {
		issuer = base + "/realms/" + realm
	}
	actionsClientID := strings.TrimSpace(cfg.ActionsClientID)
	if actionsClientID == "" {
		actionsClientID = defaultActionsClientID
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &KeycloakAdmin{
		baseURL:         base,
		realm:           realm,
		issuerURL:       issuer,
		clientID:        strings.TrimSpace(cfg.ClientID),
		clientSecret:    cfg.ClientSecret,
		actionsClientID: actionsClientID,
		client:          c,
		log:             logger,
	}
}

// Configured reports whether Keycloak Admin credentials are present.
func (k *KeycloakAdmin) Configured() bool {
	return k != nil && k.baseURL != "" && k.realm != "" && k.clientID != "" && k.clientSecret.Reveal() != ""
}

// CreateUser creates a Keycloak user in the configured realm with the
// tenant_id attribute set, and triggers a password-setup email (best effort).
func (k *KeycloakAdmin) CreateUser(ctx context.Context, in CreateUserInput) (CreatedUser, error) {
	if !k.Configured() {
		return CreatedUser{}, ErrNotConfigured
	}
	token, err := k.fetchToken(ctx)
	if err != nil {
		return CreatedUser{}, err
	}

	first, last := splitName(in.DisplayName)
	payload := map[string]any{
		"username":        in.Email,
		"email":           in.Email,
		"firstName":       first,
		"lastName":        last,
		"enabled":         true,
		"emailVerified":   false,
		"requiredActions": []string{"UPDATE_PASSWORD"},
		"attributes": map[string][]string{
			"tenant_id": {in.TenantID.String()},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return CreatedUser{}, fmt.Errorf("idp: encode user: %w", err)
	}

	usersURL := fmt.Sprintf("%s/admin/realms/%s/users", k.baseURL, url.PathEscape(k.realm))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, usersURL, bytes.NewReader(body))
	if err != nil {
		return CreatedUser{}, fmt.Errorf("idp: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := k.client.Do(req)
	if err != nil {
		return CreatedUser{}, fmt.Errorf("%w: create user: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch resp.StatusCode {
	case http.StatusCreated:
		sub := extractSubject(resp.Header.Get("Location"))
		if sub == "" {
			return CreatedUser{}, fmt.Errorf("%w: missing Location header from keycloak", ErrUnavailable)
		}
		// Trigger set-password email on a best-effort basis so an SMTP hiccup
		// in dev does not break provisioning; log failures so operators notice.
		if err := k.sendActionsEmail(ctx, token, sub, in.RedirectURI); err != nil {
			k.log.WarnContext(ctx, "idp: execute-actions-email failed",
				slog.String("subject", sub), slog.Any("error", err))
		}
		return CreatedUser{Issuer: k.issuerURL, Subject: sub}, nil
	case http.StatusConflict:
		return CreatedUser{}, ErrEmailAlreadyExists
	default:
		return CreatedUser{}, fmt.Errorf("%w: keycloak returned status %d", ErrUnavailable, resp.StatusCode)
	}
}

// DeleteUser removes a user account from the Keycloak realm. A 404 response is
// treated as idempotent success so rollback and revocation cleanup can retry safely.
func (k *KeycloakAdmin) DeleteUser(ctx context.Context, subject string) error {
	if !k.Configured() {
		return ErrNotConfigured
	}
	subject = strings.TrimSpace(subject)
	if subject == "" || subject == "." || subject == ".." {
		return fmt.Errorf("%w: invalid subject", ErrUnavailable)
	}
	token, err := k.fetchToken(ctx)
	if err != nil {
		return err
	}
	userURL := fmt.Sprintf("%s/admin/realms/%s/users/%s",
		k.baseURL, url.PathEscape(k.realm), url.PathEscape(subject))
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, userURL, nil)
	if err != nil {
		return fmt.Errorf("idp: build delete request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := k.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: delete user: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK, http.StatusNotFound:
		return nil
	default:
		return fmt.Errorf("%w: delete user returned status %d", ErrUnavailable, resp.StatusCode)
	}
}

func (k *KeycloakAdmin) fetchToken(ctx context.Context) (string, error) {
	tokenURL := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", k.baseURL, url.PathEscape(k.realm))
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {k.clientID},
		"client_secret": {k.clientSecret.Reveal()},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("idp: build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := k.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: token request: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("%w: token endpoint returned status %d", ErrUnavailable, resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out); err != nil {
		return "", fmt.Errorf("%w: decode token: %w", ErrUnavailable, err)
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("%w: empty access_token from keycloak", ErrUnavailable)
	}
	return out.AccessToken, nil
}

func (k *KeycloakAdmin) sendActionsEmail(ctx context.Context, token, userID, redirectURI string) error {
	endpoint := fmt.Sprintf("%s/admin/realms/%s/users/%s/execute-actions-email",
		k.baseURL, url.PathEscape(k.realm), url.PathEscape(userID))
	if redirectURI != "" {
		q := url.Values{"redirect_uri": {redirectURI}}
		if k.actionsClientID != "" {
			q.Set("client_id", k.actionsClientID)
		}
		endpoint += "?" + q.Encode()
	}
	body := []byte(`["UPDATE_PASSWORD"]`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("idp: build actions email request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := k.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: actions email: %w", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%w: execute-actions-email returned status %d", ErrUnavailable, resp.StatusCode)
	}
	return nil
}

func extractSubject(location string) string {
	location = strings.TrimSpace(location)
	if location == "" {
		return ""
	}
	if u, err := url.Parse(location); err == nil && u.Path != "" {
		location = u.Path
	}
	sub := path.Base(strings.TrimRight(location, "/"))
	if sub == "." || sub == ".." || sub == "/" {
		return ""
	}
	return sub
}

func splitName(full string) (string, string) {
	parts := strings.Fields(full)
	switch len(parts) {
	case 0:
		return "", ""
	case 1:
		return parts[0], ""
	default:
		return parts[0], strings.Join(parts[1:], " ")
	}
}
