// Package httpapi wires the HTTP routes of the backend.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
)

// Pinger reports whether a dependency (the database) is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// NewRouter returns the HTTP handler with every route registered.
//
//   - GET /healthz: liveness. The process is up; no dependency is checked,
//     so a database outage does not make the orchestrator restart the app.
//   - GET /readyz: readiness. The database answers a ping within 2 seconds.
//   - /api/...: the application API. Every path under /api/, including ones
//     that do not exist, goes through authn first, so a route added later is
//     closed by default (401 without a valid token). Organization master
//     data (companies, sites, departments) is served from org, employees from emp,
//     asset categories from cat, locations from loc, assets from ast.
func NewRouter(db Pinger, authn func(http.Handler) http.Handler, org Organization, acc Access, emp Employees, cat Categories, loc Locations, ven Vendors, cfg TenantConfig, ast Assets, att Attachments, met Meters, imp Imports, ob Onboarding, app Approvals, wr WorkRequests, wo WorkOrders, jt JobTemplates, sched MaintenanceSchedules, tr Transfers, disp Disposals, st Stocktakes, stk Stock, files storage.FileStorage, webBase string, log *slog.Logger) http.Handler {
	if authn == nil {
		panic("httpapi: NewRouter needs the auth middleware")
	}
	if acc == nil {
		panic("httpapi: NewRouter needs the access service")
	}
	if org == nil {
		panic("httpapi: NewRouter needs the organization store")
	}
	if emp == nil {
		panic("httpapi: NewRouter needs the employee store")
	}
	if cat == nil {
		panic("httpapi: NewRouter needs the category store")
	}
	if loc == nil {
		panic("httpapi: NewRouter needs the location store")
	}
	if ven == nil {
		panic("httpapi: NewRouter needs the vendor store")
	}
	if cfg == nil {
		panic("httpapi: NewRouter needs the tenant configuration store")
	}
	if att == nil {
		panic("httpapi: NewRouter needs the attachment store")
	}
	if met == nil {
		panic("httpapi: NewRouter needs the meter store")
	}
	if imp == nil {
		panic("httpapi: NewRouter needs the import service")
	}
	if ob == nil {
		panic("httpapi: NewRouter needs the onboarding store")
	}
	if app == nil {
		panic("httpapi: NewRouter needs the approval store")
	}
	if wr == nil {
		panic("httpapi: NewRouter needs the work request store")
	}
	if wo == nil {
		panic("httpapi: NewRouter needs the work order store")
	}
	if jt == nil {
		panic("httpapi: NewRouter needs the job template store")
	}
	if sched == nil {
		panic("httpapi: NewRouter needs the maintenance schedule store")
	}
	if tr == nil {
		panic("httpapi: NewRouter needs the transfer store")
	}
	if disp == nil {
		panic("httpapi: NewRouter needs the disposal store")
	}
	if st == nil {
		panic("httpapi: NewRouter needs the stocktake store")
	}
	if stk == nil {
		panic("httpapi: NewRouter needs the stock store")
	}
	if files == nil {
		panic("httpapi: NewRouter needs the file storage")
	}
	if ast == nil {
		panic("httpapi: NewRouter needs the asset store")
	}
	mux := http.NewServeMux()

	mux.Handle("/api/", authn(apiRoutes(org, acc, emp, cat, loc, ven, cfg, ast, att, met, imp, ob, app, wr, wo, jt, sched, tr, disp, st, stk, files, webBase, log).mux))

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := db.Ping(ctx); err != nil {
			log.WarnContext(ctx, "readiness check failed", slog.String("check", "database"), slog.Any("error", err))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "database": "down"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "database": "up"})
	})

	return mux
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body) // the client is gone if this fails; nothing left to do
}
