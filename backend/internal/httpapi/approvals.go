package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// Approvals is the store the approval HTTP handlers use
// (*approvals.Store in production, a fake in unit tests).
type Approvals interface {
	ListRules(ctx context.Context, filter approvals.RuleFilter) ([]approvals.Rule, error)
	GetRule(ctx context.Context, id uuid.UUID) (approvals.Rule, error)
	CreateRule(ctx context.Context, actor uuid.UUID, in approvals.RuleInput) (approvals.Rule, error)
	UpdateRule(ctx context.Context, actor, id uuid.UUID, version int32, in approvals.RuleInput) (approvals.Rule, error)
	DeleteRule(ctx context.Context, actor, id uuid.UUID) error

	ListDelegations(ctx context.Context, actor uuid.UUID, allTenant bool) ([]approvals.Delegation, error)
	CreateDelegation(ctx context.Context, actor uuid.UUID, in approvals.DelegationInput) (approvals.Delegation, error)
	RevokeDelegation(ctx context.Context, actor, id uuid.UUID, isAdmin bool) (approvals.Delegation, error)

	ListInbox(ctx context.Context, actor uuid.UUID) ([]approvals.InboxItem, error)
	ListRequests(ctx context.Context, actor uuid.UUID, filter approvals.RequestFilter, isAdmin bool) ([]approvals.Request, error)
	GetRequest(ctx context.Context, actor, id uuid.UUID, isAdmin bool) (approvals.Request, error)
	Approve(ctx context.Context, actor, requestID uuid.UUID, version int32, note string) (approvals.Request, error)
	Reject(ctx context.Context, actor, requestID uuid.UUID, version int32, note string) (approvals.Request, error)
}

var _ Approvals = (*approvals.Store)(nil)

// maxApprovalRuleBodyBytes allows rules with up to 20 detailed steps.
const maxApprovalRuleBodyBytes = 64 << 10

type approvalHandlers struct {
	store  Approvals
	access Access
	log    *slog.Logger
}

func (h approvalHandlers) register(rs *routes) {
	ruleAdmin := tenantWide(authz.ApprovalRuleManage)

	rs.handle("GET /api/v1/approval-rules", ruleAdmin, plain(h.listRules))
	rs.handle("POST /api/v1/approval-rules", ruleAdmin, h.createRule)
	rs.handle("GET /api/v1/approval-rules/{id}", ruleAdmin, plain(h.getRule))
	rs.handle("PATCH /api/v1/approval-rules/{id}", ruleAdmin, h.updateRule)
	rs.handle("DELETE /api/v1/approval-rules/{id}", ruleAdmin, h.deleteRule)

	rs.handle("GET /api/v1/approval-delegations", self(), h.listDelegations)
	rs.handle("POST /api/v1/approval-delegations", self(), h.createDelegation)
	rs.handle("POST /api/v1/approval-delegations/{id}/revoke", self(), h.revokeDelegation)

	rs.handle("GET /api/v1/approvals/inbox", self(), h.listInbox)
	rs.handle("GET /api/v1/approvals/requests", self(), h.listRequests)
	rs.handle("GET /api/v1/approvals/requests/{id}", self(), h.getRequest)
	rs.handle("POST /api/v1/approvals/requests/{id}/approve", self(), h.approve)
	rs.handle("POST /api/v1/approvals/requests/{id}/reject", self(), h.reject)
}

func (h approvalHandlers) isApprovalAdmin(ctx context.Context, actor uuid.UUID) (bool, error) {
	g, err := h.access.Grants(ctx, actor)
	if err != nil {
		return false, err
	}
	return g.HasTenantWide(authz.ApprovalRuleManage, authz.DataScopeAll), nil
}

// ------------------------------------------------------------------ JSON

