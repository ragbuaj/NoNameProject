package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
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
