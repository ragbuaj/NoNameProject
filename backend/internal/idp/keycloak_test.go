package idp

import (
	"encoding/json"
	"errors"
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
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tid := tenant.MustParse("a0000000-0000-4000-8000-00000000000a")
	k := NewKeycloakAdmin(KeycloakConfig{
		BaseURL:      srv.URL,
		Realm:        "nonameproject",
		IssuerURL:    srv.URL + "/realms/nonameproject",
		ClientID:     "nonameproject-admin",
		ClientSecret: config.Secret("test-secret"),
		HTTPClient:   srv.Client(),
	})
	if !k.Configured() {
		t.Fatal("expected Configured() = true")
	}
	created, err := k.CreateUser(t.Context(), CreateUserInput{
		TenantID:    tid,
		Email:       "andi@example.test",
		DisplayName: "Andi Pratama",
		RedirectURI: "https://app.example.test",
	})
	if err != nil {
		t.Fatalf("CreateUser error = %v", err)
	}
	if created.Subject != "kc-user-123" {
		t.Errorf("Subject = %q, want kc-user-123", created.Subject)
	}
	if created.Issuer != srv.URL+"/realms/nonameproject" {
		t.Errorf("Issuer = %q", created.Issuer)
	}
	if gotTenantAttr != tid.String() {
		t.Errorf("tenant_id attribute = %q, want %q", gotTenantAttr, tid.String())
	}
	if !actionsEmailCalled {
		t.Errorf("expected execute-actions-email to be called")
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
