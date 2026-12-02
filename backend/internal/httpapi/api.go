package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
)

// apiRoutes holds the /api routes. They run behind the auth middleware, so
// every handler can rely on auth.PrincipalFrom and tenant.FromContext.
func apiRoutes(org Organization, acc Access, emp Employees, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/me", me)
	orgHandlers{store: org, log: log}.register(mux)
	accessHandlers{svc: acc, log: log}.register(mux)
	employeeHandlers{store: emp, grants: acc, log: log}.register(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	})
	return mux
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
