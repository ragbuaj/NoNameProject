package idp

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

func TestKeycloakAdmin_Unconfigured(t *testing.T) {
	k := NewKeycloakAdmin(KeycloakConfig{
		BaseURL: "http://localhost:8180",
		Realm:   "nonameproject",
	})
	if k.Configured() {
		t.Fatal("expected Configured() = false when credentials are missing")
	}
	_, err := k.CreateUser(t.Context(), CreateUserInput{
		TenantID: tenant.MustParse("a0000000-0000-4000-8000-00000000000a"),
		Email:    "user@example.test",
	})
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
}

func TestKeycloakAdmin_CreateUserSuccess(t *testing.T) {
	var gotTenantAttr string
	var actionsEmailCalled bool
	var gotClientID, gotRedirectURI string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/realms/nonameproject/protocol/openid-connect/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"kc-admin-tok"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/admin/realms/nonameproject/users":
			if r.Header.Get("Authorization") != "Bearer kc-admin-tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var body struct {
				Attributes map[string][]string `json:"attributes"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if vals := body.Attributes["tenant_id"]; len(vals) == 1 {
				gotTenantAttr = vals[0]
			}
			w.Header().Set("Location", "http://kc/admin/realms/nonameproject/users/kc-user-123")
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPut && r.URL.Path == "/admin/realms/nonameproject/users/kc-user-123/execute-actions-email":
			actionsEmailCalled = true
			gotClientID = r.URL.Query().Get("client_id")
			gotRedirectURI = r.URL.Query().Get("redirect_uri")
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tid := tenant.MustParse("a0000000-0000-4000-8000-00000000000a")
	k := NewKeycloakAdmin(KeycloakConfig{
		BaseURL:      srv.URL,
		Realm:        "  nonameproject  ",
		ClientID:     "nonameproject-admin",
		ClientSecret: config.Secret("test-secret"),
		HTTPClient:   srv.Client(),
		Logger:       slog.New(slog.DiscardHandler),
	})
	if !k.Configured() {
		t.Fatal("expected Configured() = true")
	}
	created, err := k.CreateUser(t.Context(), CreateUserInput{
		TenantID:    tid,
		Email:       "andi@example.test",
		DisplayName: "Andi Pratama",
		RedirectURI: "https://app.example.test/auth/callback",
	})
	if err != nil {
		t.Fatalf("CreateUser error = %v", err)
	}
	if created.Subject != "kc-user-123" {
		t.Errorf("Subject = %q, want kc-user-123", created.Subject)
	}
	if created.Issuer != srv.URL+"/realms/nonameproject" {
		t.Errorf("Issuer = %q, want trimmed realm issuer", created.Issuer)
	}
	if gotTenantAttr != tid.String() {
		t.Errorf("tenant_id attribute = %q, want %q", gotTenantAttr, tid.String())
	}
	if !actionsEmailCalled {
		t.Errorf("expected execute-actions-email to be called")
	}
	if gotClientID != "nonameproject-web" {
		t.Errorf("client_id = %q, want nonameproject-web", gotClientID)
	}
	if gotRedirectURI != "https://app.example.test/auth/callback" {
		t.Errorf("redirect_uri = %q, want https://app.example.test/auth/callback", gotRedirectURI)
	}
}

func TestKeycloakAdmin_Conflict(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/realms/nonameproject/protocol/openid-connect/token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"kc-admin-tok"}`))
			return
		}
		w.WriteHeader(http.StatusConflict)
	}))
	defer srv.Close()

	k := NewKeycloakAdmin(KeycloakConfig{
		BaseURL:      srv.URL,
		Realm:        "nonameproject",
		ClientID:     "nonameproject-admin",
		ClientSecret: config.Secret("test-secret"),
		HTTPClient:   srv.Client(),
	})
	_, err := k.CreateUser(t.Context(), CreateUserInput{
		TenantID: tenant.MustParse("a0000000-0000-4000-8000-00000000000a"),
		Email:    "dup@example.test",
	})
	if !errors.Is(err, ErrEmailAlreadyExists) {
		t.Fatalf("err = %v, want ErrEmailAlreadyExists", err)
	}
}