type approvalRuleStepJSON struct {
	ID               uuid.UUID                `json:"id"`
	StepNo           int32                    `json:"step_no"`
	ApproverType     approvals.ApproverType   `json:"approver_type"`
	RoleID           *uuid.UUID               `json:"role_id"`
	SiteMode         *approvals.SiteMode      `json:"site_mode"`
	ParentLevels     *int32                   `json:"parent_levels"`
	SpecificSiteID   *uuid.UUID               `json:"specific_site_id"`
	UserID           *uuid.UUID               `json:"user_id"`
	ReminderHours    *int32                   `json:"reminder_hours"`
	TimeoutHours     *int32                   `json:"timeout_hours"`
	EscalationType   approvals.EscalationType `json:"escalation_type"`
	EscalationRoleID *uuid.UUID               `json:"escalation_role_id"`
	EscalationUserID *uuid.UUID               `json:"escalation_user_id"`
}

type approvalRuleJSON struct {
	ID            uuid.UUID              `json:"id"`
	Name          string                 `json:"name"`
	DocumentType  approvals.DocumentType `json:"document_type"`
	MinCost       *string                `json:"min_cost"`
	MaxCost       *string                `json:"max_cost"`
	SiteID        *uuid.UUID             `json:"site_id"`
	CategoryID    *uuid.UUID             `json:"category_id"`
	Priority      *approvals.Priority    `json:"priority"`
	PriorityOrder int32                  `json:"priority_order"`
	IsActive      bool                   `json:"is_active"`
	Version       int32                  `json:"version"`
	CreatedBy     uuid.UUID              `json:"created_by"`
	CreatedAt     time.Time              `json:"created_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
	Steps         []approvalRuleStepJSON `json:"steps"`
}

func toApprovalRuleJSON(r approvals.Rule) approvalRuleJSON {
	steps := make([]approvalRuleStepJSON, 0, len(r.Steps))
	for _, st := range r.Steps {
		steps = append(steps, approvalRuleStepJSON{
			ID:               st.ID,
			StepNo:           st.StepNo,
			ApproverType:     st.ApproverType,
			RoleID:           st.RoleID,
			SiteMode:         st.SiteMode,
			ParentLevels:     st.ParentLevels,
			SpecificSiteID:   st.SpecificSiteID,
			UserID:           st.UserID,
			ReminderHours:    st.ReminderHours,
			TimeoutHours:     st.TimeoutHours,
			EscalationType:   st.EscalationType,
			EscalationRoleID: st.EscalationRoleID,
			EscalationUserID: st.EscalationUserID,
		})
	}
	return approvalRuleJSON{
		ID:            r.ID,
		Name:          r.Name,
		DocumentType:  r.DocumentType,
		MinCost:       r.MinCost,
		MaxCost:       r.MaxCost,
		SiteID:        r.SiteID,
		CategoryID:    r.CategoryID,
		Priority:      r.Priority,
		PriorityOrder: r.PriorityOrder,
		IsActive:      r.IsActive,
		Version:       r.Version,
		CreatedBy:     r.CreatedBy,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
		Steps:         steps,
	}
}

type approvalRuleStepBody struct {
	StepNo           *int32  `json:"step_no"`
	ApproverType     *string `json:"approver_type"`
	RoleID           *string `json:"role_id"`
	SiteMode         *string `json:"site_mode"`
	ParentLevels     *int32  `json:"parent_levels"`
	SpecificSiteID   *string `json:"specific_site_id"`
	UserID           *string `json:"user_id"`
	ReminderHours    *int32  `json:"reminder_hours"`
	TimeoutHours     *int32  `json:"timeout_hours"`
	EscalationType   *string `json:"escalation_type"`
	EscalationRoleID *string `json:"escalation_role_id"`
	EscalationUserID *string `json:"escalation_user_id"`
}

type approvalRuleBody struct {
	Name          *string                 `json:"name"`
	DocumentType  *string                 `json:"document_type"`
	MinCost       *string                 `json:"min_cost"`
	MaxCost       *string                 `json:"max_cost"`
	SiteID        *string                 `json:"site_id"`
	CategoryID    *string                 `json:"category_id"`
	Priority      *string                 `json:"priority"`
	PriorityOrder *int32                  `json:"priority_order"`
	IsActive      *bool                   `json:"is_active"`
	Version       *int32                  `json:"version"`
	Steps         *[]approvalRuleStepBody `json:"steps"`
}

type delegationJSON struct {
	ID              uuid.UUID                  `json:"id"`
	DelegatorUserID uuid.UUID                  `json:"delegator_user_id"`
	DelegateUserID  uuid.UUID                  `json:"delegate_user_id"`
	DocumentType    *approvals.DocumentType    `json:"document_type"`
	StartsAt        time.Time                  `json:"starts_at"`
	EndsAt          time.Time                  `json:"ends_at"`
	Reason          string                     `json:"reason"`
	Status          approvals.DelegationStatus `json:"status"`
	RevokedAt       *time.Time                 `json:"revoked_at"`
	RevokedBy       *uuid.UUID                 `json:"revoked_by"`
	CreatedAt       time.Time                  `json:"created_at"`
}

func toDelegationJSON(d approvals.Delegation) delegationJSON {
	return delegationJSON{
		ID:              d.ID,
		DelegatorUserID: d.DelegatorUserID,
		DelegateUserID:  d.DelegateUserID,
		DocumentType:    d.DocumentType,
		StartsAt:        d.StartsAt,
		EndsAt:          d.EndsAt,
		Reason:          d.Reason,
		Status:          d.Status,
		RevokedAt:       d.RevokedAt,
		RevokedBy:       d.RevokedBy,
		CreatedAt:       d.CreatedAt,
	}
}

type delegationBody struct {
	DelegateUserID *string `json:"delegate_user_id"`
	DocumentType   *string `json:"document_type"`
	StartsAt       *string `json:"starts_at"`
	EndsAt         *string `json:"ends_at"`
	Reason         *string `json:"reason"`
}

type approvalRequestStepJSON struct {
	ID               uuid.UUID                `json:"id"`
	StepNo           int32                    `json:"step_no"`
	ApproverType     approvals.ApproverType   `json:"approver_type"`
	RoleID           *uuid.UUID               `json:"role_id"`
	SiteMode         *approvals.SiteMode      `json:"site_mode"`
	ParentLevels     *int32                   `json:"parent_levels"`
	SpecificSiteID   *uuid.UUID               `json:"specific_site_id"`
	UserID           *uuid.UUID               `json:"user_id"`
	ReminderHours    *int32                   `json:"reminder_hours"`
	TimeoutHours     *int32                   `json:"timeout_hours"`
	EscalationType   approvals.EscalationType `json:"escalation_type"`
	EscalationRoleID *uuid.UUID               `json:"escalation_role_id"`
	EscalationUserID *uuid.UUID               `json:"escalation_user_id"`
	ResolvedSiteID   *uuid.UUID               `json:"resolved_site_id"`
	Status           approvals.StepStatus     `json:"status"`
	ActivatedAt      *time.Time               `json:"activated_at"`
	RemindedAt       *time.Time               `json:"reminded_at"`
	DueAt            *time.Time               `json:"due_at"`
	DecidedAt        *time.Time               `json:"decided_at"`
}

type approvalActionJSON struct {
	ID               uuid.UUID            `json:"id"`
	StepNo           int32                `json:"step_no"`
	Action           approvals.ActionType `json:"action"`
	ActorUserID      *uuid.UUID           `json:"actor_user_id"`
	OnBehalfOfUserID *uuid.UUID           `json:"on_behalf_of_user_id"`
	Note             string               `json:"note"`
	CreatedAt        time.Time            `json:"created_at"`
}

type approvalRequestJSON struct {
	ID                uuid.UUID                 `json:"id"`
	DocumentType      approvals.DocumentType    `json:"document_type"`
	DocumentID        uuid.UUID                 `json:"document_id"`
	DocumentRef       string                    `json:"document_ref"`
	Round             int32                     `json:"round"`
	RuleID            *uuid.UUID                `json:"rule_id"`
	RuleName          string                    `json:"rule_name"`
	CompanyID         uuid.UUID                 `json:"company_id"`
	SiteID            uuid.UUID                 `json:"site_id"`
	DestinationSiteID *uuid.UUID                `json:"destination_site_id"`
	DepartmentID      *uuid.UUID                `json:"department_id"`
	CategoryID        *uuid.UUID                `json:"category_id"`
	Cost              *string                   `json:"cost"`
	Priority          *approvals.Priority       `json:"priority"`
	RequesterUserID   uuid.UUID                 `json:"requester_user_id"`
	Status            approvals.RequestStatus   `json:"status"`
	CurrentStepNo     int32                     `json:"current_step_no"`
	TotalSteps        int32                     `json:"total_steps"`
	Version           int32                     `json:"version"`
	SubmittedAt       time.Time                 `json:"submitted_at"`
	DecidedAt         *time.Time                `json:"decided_at"`
	Steps             []approvalRequestStepJSON `json:"steps"`
	Actions           []approvalActionJSON      `json:"actions"`
}

func toApprovalRequestJSON(req approvals.Request) approvalRequestJSON {
	steps := make([]approvalRequestStepJSON, 0, len(req.Steps))
	for _, st := range req.Steps {
		steps = append(steps, approvalRequestStepJSON{
			ID:               st.ID,
			StepNo:           st.StepNo,
			ApproverType:     st.ApproverType,
			RoleID:           st.RoleID,
			SiteMode:         st.SiteMode,
			ParentLevels:     st.ParentLevels,
			SpecificSiteID:   st.SpecificSiteID,
			UserID:           st.UserID,
			ReminderHours:    st.ReminderHours,
			TimeoutHours:     st.TimeoutHours,
			EscalationType:   st.EscalationType,
			EscalationRoleID: st.EscalationRoleID,
			EscalationUserID: st.EscalationUserID,
			ResolvedSiteID:   st.ResolvedSiteID,
			Status:           st.Status,
			ActivatedAt:      st.ActivatedAt,
			RemindedAt:       st.RemindedAt,
			DueAt:            st.DueAt,
			DecidedAt:        st.DecidedAt,
		})
	}
	actions := make([]approvalActionJSON, 0, len(req.Actions))
	for _, a := range req.Actions {
		actions = append(actions, approvalActionJSON{
			ID:               a.ID,
			StepNo:           a.StepNo,
			Action:           a.Action,
			ActorUserID:      a.ActorUserID,
			OnBehalfOfUserID: a.OnBehalfOfUserID,
			Note:             a.Note,
			CreatedAt:        a.CreatedAt,
		})
	}
	return approvalRequestJSON{
		ID:                req.ID,
		DocumentType:      req.DocumentType,
		DocumentID:        req.DocumentID,
		DocumentRef:       req.DocumentRef,
		Round:             req.Round,
		RuleID:            req.RuleID,
		RuleName:          req.RuleName,
		CompanyID:         req.CompanyID,
		SiteID:            req.SiteID,
		DestinationSiteID: req.DestinationSiteID,
		DepartmentID:      req.DepartmentID,
		CategoryID:        req.CategoryID,
		Cost:              req.Cost,
		Priority:          req.Priority,
		RequesterUserID:   req.RequesterUserID,
		Status:            req.Status,
		CurrentStepNo:     req.CurrentStepNo,
		TotalSteps:        req.TotalSteps,
		Version:           req.Version,
		SubmittedAt:       req.SubmittedAt,
		DecidedAt:         req.DecidedAt,
		Steps:             steps,
		Actions:           actions,
	}
}

type inboxItemJSON struct {
	Request          approvalRequestJSON `json:"request"`
	OnBehalfOfUserID *uuid.UUID          `json:"on_behalf_of_user_id"`
}

type decisionBody struct {
	Version *int32  `json:"version"`
	Note    *string `json:"note"`
}

// ---------------------------------------------------------------- handlers

func (h approvalHandlers) listRules(w http.ResponseWriter, r *http.Request) {
	errs := organization.FieldErrors{}
	var filter approvals.RuleFilter
	if raw := r.URL.Query().Get("document_type"); raw != "" {
		dt := approvals.DocumentType(raw)
		if !dt.Valid() {
			errs["document_type"] = "invalid"
		} else {
			filter.DocumentType = &dt
		}
	}
	switch raw := r.URL.Query().Get("is_active"); raw {
	case "":
	case "true", "false":
		v := raw == "true"
		filter.IsActive = &v
	default:
		errs["is_active"] = "invalid"
	}
	if !validOrReport400(w, errs) {
		return
	}

	list, err := h.store.ListRules(r.Context(), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]approvalRuleJSON, 0, len(list))
	for _, rule := range list {
		items = append(items, toApprovalRuleJSON(rule))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h approvalHandlers) getRule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rule, err := h.store.GetRule(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toApprovalRuleJSON(rule))
}

func (h approvalHandlers) createRule(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body approvalRuleBody
	if !decodeBodyUpTo(w, r, &body, maxApprovalRuleBodyBytes) {
		return
	}
	in, errs := parseRuleBody(body, false)
	if !validOrReport(w, errs) {
		return
	}
	rule, err := h.store.CreateRule(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toApprovalRuleJSON(rule))
}

func (h approvalHandlers) updateRule(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body approvalRuleBody
	if !decodeBodyUpTo(w, r, &body, maxApprovalRuleBodyBytes) {
		return
	}
	in, errs := parseRuleBody(body, true)
	if !validOrReport(w, errs) {
		return
	}
	rule, err := h.store.UpdateRule(r.Context(), actor, id, *body.Version, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toApprovalRuleJSON(rule))
}

func (h approvalHandlers) deleteRule(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.store.DeleteRule(r.Context(), actor, id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h approvalHandlers) listDelegations(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var wantAll bool
	switch raw := r.URL.Query().Get("all"); raw {
	case "", "false":
		wantAll = false
	case "true":
		wantAll = true
	default:
		validOrReport400(w, organization.FieldErrors{"all": "invalid"})
		return
	}
	if wantAll {
		isAdmin, err := h.isApprovalAdmin(r.Context(), actor)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !isAdmin {
			writeErr(w, http.StatusForbidden, "forbidden")
			return
		}
	}

	list, err := h.store.ListDelegations(r.Context(), actor, wantAll)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]delegationJSON, 0, len(list))
	for _, d := range list {
		items = append(items, toDelegationJSON(d))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h approvalHandlers) createDelegation(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	var body delegationBody
	if !decodeBody(w, r, &body) {
		return
	}
	in, errs := parseDelegationBody(body)
	if !validOrReport(w, errs) {
		return
	}
	d, err := h.store.CreateDelegation(r.Context(), actor, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDelegationJSON(d))
}

func (h approvalHandlers) revokeDelegation(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	isAdmin, err := h.isApprovalAdmin(r.Context(), actor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	d, err := h.store.RevokeDelegation(r.Context(), actor, id, isAdmin)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toDelegationJSON(d))
}

func (h approvalHandlers) listInbox(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	list, err := h.store.ListInbox(r.Context(), actor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]inboxItemJSON, 0, len(list))
	for _, item := range list {
		items = append(items, inboxItemJSON{
			Request:          toApprovalRequestJSON(item.Request),
			OnBehalfOfUserID: item.OnBehalfOfUserID,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h approvalHandlers) listRequests(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	errs := organization.FieldErrors{}
	var filter approvals.RequestFilter
	if raw := r.URL.Query().Get("status"); raw != "" {
		st := approvals.RequestStatus(raw)
		switch st {
		case approvals.StatusPending, approvals.StatusApproved, approvals.StatusRejected, approvals.StatusEscalated, approvals.StatusCancelled:
			filter.Status = &st
		default:
			errs["status"] = "invalid"
		}
	}
	if raw := r.URL.Query().Get("document_type"); raw != "" {
		dt := approvals.DocumentType(raw)
		if !dt.Valid() {
			errs["document_type"] = "invalid"
		} else {
			filter.DocumentType = &dt
		}
	}
	if raw := r.URL.Query().Get("document_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			errs["document_id"] = "invalid"
		} else {
			filter.DocumentID = &id
		}
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			errs["limit"] = "invalid"
		} else {
			filter.Limit = n
		}
	}
	if !validOrReport400(w, errs) {
		return
	}

	isAdmin, err := h.isApprovalAdmin(r.Context(), actor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	list, err := h.store.ListRequests(r.Context(), actor, filter, isAdmin)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]approvalRequestJSON, 0, len(list))
	for _, req := range list {
		items = append(items, toApprovalRequestJSON(req))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h approvalHandlers) getRequest(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	isAdmin, err := h.isApprovalAdmin(r.Context(), actor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	req, err := h.store.GetRequest(r.Context(), actor, id, isAdmin)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toApprovalRequestJSON(req))
}

func (h approvalHandlers) approve(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body decisionBody
	if !decodeBody(w, r, &body) {
		return
	}
	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if !validOrReport(w, errs) {
		return
	}
	req, err := h.store.Approve(r.Context(), actor, id, *body.Version, deref(body.Note))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toApprovalRequestJSON(req))
}

func (h approvalHandlers) reject(w http.ResponseWriter, r *http.Request, actor uuid.UUID) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body decisionBody
	if !decodeBody(w, r, &body) {
		return
	}
	errs := organization.FieldErrors{}
	requireVersion(errs, body.Version)
	if strings.TrimSpace(deref(body.Note)) == "" {
		errs["note"] = "required"
	}
	if !validOrReport(w, errs) {
		return
	}
	req, err := h.store.Reject(r.Context(), actor, id, *body.Version, deref(body.Note))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toApprovalRequestJSON(req))
}

// ------------------------------------------------------------------ parsers

func parseRuleBody(b approvalRuleBody, isUpdate bool) (approvals.RuleInput, organization.FieldErrors) {
	errs := organization.FieldErrors{}
	if isUpdate {
		requireVersion(errs, b.Version)
		requireActive(errs, b.IsActive)
	}
	priorityOrder := int32(100)
	if b.PriorityOrder != nil {
		priorityOrder = *b.PriorityOrder
	}
	isActive := true
	if b.IsActive != nil {
		isActive = *b.IsActive
	}
	var priority *approvals.Priority
	if b.Priority != nil && *b.Priority != "" {
		p := approvals.Priority(*b.Priority)
		priority = &p
	}

	in := approvals.RuleInput{
		Name:          deref(b.Name),
		DocumentType:  approvals.DocumentType(deref(b.DocumentType)),
		MinCost:       b.MinCost,
		MaxCost:       b.MaxCost,
		SiteID:        parseOptionalUUID(b.SiteID, "site_id", errs),
		CategoryID:    parseOptionalUUID(b.CategoryID, "category_id", errs),
		Priority:      priority,
		PriorityOrder: priorityOrder,
		IsActive:      isActive,
	}

	if b.Steps == nil {
		errs["steps"] = "required"
	} else if len(*b.Steps) == 0 || len(*b.Steps) > approvals.MaxRuleSteps {
		errs["steps"] = "invalid_count"
	} else {
		in.Steps = make([]approvals.RuleStepInput, 0, len(*b.Steps))
		nextStepNo := int32(1)
		for i, st := range *b.Steps {
			prefix := fmt.Sprintf("steps[%d]", i)
			stepNo := nextStepNo
			nextStepNo++
			if st.StepNo != nil {
				stepNo = *st.StepNo
			}
			var siteMode *approvals.SiteMode
			if st.SiteMode != nil && *st.SiteMode != "" {
				m := approvals.SiteMode(*st.SiteMode)
				siteMode = &m
			}
			in.Steps = append(in.Steps, approvals.RuleStepInput{
				StepNo:           stepNo,
				ApproverType:     approvals.ApproverType(deref(st.ApproverType)),
				RoleID:           parseOptionalUUID(st.RoleID, prefix+".role_id", errs),
				SiteMode:         siteMode,
				ParentLevels:     st.ParentLevels,
				SpecificSiteID:   parseOptionalUUID(st.SpecificSiteID, prefix+".specific_site_id", errs),
				UserID:           parseOptionalUUID(st.UserID, prefix+".user_id", errs),
				ReminderHours:    st.ReminderHours,
				TimeoutHours:     st.TimeoutHours,
				EscalationType:   approvals.EscalationType(deref(st.EscalationType)),
				EscalationRoleID: parseOptionalUUID(st.EscalationRoleID, prefix+".escalation_role_id", errs),
				EscalationUserID: parseOptionalUUID(st.EscalationUserID, prefix+".escalation_user_id", errs),
			})
		}
	}

	if err := in.Validate(); err != nil {
		var valErr *approvals.ValidationError
		if errors.As(err, &valErr) {
			errs = merge(errs, organization.FieldErrors(valErr.Fields))
		}
	}
	return in, errs
}

func parseDelegationBody(b delegationBody) (approvals.DelegationInput, organization.FieldErrors) {
	errs := organization.FieldErrors{}
	var in approvals.DelegationInput

	if b.DelegateUserID == nil || *b.DelegateUserID == "" {
		errs["delegate_user_id"] = "required"
	} else if parsed, err := uuid.Parse(*b.DelegateUserID); err != nil || parsed == uuid.Nil {
		errs["delegate_user_id"] = "invalid_id"
	} else {
		in.DelegateUserID = parsed
	}

	if b.DocumentType != nil && *b.DocumentType != "" {
		dt := approvals.DocumentType(*b.DocumentType)
		if !dt.Valid() {
			errs["document_type"] = "invalid"
		} else {
			in.DocumentType = &dt
		}
	}

	if b.StartsAt == nil || *b.StartsAt == "" {
		errs["starts_at"] = "required"
	} else if ts, err := time.Parse(time.RFC3339, *b.StartsAt); err != nil {
		errs["starts_at"] = "invalid"
	} else {
		in.StartsAt = ts
	}

	if b.EndsAt == nil || *b.EndsAt == "" {
		errs["ends_at"] = "required"
	} else if ts, err := time.Parse(time.RFC3339, *b.EndsAt); err != nil {
		errs["ends_at"] = "invalid"
	} else {
		in.EndsAt = ts
	}

	if !in.StartsAt.IsZero() && !in.EndsAt.IsZero() && !in.EndsAt.After(in.StartsAt) {
		errs["ends_at"] = "must_be_after_starts_at"
	}

	in.Reason = deref(b.Reason)
	if len(strings.TrimSpace(in.Reason)) > 500 {
		errs["reason"] = "too_long"
	}

	return in, errs
}

func parseOptionalUUID(raw *string, field string, errs organization.FieldErrors) *uuid.UUID {
	if raw == nil || *raw == "" {
		return nil
	}
	id, err := uuid.Parse(*raw)
	if err != nil || id == uuid.Nil {
		errs[field] = "invalid_id"
		return nil
	}
	return &id
}

func (h approvalHandlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var valErr *approvals.ValidationError
	switch {
	case errors.As(err, &valErr):
		validOrReport(w, organization.FieldErrors(valErr.Fields))
	case errors.Is(err, approvals.ErrValidation):
		writeErr(w, http.StatusUnprocessableEntity, "validation_failed")
	case errors.Is(err, approvals.ErrNoteRequired):
		validOrReport(w, organization.FieldErrors{"note": "required"})
	case errors.Is(err, approvals.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
	case errors.Is(err, approvals.ErrVersionConflict):
		writeErr(w, http.StatusConflict, "version_conflict")
	case errors.Is(err, approvals.ErrAlreadyPending):
		writeErr(w, http.StatusConflict, "already_pending")
	case errors.Is(err, approvals.ErrNotPending):
		writeErr(w, http.StatusConflict, "not_pending")
	case errors.Is(err, approvals.ErrSelfApproval):
		writeErr(w, http.StatusForbidden, "self_approval_forbidden")
	case errors.Is(err, approvals.ErrNotApprover), errors.Is(err, approvals.ErrForbidden):
		writeErr(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, approvals.ErrBusy):
		w.Header().Set("Retry-After", "1")
		writeErr(w, http.StatusServiceUnavailable, "busy")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
	default:
		h.log.ErrorContext(r.Context(), "approval handler failed",
			slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
}
