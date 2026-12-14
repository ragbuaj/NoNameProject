package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/onboarding"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeOnboarding struct {
	status      onboarding.Status
	setupRes    onboarding.SetupResult
	invitations []onboarding.Invitation
	createdInv  onboarding.Invitation
	revokedInv  onboarding.Invitation
	err         error
	calls       int
	lastSetup   onboarding.SetupInput
	lastInvite  onboarding.InviteInput
}

func (f *fakeOnboarding) GetStatus(context.Context) (onboarding.Status, error) {
	f.calls++
	return f.status, f.err
}

func (f *fakeOnboarding) CompleteSetup(_ context.Context, _ uuid.UUID, in onboarding.SetupInput) (onboarding.SetupResult, error) {
	f.calls++
	f.lastSetup = in
	return f.setupRes, f.err
}

func (f *fakeOnboarding) ListInvitations(context.Context) ([]onboarding.Invitation, error) {
	f.calls++
	return f.invitations, f.err
}

func (f *fakeOnboarding) InviteUser(_ context.Context, _ uuid.UUID, in onboarding.InviteInput) (onboarding.Invitation, error) {
	f.calls++
	f.lastInvite = in
	return f.createdInv, f.err
}

func (f *fakeOnboarding) RevokeInvitation(_ context.Context, _, _ uuid.UUID) (onboarding.Invitation, error) {
	f.calls++
	return f.revokedInv, f.err
}

func onboardingRouter(g authz.Grants, ob Onboarding) http.Handler {
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "admin-sub", Tenant: tenant.MustParse("0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01")}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	return NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{}, &fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, ob, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
}

func TestOnboardingStatusAndSetup(t *testing.T) {
	tid := uuid.New()
	cid := uuid.New()
	sid := uuid.New()
	ob := &fakeOnboarding{
		status: onboarding.Status{
			TenantID:                tid,
			TenantSlug:              "demo-a",
			TenantName:              "Demo A",
			ConditionCount:          3,
			AssetCodeFormat:         tenantconfig.FormatConfig{Format: tenantconfig.DefaultAssetFormat()},
			KeycloakAdminConfigured: true,
		},
		setupRes: onboarding.SetupResult{
			CompanyID:   cid,
			CompanyCode: "PTMJ",
			CompanyName: "PT Maju Jaya",
			SiteID:      sid,
			SiteCode:    "HQ",
			SiteName:    "Kantor Pusat",
			AssetFormat: tenantconfig.FormatConfig{Format: tenantconfig.DefaultAssetFormat(), Version: 1, Configured: true},
		},
	}
	h := onboardingRouter(tenantGrants(authz.TenantSettingsManage, authz.OrgManage, authz.UserManage), ob)

	// GET /api/v1/onboarding/status
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/onboarding/status", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", rec.Code, rec.Body.String())
	}
	var st onboardingStatusJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.TenantSlug != "demo-a" || !st.KeycloakAdminConfigured || st.Completed {
		t.Errorf("unexpected status = %+v", st)
	}

	// POST /api/v1/onboarding/setup validation failure
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/onboarding/setup", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty setup = %d, want 422", rec.Code)
	}

	// POST /api/v1/onboarding/setup success
	body := `{"company_code":"PTMJ","company_name":"PT Maju Jaya","site_code":"HQ","site_name":"Kantor Pusat","asset_code_format":{"format":"{SITE}-{KATEGORI}-{NO}","no_width":4}}`
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/onboarding/setup", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid setup = %d: %s", rec.Code, rec.Body.String())
	}
	if ob.lastSetup.CompanyCode != "PTMJ" || ob.lastSetup.SiteCode != "HQ" {
		t.Errorf("lastSetup = %+v", ob.lastSetup)
	}
}