func TestKeycloakAdmin_DeleteUser(t *testing.T) {
	statusBySub := map[string]int{
		"sub-ok":      http.StatusNoContent,
		"sub-missing": http.StatusNotFound,
		"sub-fail":    http.StatusInternalServerError,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/realms/nonameproject/protocol/openid-connect/token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"kc-admin-tok"}`))
			return
		}
		if r.Method == http.MethodDelete {
			if r.Header.Get("Authorization") != "Bearer kc-admin-tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			for sub, code := range statusBySub {
				if r.URL.Path == "/admin/realms/nonameproject/users/"+sub {
					w.WriteHeader(code)
					return
				}
			}
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	k := NewKeycloakAdmin(KeycloakConfig{
		BaseURL:      srv.URL,
		Realm:        "nonameproject",
		ClientID:     "nonameproject-admin",
		ClientSecret: config.Secret("test-secret"),
		HTTPClient:   srv.Client(),
		Logger:       slog.New(slog.DiscardHandler),
	})

	if err := k.DeleteUser(t.Context(), "sub-ok"); err != nil {
		t.Fatalf("DeleteUser(204) error = %v", err)
	}
	if err := k.DeleteUser(t.Context(), "sub-missing"); err != nil {
		t.Fatalf("DeleteUser(404) error = %v, want nil (idempotent)", err)
	}
	if err := k.DeleteUser(t.Context(), "sub-fail"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("DeleteUser(500) error = %v, want ErrUnavailable", err)
	}
	if err := k.DeleteUser(t.Context(), ".."); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("DeleteUser(..) error = %v, want ErrUnavailable", err)
	}

	unconfigured := NewKeycloakAdmin(KeycloakConfig{BaseURL: srv.URL, Realm: "nonameproject"})
	if err := unconfigured.DeleteUser(t.Context(), "sub-ok"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("unconfigured DeleteUser error = %v, want ErrNotConfigured", err)
	}
}

func TestKeycloakAdmin_RefusesRedirects(t *testing.T) {
	redirectFollowed := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/realms/nonameproject/protocol/openid-connect/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"kc-admin-tok"}`))
		case "/admin/realms/nonameproject/users":
			http.Redirect(w, r, "/leaked", http.StatusFound)
		case "/leaked":
			redirectFollowed = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	k := NewKeycloakAdmin(KeycloakConfig{
		BaseURL:      srv.URL,
		Realm:        "nonameproject",
		ClientID:     "nonameproject-admin",
		ClientSecret: config.Secret("test-secret"),
		HTTPClient:   srv.Client(),
		Logger:       slog.New(slog.DiscardHandler),
	})
	_, err := k.CreateUser(t.Context(), CreateUserInput{
		TenantID: tenant.MustParse("a0000000-0000-4000-8000-00000000000a"),
		Email:    "redir@example.test",
	})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("CreateUser on 302 error = %v, want ErrUnavailable", err)
	}
	if redirectFollowed {
		t.Fatal("client followed HTTP redirect; bearer token could leak")
	}
}

func TestExtractSubject(t *testing.T) {
	cases := map[string]string{
		"":    "",
		"   ": "",
		"/":   "",
		".":   "",
		"..":  "",
		"http://kc/admin/realms/nonameproject/users/..":           "",
		"http://kc/admin/realms/nonameproject/users/.":            "",
		"http://kc/admin/realms/nonameproject/users/kc-user-456":  "kc-user-456",
		"http://kc/admin/realms/nonameproject/users/kc-user-456/": "kc-user-456",
		"/admin/realms/nonameproject/users/kc-user-789":           "kc-user-789",
	}
	for in, want := range cases {
		if got := extractSubject(in); got != want {
			t.Errorf("extractSubject(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKeycloakAdmin_SendActionsEmailNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	k := NewKeycloakAdmin(KeycloakConfig{
		BaseURL:      srv.URL,
		Realm:        "nonameproject",
		ClientID:     "nonameproject-admin",
		ClientSecret: config.Secret("test-secret"),
		HTTPClient:   srv.Client(),
		Logger:       slog.New(slog.DiscardHandler),
	})
	err := k.sendActionsEmail(t.Context(), "tok", "kc-user-123", "https://app.example.test/auth/callback")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("sendActionsEmail(502) error = %v, want ErrUnavailable", err)
	}
}
