package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/onboarding"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
)

// Onboarding is the store the onboarding and invitation handlers use
// (*onboarding.Store in production, a fake in unit tests).
type Onboarding interface {
	GetStatus(ctx context.Context) (onboarding.Status, error)
	CompleteSetup(ctx context.Context, actor uuid.UUID, in onboarding.SetupInput) (onboarding.SetupResult, error)
	ListInvitations(ctx context.Context) ([]onboarding.Invitation, error)
	InviteUser(ctx context.Context, actor uuid.UUID, in onboarding.InviteInput) (onboarding.Invitation, error)
	RevokeInvitation(ctx context.Context, actor, id uuid.UUID) (onboarding.Invitation, error)
}

type onboardingHandlers struct {
	store Onboarding
	log   *slog.Logger
}

func (h onboardingHandlers) register(rs *routes) {
	settingsAdmin := tenantWide(authz.TenantSettingsManage)
	userAdmin := tenantWide(authz.UserManage)

	rs.handle("GET /api/v1/onboarding/status", settingsAdmin, plain(h.getStatus))
	rs.handle("POST /api/v1/onboarding/setup", settingsAdmin, h.completeSetup)

	rs.handle("GET /api/v1/invitations", userAdmin, plain(h.listInvitations))
	rs.handle("POST /api/v1/invitations", userAdmin, h.inviteUser)
	rs.handle("POST /api/v1/invitations/{id}/revoke", userAdmin, h.revokeInvitation)
}

// ------------------------------------------------------------------ JSON

type onboardingStatusJSON struct {
	TenantID                uuid.UUID  `json:"tenant_id"`
	TenantSlug              string     `json:"tenant_slug"`
	TenantName              string     `json:"tenant_name"`
	CompanyCount            int        `json:"company_count"`
	SiteCount               int        `json:"site_count"`
	DepartmentCount         int        `json:"department_count"`
	UserCount               int        `json:"user_count"`
	InvitationCount         int        `json:"invitation_count"`
	ConditionCount          int        `json:"condition_count"`
	FailureCodeCount        int        `json:"failure_code_count"`
	Completed               bool       `json:"completed"`
	AssetCodeFormat         formatJSON `json:"asset_code_format"`
	KeycloakAdminConfigured bool       `json:"keycloak_admin_configured"`
}

type setupBody struct {
	CompanyCode     *string `json:"company_code"`
	CompanyName     *string `json:"company_name"`
	SiteCode        *string `json:"site_code"`
	SiteName        *string `json:"site_name"`
	DepartmentCode  *string `json:"department_code"`
	DepartmentName  *string `json:"department_name"`
	AssetCodeFormat *struct {
		Format  *string `json:"format"`
		NoWidth *int    `json:"no_width"`
	} `json:"asset_code_format"`
}

type setupResultJSON struct {
	CompanyID       uuid.UUID  `json:"company_id"`
	CompanyCode     string     `json:"company_code"`
	CompanyName     string     `json:"company_name"`
	SiteID          uuid.UUID  `json:"site_id"`
	SiteCode        string     `json:"site_code"`
	SiteName        string     `json:"site_name"`
	DepartmentID    *uuid.UUID `json:"department_id"`
	AssetCodeFormat formatJSON `json:"asset_code_format"`
}

type inviteBody struct {
	Email              *string `json:"email"`
	DisplayName        *string `json:"display_name"`
	RoleID             *string `json:"role_id"`
	ScopeType          *string `json:"scope_type"`
	ScopeID            *string `json:"scope_id"`
	IncludeDescendants *bool   `json:"include_descendants"`
	DepartmentMode     *string `json:"department_mode"`
	DepartmentID       *string `json:"department_id"`
}

type invitationJSON struct {
	ID                 uuid.UUID            `json:"id"`
	Email              string               `json:"email"`
	DisplayName        string               `json:"display_name"`
	RoleID             uuid.UUID            `json:"role_id"`
	RoleName           string               `json:"role_name"`
	RoleBuiltinKey     *string              `json:"role_builtin_key"`
	ScopeType          authz.ScopeType      `json:"scope_type"`
	ScopeID            *uuid.UUID           `json:"scope_id"`
	CompanyID          *uuid.UUID           `json:"company_id"`
	IncludeDescendants bool                 `json:"include_descendants"`
	DepartmentMode     authz.DepartmentMode `json:"department_mode"`
	DepartmentID       *uuid.UUID           `json:"department_id"`
	InvitedUserID      *uuid.UUID           `json:"invited_user_id"`
	Status             string               `json:"status"`
	InvitedBy          uuid.UUID            `json:"invited_by"`
	InvitedByName      string               `json:"invited_by_name"`
	ExpiresAt          time.Time            `json:"expires_at"`
	AcceptedAt         *time.Time           `json:"accepted_at"`
	RevokedAt          *time.Time           `json:"revoked_at"`
	CreatedAt          time.Time            `json:"created_at"`
}

