package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
)

// apiRoutes holds the /api routes. They run behind the auth middleware, so
// every handler can rely on auth.PrincipalFrom and tenant.FromContext.
func apiRoutes(org Organization, acc Access, emp Employees, cat Categories, loc Locations, ven Vendors, cfg TenantConfig, ast Assets, att Attachments, met Meters, imp Imports, ob Onboarding, app Approvals, wr WorkRequests, wo WorkOrders, jt JobTemplates, sched MaintenanceSchedules, tr Transfers, disp Disposals, st Stocktakes, stk Stock, files storage.FileStorage, webBase string, log *slog.Logger) *routes {
	mux := http.NewServeMux()
	rs := &routes{mux: mux, access: acc, log: log}
	rs.handle("GET /api/v1/me", self(), plain(me))
	orgHandlers{store: org, access: acc, log: log}.register(rs)
	accessHandlers{svc: acc, log: log}.register(rs)
	employeeHandlers{store: emp, access: acc, log: log}.register(rs)
	categoryHandlers{store: cat, log: log}.register(rs)
	locationHandlers{store: loc, log: log}.register(rs)
	vendorHandlers{store: ven, log: log}.register(rs)
	tenantConfigHandlers{store: cfg, log: log}.register(rs)
	assetHandlers{store: ast, log: log}.register(rs)
	attachmentHandlers{store: att, assets: ast, files: files, webBase: webBase, log: log}.register(rs)
	meterHandlers{store: met, log: log}.register(rs)
	importHandlers{svc: imp, log: log}.register(rs)
	onboardingHandlers{store: ob, log: log}.register(rs)
	approvalHandlers{store: app, access: acc, log: log}.register(rs)
	workRequestHandlers{store: wr, files: files, log: log}.register(rs)
	workOrderHandlers{store: wo, files: files, log: log}.register(rs)
	jobTemplateHandlers{store: jt, log: log}.register(rs)
	pmHandlers{store: sched, log: log}.register(rs)
	transferHandlers{store: tr, log: log}.register(rs)
	disposalHandlers{store: disp, log: log}.register(rs)
	stocktakeHandlers{store: st, log: log}.register(rs)
	stockHandlers{store: stk, log: log}.register(rs)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	})
	return rs
}

type meResponse struct {
	ID          uuid.UUID  `json:"id"`
	TenantID    string     `json:"tenant_id"`
	Email       string     `json:"email,omitempty"`
	DisplayName string     `json:"display_name,omitempty"`
	EmployeeID  *uuid.UUID `json:"employee_id"`
}

// me returns the signed-in user. The web app calls it right after login,
// which is also what creates the account on first login.
func me(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		// Only reachable if the route was mounted without the middleware.
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, meResponse{
		ID:          p.User.ID,
		TenantID:    p.Identity.Tenant.String(),
		Email:       p.User.Email,
		DisplayName: p.User.DisplayName,
		EmployeeID:  p.User.EmployeeID,
	})
}
