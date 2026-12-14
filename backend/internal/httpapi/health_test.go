package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestRoutes(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)

	tests := []struct {
		name       string
		method     string
		path       string
		dbErr      error
		wantStatus int
		wantBody   map[string]string
	}{
		{
			name: "healthz ok", method: http.MethodGet, path: "/healthz",
			wantStatus: http.StatusOK, wantBody: map[string]string{"status": "ok"},
		},
		{
			name: "healthz ignores database", method: http.MethodGet, path: "/healthz", dbErr: errors.New("down"),
			wantStatus: http.StatusOK, wantBody: map[string]string{"status": "ok"},
		},
		{
			name: "readyz database up", method: http.MethodGet, path: "/readyz",
			wantStatus: http.StatusOK, wantBody: map[string]string{"status": "ok", "database": "up"},
		},
		{
			name: "readyz database down", method: http.MethodGet, path: "/readyz", dbErr: errors.New("connection refused"),
			wantStatus: http.StatusServiceUnavailable, wantBody: map[string]string{"status": "unavailable", "database": "down"},
		},
		{
			name: "wrong method", method: http.MethodPost, path: "/healthz",
			wantStatus: http.StatusMethodNotAllowed,
		},
		{
			name: "unknown path", method: http.MethodGet, path: "/nope",
			wantStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewRouter(fakePinger{err: tt.dbErr}, denyAll, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantBody == nil {
				return
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			var got map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("body is not JSON: %v", err)
			}
			for k, v := range tt.wantBody {
				if got[k] != v {
					t.Errorf("body[%q] = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestAccessLogIncludesTenantID(t *testing.T) {
	tid := tenant.MustParse("11111111-1111-1111-1111-111111111111")

	var buf bytes.Buffer
	log := slog.New(tenant.NewLogHandler(slog.NewJSONHandler(&buf, nil)))

	authn := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(tenant.WithID(r.Context(), tid)))
		})
	}

	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", log)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/does-not-exist", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("log line is not valid JSON: %v (raw: %q)", err, buf.String())
	}

	if got, _ := entry["msg"].(string); got != "http request" {
		t.Errorf("msg = %q, want %q", got, "http request")
	}
	if got, _ := entry["tenant_id"].(string); got != tid.String() {
		t.Errorf("tenant_id = %q, want %q", got, tid.String())
	}
	if got, _ := entry["method"].(string); got != http.MethodGet {
		t.Errorf("method = %q, want %q", got, http.MethodGet)
	}
	if got, _ := entry["path"].(string); got != "/api/does-not-exist" {
		t.Errorf("path = %q, want %q", got, "/api/does-not-exist")
	}
	if got, ok := entry["status"].(float64); !ok || int(got) != http.StatusNotFound {
		t.Errorf("status = %v, want %d", entry["status"], http.StatusNotFound)
	}
	if _, ok := entry["duration_ms"].(float64); !ok {
		t.Errorf("duration_ms missing or not numeric: %v", entry["duration_ms"])
	}
}

func TestAccessLogNilLogger(t *testing.T) {
	called := false
	h := accessLog(nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/ping", nil))

	if !called {
		t.Fatal("next handler was not called")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}