func toInvitationJSON(inv onboarding.Invitation) invitationJSON {
	var builtin *string
	if inv.RoleBuiltinKey != "" {
		builtin = &inv.RoleBuiltinKey
	}
	var scopeID *uuid.UUID
	switch inv.Scope.Type {
	case authz.ScopeCompany:
		scopeID = idOrNil(inv.Scope.CompanyID)
	case authz.ScopeSite:
		scopeID = idOrNil(inv.Scope.SiteID)
	}
	return invitationJSON{
		ID:                 inv.ID,
		Email:              inv.Email,
		DisplayName:        inv.DisplayName,
		RoleID:             inv.RoleID,
		RoleName:           inv.RoleName,
		RoleBuiltinKey:     builtin,
		ScopeType:          inv.Scope.Type,
		ScopeID:            scopeID,
		CompanyID:          idOrNil(inv.Scope.CompanyID),
		IncludeDescendants: inv.Scope.IncludeDescendants,
		DepartmentMode:     inv.Scope.DepartmentMode,
		DepartmentID:       idOrNil(inv.Scope.DepartmentID),
		InvitedUserID:      inv.InvitedUserID,
		Status:             inv.Status,
		InvitedBy:          inv.InvitedBy,
		InvitedByName:      inv.InvitedByName,
		ExpiresAt:          inv.ExpiresAt,
		AcceptedAt:         inv.AcceptedAt,
		RevokedAt:          inv.RevokedAt,
		CreatedAt:          inv.CreatedAt,
	}
}

// ---------------------------------------------------------------- handlers

func (h onboardingHandlers) getStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.store.GetStatus(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, onboardingStatusJSON{
		TenantID:                st.TenantID,
		TenantSlug:              st.TenantSlug,
		TenantName:              st.TenantName,
		CompanyCount:            st.CompanyCount,
		SiteCount:               st.SiteCount,
		DepartmentCount:         st.DepartmentCount,
		UserCount:               st.UserCount,
		InvitationCount:         st.InvitationCount,
		ConditionCount:          st.ConditionCount,
		FailureCodeCount:        st.FailureCodeCount,
		Completed:               st.Completed,
		AssetCodeFormat:         formatView(st.AssetCodeFormat),
		KeycloakAdminConfigured: st.KeycloakAdminConfigured,
	})
}

func (h onboardingHandlers) completeSetup(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body setupBody
	if !decodeBody(w, r, &body) {
		return
	}
	in := onboarding.SetupInput{
		CompanyCode:    deref(body.CompanyCode),
		CompanyName:    deref(body.CompanyName),
		SiteCode:       deref(body.SiteCode),
		SiteName:       deref(body.SiteName),
		DepartmentCode: deref(body.DepartmentCode),
		DepartmentName: deref(body.DepartmentName),
	}
	if body.AssetCodeFormat != nil {
		noWidth := tenantconfig.DefaultWidth
		if body.AssetCodeFormat.NoWidth != nil {
			noWidth = *body.AssetCodeFormat.NoWidth
		}
		in.AssetFormat = &tenantconfig.Format{
			Pattern: deref(body.AssetCodeFormat.Format),
			NoWidth: noWidth,
		}
	}
	if !validOrReport(w, organization.FieldErrors(in.Validate())) {
		return
	}
	res, err := h.store.CompleteSetup(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, setupResultJSON{
		CompanyID:       res.CompanyID,
		CompanyCode:     res.CompanyCode,
		CompanyName:     res.CompanyName,
		SiteID:          res.SiteID,
		SiteCode:        res.SiteCode,
		SiteName:        res.SiteName,
		DepartmentID:    res.DepartmentID,
		AssetCodeFormat: formatView(res.AssetFormat),
	})
}

func (h onboardingHandlers) listInvitations(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.ListInvitations(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]invitationJSON, 0, len(list))
	for _, inv := range list {
		items = append(items, toInvitationJSON(inv))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h onboardingHandlers) inviteUser(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body inviteBody
	if !decodeBody(w, r, &body) {
		return
	}
	in, errs := parseInviteBody(body)
	if !validOrReport(w, errs) {
		return
	}
	inv, err := h.store.InviteUser(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toInvitationJSON(inv))
}

