package disposals

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
)

// Method is how a disposed asset exits the organization.
type Method string

const (
	MethodSold     Method = "SOLD"
	MethodDonated  Method = "DONATED"
	MethodScrapped Method = "SCRAPPED"
)

// Valid reports whether m is a known disposal method.
func (m Method) Valid() bool {
	switch m {
	case MethodSold, MethodDonated, MethodScrapped:
		return true
	default:
		return false
	}
}

// ComponentAction determines what happens to installed child components when a parent asset is disposed.
type ComponentAction string

const (
	ComponentDisposeWithParent ComponentAction = "DISPOSE_WITH_PARENT"
	ComponentDetachIdle        ComponentAction = "DETACH_IDLE"
)

// Valid reports whether a is a known component action.
func (a ComponentAction) Valid() bool {
	return a == ComponentDisposeWithParent || a == ComponentDetachIdle
}

// Status is the lifecycle state of an asset disposal request.
type Status string

const (
	StatusDraft      Status = "DRAFT"
	StatusDiajukan   Status = "DIAJUKAN"
	StatusDisetujui  Status = "DISETUJUI"
	StatusDitolak    Status = "DITOLAK"
	StatusDibatalkan Status = "DIBATALKAN"
)

// Valid reports whether s is a known disposal status.
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusDiajukan, StatusDisetujui, StatusDitolak, StatusDibatalkan:
		return true
	default:
		return false
	}
}

// Limits and defaults.
const (
	DefaultListLimit = 50
	MaxListLimit     = 200
	MaxOffset        = 100000

	maxReasonRunes    = 2000
	maxRecipientRunes = 200
)

var moneyRE = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,2})?$`)

// Data names the scope columns on disposals for authz.Filter.
func Data(alias string) authz.DataType {
	return authz.DataType{
		Companies:  []string{alias + ".company_id"},
		Sites:      []string{alias + ".site_id"},
		Department: alias + ".department_id",
		Owner:      "EXISTS (SELECT 1 FROM public.users u WHERE u.tenant_id = " + alias + ".tenant_id AND u.id = " + alias + ".requested_by AND u.employee_id = {me})",
	}
}

// Disposal is an enriched asset disposal (write-off) record.
type Disposal struct {
	ID                       uuid.UUID
	DisposalNo               string
	CompanyID                uuid.UUID
	SiteID                   uuid.UUID
	SiteCode                 string
	SiteName                 string
	DepartmentID             uuid.UUID
	DepartmentName           string
	AssetID                  uuid.UUID
	AssetCode                string
	AssetName                string
	AssetStatus              string
	CategoryID               uuid.UUID
	CategoryName             string
	LocationName             string
	AcquisitionCost          *string
	ComponentCount           int
	Method                   Method
	ComponentAction          ComponentAction
	Status                   Status
	Reason                   string
	ProceedsAmount           *string
	RecipientName            string
	DisposalDate             *string
	CurrentApprovalRequestID *uuid.UUID
	RequestedBy              uuid.UUID
	RequestedByName          string
	SubmittedAt              *time.Time
	ApprovedAt               *time.Time
	CompletedAt              *time.Time
	Version                  int32
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

// Summary holds status counts across visible disposals.
type Summary struct {
	TotalDraft    int
	TotalPending  int
	TotalApproved int
	TotalRejected int
}

// ListFilter narrows List.
type ListFilter struct {
	Status  Status
	Method  Method
	SiteID  uuid.UUID
	AssetID uuid.UUID
	Query   string
	Limit   int
	Offset  int
}

// ListResult is a paginated list of disposals plus status summary counts.
type ListResult struct {
	Items   []Disposal
	Total   int
	Summary Summary
}

// CreateInput creates a new DRAFT asset disposal request.
type CreateInput struct {
	AssetID         uuid.UUID
	Method          Method
	ComponentAction ComponentAction
	Reason          string
	ProceedsAmount  *string
	RecipientName   string
	DisposalDate    *string
}

// Validate normalizes and validates CreateInput.
func (in *CreateInput) Validate() error {
	fields := map[string]string{}

	if in.AssetID == uuid.Nil {
		fields["asset_id"] = "required"
	}

	if in.Method == "" {
		fields["method"] = "required"
	} else if !in.Method.Valid() {
		fields["method"] = "invalid"
	}

	if in.ComponentAction == "" {
		in.ComponentAction = ComponentDisposeWithParent
	} else if !in.ComponentAction.Valid() {
		fields["component_action"] = "invalid"
	}

	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		fields["reason"] = "required"
	} else if utf8.RuneCountInString(in.Reason) > maxReasonRunes {
		fields["reason"] = "too_long"
	} else if !isValidText(in.Reason, true) {
		fields["reason"] = "invalid_characters"
	}

	if in.ProceedsAmount != nil {
		trimmed := strings.TrimSpace(*in.ProceedsAmount)
		if trimmed == "" {
			in.ProceedsAmount = nil
		} else if !moneyRE.MatchString(trimmed) {
			fields["proceeds_amount"] = "invalid_format"
		} else {
			in.ProceedsAmount = &trimmed
		}
	}

	in.RecipientName = strings.TrimSpace(in.RecipientName)
	if utf8.RuneCountInString(in.RecipientName) > maxRecipientRunes {
		fields["recipient_name"] = "too_long"
	} else if !isValidText(in.RecipientName, false) {
		fields["recipient_name"] = "invalid_characters"
	}

	if in.DisposalDate != nil {
		trimmed := strings.TrimSpace(*in.DisposalDate)
		if trimmed == "" {
			in.DisposalDate = nil
		} else if parsed, err := time.Parse(time.DateOnly, trimmed); err != nil || parsed.Format(time.DateOnly) != trimmed {
			fields["disposal_date"] = "invalid_format"
		} else {
			in.DisposalDate = &trimmed
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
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