func TestOnboardingInvitations(t *testing.T) {
	roleID := uuid.New()
	invID := uuid.New()
	now := time.Now().UTC()
	inv := onboarding.Invitation{
		ID:            invID,
		Email:         "budi@example.test",
		DisplayName:   "Budi",
		RoleID:        roleID,
		RoleName:      "Supervisor",
		Scope:         authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
		Status:        "pending",
		InvitedBy:     actorID,
		InvitedByName: "Alice",
		ExpiresAt:     now.Add(7 * 24 * time.Hour),
		CreatedAt:     now,
	}
	ob := &fakeOnboarding{
		invitations: []onboarding.Invitation{inv},
		createdInv:  inv,
		revokedInv:  onboarding.Invitation{ID: invID, Email: inv.Email, RoleID: roleID, RoleName: "Supervisor", Scope: inv.Scope, Status: "revoked", InvitedBy: actorID},
	}
	h := onboardingRouter(tenantGrants(authz.UserManage, authz.RoleManage), ob)

	// POST /api/v1/invitations
	body := `{"email":"budi@example.test","display_name":"Budi","role_id":"` + roleID.String() + `","scope_type":"TENANT","department_mode":"ALL"}`
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/invitations", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("invite = %d: %s", rec.Code, rec.Body.String())
	}

	// Escalation error returns 403 with permissions list
	ob.err = &access.EscalationError{Permissions: []authz.Permission{authz.RoleManage}}
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/invitations", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"escalation"`) {
		t.Fatalf("escalation = %d: %s", rec.Code, rec.Body.String())
	}

	// Unconfigured Keycloak returns 503 identity_admin_unconfigured
	ob.err = onboarding.ErrIdentityNotConfigured
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/invitations", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"identity_admin_unconfigured"`) {
		t.Fatalf("unconfigured = %d: %s", rec.Code, rec.Body.String())
	}

	// POST /api/v1/invitations/{id}/revoke
	ob.err = nil
	req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/invitations/"+invID.String()+"/revoke", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"revoked"`) {
		t.Fatalf("revoke = %d: %s", rec.Code, rec.Body.String())
	}

	// Error mappings: already_onboarded, last_admin, identity_unavailable, busy with Retry-After
	errCases := []struct {
		name       string
		method     string
		path       string
		body       string
		err        error
		wantStatus int
		wantCode   string
		wantRetry  string
	}{
		{
			name:       "already_onboarded",
			method:     http.MethodPost,
			path:       "/api/v1/onboarding/setup",
			body:       `{"company_code":"PTMJ","company_name":"PT Maju Jaya","site_code":"HQ","site_name":"Kantor Pusat"}`,
			err:        onboarding.ErrAlreadyOnboarded,
			wantStatus: http.StatusConflict,
			wantCode:   "already_onboarded",
		},
		{
			name:       "last_admin",
			method:     http.MethodPost,
			path:       "/api/v1/invitations/" + invID.String() + "/revoke",
			err:        access.ErrLastAdmin,
			wantStatus: http.StatusConflict,
			wantCode:   "last_admin",
		},
		{
			name:       "identity_unavailable",
			method:     http.MethodPost,
			path:       "/api/v1/invitations",
			body:       body,
			err:        onboarding.ErrIdentityUnavailable,
			wantStatus: http.StatusBadGateway,
			wantCode:   "identity_unavailable",
		},
		{
			name:       "busy",
			method:     http.MethodPost,
			path:       "/api/v1/invitations",
			body:       body,
			err:        onboarding.ErrBusy,
			wantStatus: http.StatusServiceUnavailable,
			wantCode:   "busy",
			wantRetry:  "1",
		},
	}
	hAll := onboardingRouter(tenantGrants(authz.TenantSettingsManage, authz.OrgManage, authz.UserManage, authz.RoleManage), ob)
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			ob.err = tc.err
			var r *http.Request
			if tc.body != "" {
				r = httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, strings.NewReader(tc.body))
			} else {
				r = httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil)
			}
			r.Header.Set("Authorization", "Bearer tok")
			w := httptest.NewRecorder()
			hAll.ServeHTTP(w, r)
			if w.Code != tc.wantStatus || !strings.Contains(w.Body.String(), `"`+tc.wantCode+`"`) {
				t.Fatalf("got %d %s, want %d %q", w.Code, w.Body.String(), tc.wantStatus, tc.wantCode)
			}
			if tc.wantRetry != "" && w.Header().Get("Retry-After") != tc.wantRetry {
				t.Errorf("Retry-After = %q, want %q", w.Header().Get("Retry-After"), tc.wantRetry)
			}
		})
	}
}