func (h onboardingHandlers) revokeInvitation(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || id == uuid.Nil {
		writeErr(w, http.StatusBadRequest, "invalid_id")
		return
	}
	inv, err := h.store.RevokeInvitation(r.Context(), actor, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toInvitationJSON(inv))
}

func parseInviteBody(b inviteBody) (onboarding.InviteInput, organization.FieldErrors) {
	errs := organization.FieldErrors{}
	var roleID uuid.UUID
	if b.RoleID == nil || *b.RoleID == "" {
		errs["role_id"] = "required"
	} else if parsed, err := uuid.Parse(*b.RoleID); err != nil || parsed == uuid.Nil {
		errs["role_id"] = "invalid_id"
	} else {
		roleID = parsed
	}

	sc := authz.Scope{
		Type:               authz.ScopeType(deref(b.ScopeType)),
		DepartmentMode:     authz.DepartmentMode(deref(b.DepartmentMode)),
		IncludeDescendants: b.IncludeDescendants != nil && *b.IncludeDescendants,
	}
	if sc.DepartmentMode == "" {
		if sc.Type == authz.ScopeTenant {
			sc.DepartmentMode = authz.DeptAll
		} else {
			sc.DepartmentMode = authz.DeptFollowEmployee
		}
	}
	if b.ScopeID != nil && *b.ScopeID != "" {
		sid, err := uuid.Parse(*b.ScopeID)
		if err != nil || sid == uuid.Nil {
			errs["scope_id"] = "invalid_id"
		} else {
			switch sc.Type {
			case authz.ScopeCompany:
				sc.CompanyID = sid
			case authz.ScopeSite:
				sc.SiteID = sid
			default:
				sc.CompanyID = sid
			}
		}
	}
	if b.DepartmentID != nil && *b.DepartmentID != "" {
		did, err := uuid.Parse(*b.DepartmentID)
		if err != nil || did == uuid.Nil {
			errs["department_id"] = "invalid_id"
		} else {
			sc.DepartmentID = did
		}
	}

	in := onboarding.InviteInput{
		Email:       deref(b.Email),
		DisplayName: deref(b.DisplayName),
		RoleID:      roleID,
		Scope:       sc,
	}
	for k, v := range in.Validate() {
		if _, exists := errs[k]; !exists {
			errs[k] = v
		}
	}
	return in, errs
}

func (h onboardingHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *onboarding.ValidationError
	var accValErr *access.ValidationError
	var escErr *access.EscalationError
	switch {
	case errors.As(err, &valErr):
		validOrReport(w, organization.FieldErrors(valErr.Fields))
	case errors.As(err, &accValErr):
		validOrReport(w, organization.FieldErrors(accValErr.Fields))
	case errors.As(err, &escErr):
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "escalation", "permissions": escErr.Permissions})
	case errors.Is(err, onboarding.ErrForbidden), errors.Is(err, access.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, access.ErrSensitiveScope):
		writeErr(w, http.StatusUnprocessableEntity, "sensitive_scope")
	case errors.Is(err, onboarding.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, onboarding.ErrCodeTaken):
		writeErr(w, http.StatusConflict, "code_taken")
	case errors.Is(err, onboarding.ErrAlreadyOnboarded):
		writeErr(w, http.StatusConflict, "already_onboarded")
	case errors.Is(err, onboarding.ErrAlreadyInvited):
		writeErr(w, http.StatusConflict, "already_invited")
	case errors.Is(err, onboarding.ErrEmailTaken):
		writeErr(w, http.StatusConflict, "email_taken")
	case errors.Is(err, onboarding.ErrNotPending):
		writeErr(w, http.StatusConflict, "not_pending")
	case errors.Is(err, access.ErrLastAdmin):
		writeErr(w, http.StatusConflict, "last_admin")
	case errors.Is(err, access.ErrDuplicate):
		writeErr(w, http.StatusConflict, "duplicate")
	case errors.Is(err, onboarding.ErrIdentityNotConfigured):
		writeErr(w, http.StatusServiceUnavailable, "identity_admin_unconfigured")
	case errors.Is(err, onboarding.ErrIdentityUnavailable):
		h.log.ErrorContext(r.Context(), "identity provider unavailable",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusBadGateway, "identity_unavailable")
	case errors.Is(err, onboarding.ErrBusy), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	default:
		h.log.ErrorContext(r.Context(), "onboarding handler failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
