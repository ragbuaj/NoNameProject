package approvals

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	lockTimeout = "5s"
	// MaxRuleSteps is the maximum number of steps allowed in one approval rule.
	MaxRuleSteps    = 20
	maxParentLevels = 10
	maxSLAHours     = 720
)

var moneyRE = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,2})?$`)

// DocumentType identifies a document kind governed by the approval engine.
type DocumentType string

const (
	DocWorkOrder           DocumentType = "WORK_ORDER"
	DocEmergencyWO         DocumentType = "EMERGENCY_WO"
	DocTransfer            DocumentType = "TRANSFER"
	DocStocktakeAdjustment DocumentType = "STOCKTAKE_ADJUSTMENT"
	DocDisposal            DocumentType = "DISPOSAL"
)

func (d DocumentType) Valid() bool {
	switch d {
	case DocWorkOrder, DocEmergencyWO, DocTransfer, DocStocktakeAdjustment, DocDisposal:
		return true
	default:
		return false
	}
}

// Priority is the optional document priority filter.
type Priority string

const (
	PriorityLow      Priority = "LOW"
	PriorityMedium   Priority = "MEDIUM"
	PriorityHigh     Priority = "HIGH"
	PriorityCritical Priority = "CRITICAL"
)

func (p Priority) Valid() bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityCritical:
		return true
	default:
		return false
	}
}

// ApproverType determines whether a step targets a role or a specific user.
type ApproverType string

const (
	ApproverRole ApproverType = "ROLE"
	ApproverUser ApproverType = "USER"
)

func (a ApproverType) Valid() bool {
	return a == ApproverRole || a == ApproverUser
}

// SiteMode determines how a ROLE step resolves its target site.
type SiteMode string

const (
	SiteModeDocument    SiteMode = "DOCUMENT_SITE"
	SiteModeParent      SiteMode = "PARENT_SITE"
	SiteModeSpecific    SiteMode = "SPECIFIC_SITE"
	SiteModeDestination SiteMode = "DESTINATION_SITE"
)

func (m SiteMode) Valid() bool {
	return m == SiteModeDocument || m == SiteModeParent || m == SiteModeSpecific || m == SiteModeDestination
}

// EscalationType determines how a step escalates on timeout or zero candidates.
type EscalationType string

const (
	EscalateNextStep    EscalationType = "NEXT_STEP"
	EscalateRole        EscalationType = "ROLE"
	EscalateUser        EscalationType = "USER"
	EscalateTenantAdmin EscalationType = "TENANT_ADMIN"
)

func (e EscalationType) Valid() bool {
	switch e {
	case EscalateNextStep, EscalateRole, EscalateUser, EscalateTenantAdmin:
		return true
	default:
		return false
	}
}

// RequestStatus is the lifecycle state of an approval request.
type RequestStatus string

const (
	StatusPending   RequestStatus = "PENDING"
	StatusApproved  RequestStatus = "APPROVED"
	StatusRejected  RequestStatus = "REJECTED"
	StatusEscalated RequestStatus = "ESCALATED"
	StatusCancelled RequestStatus = "CANCELLED"
)

// StepStatus is the lifecycle state of an approval request step.
type StepStatus string

const (
	StepWaiting          StepStatus = "WAITING"
	StepPending          StepStatus = "PENDING"
	StepApproved         StepStatus = "APPROVED"
	StepRejected         StepStatus = "REJECTED"
	StepEscalated        StepStatus = "ESCALATED"
	StepSkippedCancelled StepStatus = "SKIPPED_CANCELLED"
)

// ActionType is an append-only action recorded in approval_actions.
type ActionType string

const (
	ActionSubmitted ActionType = "SUBMITTED"
	ActionApproved  ActionType = "APPROVED"
	ActionRejected  ActionType = "REJECTED"
	ActionEscalated ActionType = "ESCALATED"
	ActionReminded  ActionType = "REMINDED"
	ActionCancelled ActionType = "CANCELLED"
)

// DelegationStatus is the lifecycle state of an approval delegation.
type DelegationStatus string

const (
	DelegationActive  DelegationStatus = "ACTIVE"
	DelegationRevoked DelegationStatus = "REVOKED"
)

// Rule is a configured approval rule and its ordered steps.
type Rule struct {
	ID            uuid.UUID
	Name          string
	DocumentType  DocumentType
	MinCost       *string
	MaxCost       *string
	SiteID        *uuid.UUID
	CategoryID    *uuid.UUID
	Priority      *Priority
	PriorityOrder int32
	IsActive      bool
	Version       int32
	CreatedBy     uuid.UUID
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Steps         []RuleStep
}

// RuleStep is one step in an approval rule's chain.
type RuleStep struct {
	ID               uuid.UUID
	RuleID           uuid.UUID
	StepNo           int32
	ApproverType     ApproverType
	RoleID           *uuid.UUID
	SiteMode         *SiteMode
	ParentLevels     *int32
	SpecificSiteID   *uuid.UUID
	UserID           *uuid.UUID
	ReminderHours    *int32
	TimeoutHours     *int32
	EscalationType   EscalationType
	EscalationRoleID *uuid.UUID
	EscalationUserID *uuid.UUID
}

// RuleFilter narrows ListRules.
type RuleFilter struct {
	DocumentType *DocumentType
	IsActive     *bool
}

// RuleInput is the payload for creating or updating an approval rule.
type RuleInput struct {
	Name          string
	DocumentType  DocumentType
	MinCost       *string
	MaxCost       *string
	SiteID        *uuid.UUID
	CategoryID    *uuid.UUID
	Priority      *Priority
	PriorityOrder int32
	IsActive      bool
	Steps         []RuleStepInput
}

// RuleStepInput is one step in RuleInput.
type RuleStepInput struct {
	StepNo           int32
	ApproverType     ApproverType
	RoleID           *uuid.UUID
	SiteMode         *SiteMode
	ParentLevels     *int32
	SpecificSiteID   *uuid.UUID
	UserID           *uuid.UUID
	ReminderHours    *int32
	TimeoutHours     *int32
	EscalationType   EscalationType
	EscalationRoleID *uuid.UUID
	EscalationUserID *uuid.UUID
}

// Delegation represents a time-bounded approval delegation.
type Delegation struct {
	ID              uuid.UUID
	DelegatorUserID uuid.UUID
	DelegateUserID  uuid.UUID
	DocumentType    *DocumentType
	StartsAt        time.Time
	EndsAt          time.Time
	Reason          string
	Status          DelegationStatus
	RevokedAt       *time.Time
	RevokedBy       *uuid.UUID
	CreatedAt       time.Time
}

// DelegationInput creates a new delegation for the acting user.
type DelegationInput struct {
	DelegateUserID uuid.UUID
	DocumentType   *DocumentType
	StartsAt       time.Time
	EndsAt         time.Time
	Reason         string
}

// DocumentContext holds the document attributes needed for rule matching and candidate resolution.
type DocumentContext struct {
	DocumentType      DocumentType
	DocumentID        uuid.UUID
	DocumentRef       string
	CompanyID         uuid.UUID
	SiteID            uuid.UUID
	DestinationSiteID *uuid.UUID
	DepartmentID      *uuid.UUID
	CategoryID        *uuid.UUID
	Cost              *string
	Priority          *Priority
	RequesterUserID   uuid.UUID
	DocumentOwnerID   *uuid.UUID
}

// IsSelfApprover reports whether uid is excluded from approving this document
// (either the submitter or the underlying document creator).
func (d DocumentContext) IsSelfApprover(uid uuid.UUID) bool {
	if uid == uuid.Nil {
		return false
	}
	if uid == d.RequesterUserID {
		return true
	}
	return d.DocumentOwnerID != nil && *d.DocumentOwnerID != uuid.Nil && uid == *d.DocumentOwnerID
}

// SubmitInput submits a document into the approval engine.
type SubmitInput struct {
	DocumentContext
}

// DecisionInput carries an approval or rejection decision.
type DecisionInput struct {
	RequestID uuid.UUID
	Version   int32
	Note      string
}

// Request is a submitted approval request with its snapshotted steps and append-only actions.
type Request struct {
	ID                uuid.UUID
	DocumentType      DocumentType
	DocumentID        uuid.UUID
	DocumentRef       string
	Round             int32
	RuleID            *uuid.UUID
	RuleName          string
	CompanyID         uuid.UUID
	SiteID            uuid.UUID
	DestinationSiteID *uuid.UUID
	DepartmentID      *uuid.UUID
	CategoryID        *uuid.UUID
	Cost              *string
	Priority          *Priority
	RequesterUserID   uuid.UUID
	DocumentOwnerID   *uuid.UUID
	Status            RequestStatus
	CurrentStepNo     int32
	TotalSteps        int32
	Version           int32
	SubmittedAt       time.Time
	DecidedAt         *time.Time
	Steps             []RequestStep
	Actions           []Action
}

// RequestStep is a snapshotted step on a submitted approval request.
type RequestStep struct {
	ID               uuid.UUID
	RequestID        uuid.UUID
	StepNo           int32
	ApproverType     ApproverType
	RoleID           *uuid.UUID
	SiteMode         *SiteMode
	ParentLevels     *int32
	SpecificSiteID   *uuid.UUID
	UserID           *uuid.UUID
	ReminderHours    *int32
	TimeoutHours     *int32
	EscalationType   EscalationType
	EscalationRoleID *uuid.UUID
	EscalationUserID *uuid.UUID
	ResolvedSiteID   *uuid.UUID
	Status           StepStatus
	ActivatedAt      *time.Time
	RemindedAt       *time.Time
	DueAt            *time.Time
	DecidedAt        *time.Time
}

// Action is one append-only event in approval_actions.
type Action struct {
	ID               uuid.UUID
	RequestID        uuid.UUID
	StepNo           int32
	Action           ActionType
	ActorUserID      *uuid.UUID
	OnBehalfOfUserID *uuid.UUID
	Note             string
	CreatedAt        time.Time
}

// Candidate is an eligible approver for a step.
// OnBehalfOfUserID is nil for a direct approver and set to the delegator's user ID for a delegate.
type Candidate struct {
	UserID           uuid.UUID
	OnBehalfOfUserID *uuid.UUID
}

// RequestFilter narrows ListRequests.
type RequestFilter struct {
	Status       *RequestStatus
	DocumentType *DocumentType
	DocumentID   *uuid.UUID
	Limit        int
}

// InboxItem is a pending approval request actionable by the calling user.
type InboxItem struct {
	Request          Request
	OnBehalfOfUserID *uuid.UUID
}

// Validate checks RuleInput for completeness and consistency.
func (in RuleInput) Validate() error {
	errs := map[string]string{}
	name := strings.TrimSpace(in.Name)
	if len(name) == 0 || len(name) > 120 {
		errs["name"] = "invalid_length"
	} else if !isValidText(name, false) {
		errs["name"] = "invalid_characters"
	}
	if !in.DocumentType.Valid() {
		errs["document_type"] = "invalid"
	}
	var minRat, maxRat *big.Rat
	if in.MinCost != nil {
		r, ok := parseNonNegativeMoney(*in.MinCost)
		if !ok {
			errs["min_cost"] = "invalid"
		} else {
			minRat = r
		}
	}
	if in.MaxCost != nil {
		r, ok := parseNonNegativeMoney(*in.MaxCost)
		if !ok {
			errs["max_cost"] = "invalid"
		} else {
			maxRat = r
		}
	}
	if minRat != nil && maxRat != nil && maxRat.Cmp(minRat) < 0 {
		errs["max_cost"] = "less_than_min_cost"
	}
	if in.Priority != nil && !in.Priority.Valid() {
		errs["priority"] = "invalid"
	}
	if in.PriorityOrder < 1 || in.PriorityOrder > 10000 {
		errs["priority_order"] = "out_of_range"
	}
	if len(in.Steps) == 0 || len(in.Steps) > MaxRuleSteps {
		errs["steps"] = "invalid_count"
	} else {
		expectedNo := int32(1)
		for i, st := range in.Steps {
			prefix := fmt.Sprintf("steps[%d]", i)
			if st.StepNo != expectedNo {
				errs[prefix+".step_no"] = "must_be_contiguous_1_to_n"
			}
			expectedNo++
			validateStepInput(prefix, st, errs)
		}
	}
	if len(errs) > 0 {
		return &ValidationError{Fields: errs}
	}
	return nil
}

func validateStepInput(prefix string, st RuleStepInput, errs map[string]string) {
	if !st.ApproverType.Valid() {
		errs[prefix+".approver_type"] = "invalid"
	} else if st.ApproverType == ApproverRole {
		if st.RoleID == nil || *st.RoleID == uuid.Nil {
			errs[prefix+".role_id"] = "required"
		}
		if st.UserID != nil && *st.UserID != uuid.Nil {
			errs[prefix+".user_id"] = "must_be_empty"
		}
		if st.SiteMode == nil || !st.SiteMode.Valid() {
			errs[prefix+".site_mode"] = "invalid"
		} else {
			switch *st.SiteMode {
			case SiteModeDocument, SiteModeDestination:
				if st.ParentLevels != nil {
					errs[prefix+".parent_levels"] = "must_be_empty"
				}
				if st.SpecificSiteID != nil {
					errs[prefix+".specific_site_id"] = "must_be_empty"
				}
			case SiteModeParent:
				if st.ParentLevels == nil || *st.ParentLevels < 1 || *st.ParentLevels > maxParentLevels {
					errs[prefix+".parent_levels"] = "out_of_range"
				}
				if st.SpecificSiteID != nil {
					errs[prefix+".specific_site_id"] = "must_be_empty"
				}
			case SiteModeSpecific:
				if st.SpecificSiteID == nil || *st.SpecificSiteID == uuid.Nil {
					errs[prefix+".specific_site_id"] = "required"
				}
				if st.ParentLevels != nil {
					errs[prefix+".parent_levels"] = "must_be_empty"
				}
			}
		}
	} else if st.ApproverType == ApproverUser {
		if st.UserID == nil || *st.UserID == uuid.Nil {
			errs[prefix+".user_id"] = "required"
		}
		if st.RoleID != nil {
			errs[prefix+".role_id"] = "must_be_empty"
		}
		if st.SiteMode != nil {
			errs[prefix+".site_mode"] = "must_be_empty"
		}
		if st.ParentLevels != nil {
			errs[prefix+".parent_levels"] = "must_be_empty"
		}
		if st.SpecificSiteID != nil {
			errs[prefix+".specific_site_id"] = "must_be_empty"
		}
	}

	if st.ReminderHours != nil && (*st.ReminderHours < 1 || *st.ReminderHours > maxSLAHours) {
		errs[prefix+".reminder_hours"] = "out_of_range"
	}
	if st.TimeoutHours != nil && (*st.TimeoutHours < 1 || *st.TimeoutHours > maxSLAHours) {
		errs[prefix+".timeout_hours"] = "out_of_range"
	}
	if st.ReminderHours != nil && st.TimeoutHours != nil && *st.ReminderHours >= *st.TimeoutHours {
		errs[prefix+".reminder_hours"] = "must_be_less_than_timeout"
	}

	esc := st.EscalationType
	if esc == "" {
		esc = EscalateNextStep
	}
	if !esc.Valid() {
		errs[prefix+".escalation_type"] = "invalid"
	} else {
		switch esc {
		case EscalateNextStep, EscalateTenantAdmin:
			if st.EscalationRoleID != nil {
				errs[prefix+".escalation_role_id"] = "must_be_empty"
			}
			if st.EscalationUserID != nil {
				errs[prefix+".escalation_user_id"] = "must_be_empty"
			}
		case EscalateRole:
			if st.EscalationRoleID == nil || *st.EscalationRoleID == uuid.Nil {
				errs[prefix+".escalation_role_id"] = "required"
			}
			if st.EscalationUserID != nil {
				errs[prefix+".escalation_user_id"] = "must_be_empty"
			}
		case EscalateUser:
			if st.EscalationUserID == nil || *st.EscalationUserID == uuid.Nil {
				errs[prefix+".escalation_user_id"] = "required"
			}
			if st.EscalationRoleID != nil {
				errs[prefix+".escalation_role_id"] = "must_be_empty"
			}
		}
	}
}

// Validate checks SubmitInput fields.
func (in SubmitInput) Validate() error {
	errs := map[string]string{}
	if !in.DocumentType.Valid() {
		errs["document_type"] = "invalid"
	}
	if in.DocumentID == uuid.Nil {
		errs["document_id"] = "required"
	}
	docRef := strings.TrimSpace(in.DocumentRef)
	if len(docRef) > 200 {
		errs["document_ref"] = "too_long"
	} else if !isValidText(docRef, false) {
		errs["document_ref"] = "invalid_characters"
	}
	if in.CompanyID == uuid.Nil {
		errs["company_id"] = "required"
	}
	if in.SiteID == uuid.Nil {
		errs["site_id"] = "required"
	}
	if in.RequesterUserID == uuid.Nil {
		errs["requester_user_id"] = "required"
	}
	if in.Cost != nil {
		if _, ok := parseNonNegativeMoney(*in.Cost); !ok {
			errs["cost"] = "invalid"
		}
	}
	if in.Priority != nil && !in.Priority.Valid() {
		errs["priority"] = "invalid"
	}
	if len(errs) > 0 {
		return &ValidationError{Fields: errs}
	}
	return nil
}

// MatchRule returns true if r matches doc.
// Rules must be pre-sorted by priority_order ASC, created_at ASC, id ASC when selecting the first match.
func MatchRule(r Rule, doc DocumentContext) bool {
	if !r.IsActive || r.DocumentType != doc.DocumentType {
		return false
	}
	if r.SiteID != nil && *r.SiteID != doc.SiteID {
		return false
	}
	if r.CategoryID != nil {
		if doc.CategoryID == nil || *r.CategoryID != *doc.CategoryID {
			return false
		}
	}
	if r.Priority != nil {
		if doc.Priority == nil || *r.Priority != *doc.Priority {
			return false
		}
	}
	if r.MinCost != nil || r.MaxCost != nil {
		if doc.Cost == nil {
			return false
		}
		docRat, ok := parseNonNegativeMoney(*doc.Cost)
		if !ok {
			return false
		}
		if r.MinCost != nil {
			minRat, ok := parseNonNegativeMoney(*r.MinCost)
			if !ok || docRat.Cmp(minRat) < 0 {
				return false
			}
		}
		if r.MaxCost != nil {
			maxRat, ok := parseNonNegativeMoney(*r.MaxCost)
			if !ok || docRat.Cmp(maxRat) > 0 {
				return false
			}
		}
	}
	return true
}

func parseNonNegativeMoney(s string) (*big.Rat, bool) {
	trimmed := strings.TrimSpace(s)
	if !moneyRE.MatchString(trimmed) {
		return nil, false
	}
	r, ok := new(big.Rat).SetString(trimmed)
	if !ok || r.Sign() < 0 {
		return nil, false
	}
	return r, true
}

func isValidText(s string, allowMultiline bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == 0 {
			return false
		}
		if allowMultiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func trimPtrString(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	return &t
}
