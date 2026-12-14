package transfers

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
)

// Status is the lifecycle state of a cross-site asset transfer.
type Status string

const (
	StatusDraft           Status = "DRAFT"
	StatusDiajukan        Status = "DIAJUKAN"
	StatusDisetujui       Status = "DISETUJUI"
	StatusDalamPerjalanan Status = "DALAM_PERJALANAN"
	StatusDiterima        Status = "DITERIMA"
	StatusDitolak         Status = "DITOLAK"
	StatusDibatalkan      Status = "DIBATALKAN"
)

// Valid reports whether s is a known transfer status.
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusDiajukan, StatusDisetujui,
		StatusDalamPerjalanan, StatusDiterima, StatusDitolak, StatusDibatalkan:
		return true
	default:
		return false
	}
}

// Direction filters transfers relative to a site.
type Direction string

const (
	DirectionIncoming Direction = "incoming"
	DirectionOutgoing Direction = "outgoing"
)

// Valid reports whether d is a known transfer direction filter.
func (d Direction) Valid() bool {
	return d == DirectionIncoming || d == DirectionOutgoing
}

// Limits and defaults.
const (
	DefaultListLimit = 50
	MaxListLimit     = 200
	MaxOffset        = 100000
	MaxLines         = 50

	maxReasonRunes        = 2000
	maxShippingRefRunes   = 120
	maxHandoverNotesRunes = 2000
	maxLineNotesRunes     = 1000
)

// Data names the scope columns on transfers for authz.Filter, visible to both
// origin and destination site grants.
func Data(alias string) authz.DataType {
	return authz.DataType{
		Companies:  []string{alias + ".company_id"},
		Sites:      []string{alias + ".from_site_id", alias + ".to_site_id"},
		Department: alias + ".department_id",
		Owner:      "EXISTS (SELECT 1 FROM public.users u WHERE u.tenant_id = " + alias + ".tenant_id AND u.id = " + alias + ".requested_by AND u.employee_id = {me})",
	}
}

// OriginData names the scope columns restricted to the transfer's origin site.
func OriginData(alias string) authz.DataType {
	return authz.DataType{
		Companies:  []string{alias + ".company_id"},
		Sites:      []string{alias + ".from_site_id"},
		Department: alias + ".department_id",
		Owner:      "EXISTS (SELECT 1 FROM public.users u WHERE u.tenant_id = " + alias + ".tenant_id AND u.id = " + alias + ".requested_by AND u.employee_id = {me})",
	}
}

// DestinationData names the scope columns restricted to the transfer's destination site.
func DestinationData(alias string) authz.DataType {
	return authz.DataType{
		Companies:  []string{alias + ".company_id"},
		Sites:      []string{alias + ".to_site_id"},
		Department: alias + ".department_id",
		Owner:      "EXISTS (SELECT 1 FROM public.users u WHERE u.tenant_id = " + alias + ".tenant_id AND u.id = " + alias + ".requested_by AND u.employee_id = {me})",
	}
}

// Transfer is the header record of a cross-site asset transfer.
type Transfer struct {
	ID                       uuid.UUID
	TransferNo               string
	CompanyID                uuid.UUID
	FromSiteID               uuid.UUID
	FromSiteCode             string
	FromSiteName             string
	ToSiteID                 uuid.UUID
	ToSiteCode               string
	ToSiteName               string
	ToLocationID             uuid.UUID
	ToLocationName           string
	ToDepartmentID           *uuid.UUID
	ToDepartmentName         string
	ToCustodianEmployeeID    *uuid.UUID
	ToCustodianName          string
	DepartmentID             *uuid.UUID
	DepartmentName           string
	Status                   Status
	Reason                   string
	ShippingRef              string
	HandoverNotes            string
	CurrentApprovalRequestID *uuid.UUID
	RequestedBy              uuid.UUID
	RequestedByName          string
	SubmittedAt              *time.Time
	ApprovedAt               *time.Time
	ShippedAt                *time.Time
	ShippedBy                *uuid.UUID
	ShippedByName            string
	ReceivedAt               *time.Time
	ReceivedBy               *uuid.UUID
	ReceivedByName           string
	LineCount                int
	Version                  int32
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

// TransferLine is one asset included in a transfer along with origin snapshots and condition checks.
type TransferLine struct {
	ID                      uuid.UUID
	TransferID              uuid.UUID
	AssetID                 uuid.UUID
	AssetCode               string
	AssetName               string
	AssetStatus             string
	ComponentCount          int
	FromLocationID          uuid.UUID
	FromLocationName        string
	FromDepartmentID        uuid.UUID
	FromDepartmentName      string
	FromCustodianEmployeeID *uuid.UUID
	FromCustodianName       string
	ShippedConditionID      *uuid.UUID
	ShippedConditionName    string
	ReceivedConditionID     *uuid.UUID
	ReceivedConditionName   string
	Notes                   string
	CreatedAt               time.Time
}

// TransferDetail is a transfer header with its enriched asset lines.
type TransferDetail struct {
	Transfer
	Lines []TransferLine
}

// CreateLineInput names one asset to include in a new transfer.
type CreateLineInput struct {
	AssetID uuid.UUID
	Notes   string
}

// CreateInput creates a new DRAFT cross-site asset transfer.
type CreateInput struct {
	ToSiteID              uuid.UUID
	ToLocationID          uuid.UUID
	ToDepartmentID        *uuid.UUID
	ToCustodianEmployeeID *uuid.UUID
	Reason                string
	Lines                 []CreateLineInput
}

// Validate normalizes and validates CreateInput.
func (in *CreateInput) Validate() error {
	fields := map[string]string{}

	if in.ToSiteID == uuid.Nil {
		fields["to_site_id"] = "required"
	}
	if in.ToLocationID == uuid.Nil {
		fields["to_location_id"] = "required"
	}
	if in.ToDepartmentID != nil && *in.ToDepartmentID == uuid.Nil {
		fields["to_department_id"] = "invalid"
	}
	if in.ToCustodianEmployeeID != nil && *in.ToCustodianEmployeeID == uuid.Nil {
		fields["to_custodian_employee_id"] = "invalid"
	}

	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		fields["reason"] = "required"
	} else if utf8.RuneCountInString(in.Reason) > maxReasonRunes {
		fields["reason"] = "too_long"
	} else if !isValidText(in.Reason, true) {
		fields["reason"] = "invalid_characters"
	}

	if len(in.Lines) == 0 {
		fields["lines"] = "required"
	} else if len(in.Lines) > MaxLines {
		fields["lines"] = "too_many"
	} else {
		seen := make(map[uuid.UUID]struct{}, len(in.Lines))
		for i := range in.Lines {
			prefix := fmt.Sprintf("lines[%d]", i)
			line := &in.Lines[i]
			if line.AssetID == uuid.Nil {
				fields[prefix+".asset_id"] = "required"
			} else {
				if _, dup := seen[line.AssetID]; dup {
					fields[prefix+".asset_id"] = "duplicate"
				}
				seen[line.AssetID] = struct{}{}
			}
			line.Notes = strings.TrimSpace(line.Notes)
			if utf8.RuneCountInString(line.Notes) > maxLineNotesRunes {
				fields[prefix+".notes"] = "too_long"
			} else if !isValidText(line.Notes, true) {
				fields[prefix+".notes"] = "invalid_characters"
			}
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// ShipLineCondition records the condition of one asset when shipped.
type ShipLineCondition struct {
	AssetID            uuid.UUID
	ShippedConditionID *uuid.UUID
}

// ShipInput transitions an approved transfer to DALAM_PERJALANAN.
type ShipInput struct {
	Version        int32
	ShippingRef    string
	LineConditions []ShipLineCondition
}

// Validate normalizes and validates ShipInput.
func (in *ShipInput) Validate() error {
	fields := map[string]string{}

	if in.Version < 1 {
		fields["version"] = "invalid"
	}
	in.ShippingRef = strings.TrimSpace(in.ShippingRef)
	if utf8.RuneCountInString(in.ShippingRef) > maxShippingRefRunes {
		fields["shipping_ref"] = "too_long"
	} else if !isValidText(in.ShippingRef, false) {
		fields["shipping_ref"] = "invalid_characters"
	}

	seen := make(map[uuid.UUID]struct{}, len(in.LineConditions))
	for i, lc := range in.LineConditions {
		prefix := fmt.Sprintf("line_conditions[%d]", i)
		if lc.AssetID == uuid.Nil {
			fields[prefix+".asset_id"] = "required"
		} else {
			if _, dup := seen[lc.AssetID]; dup {
				fields[prefix+".asset_id"] = "duplicate"
			}
			seen[lc.AssetID] = struct{}{}
		}
		if lc.ShippedConditionID != nil && *lc.ShippedConditionID == uuid.Nil {
			fields[prefix+".shipped_condition_id"] = "invalid"
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// ReceiveLineCondition records the condition and optional handover note for one asset upon receipt.
type ReceiveLineCondition struct {
	AssetID             uuid.UUID
	ReceivedConditionID *uuid.UUID
	Notes               string
}

// ReceiveInput transitions an in-transit transfer to DITERIMA and moves the assets.
type ReceiveInput struct {
	Version        int32
	HandoverNotes  string
	LineConditions []ReceiveLineCondition
}

// Validate normalizes and validates ReceiveInput.
func (in *ReceiveInput) Validate() error {
	fields := map[string]string{}

	if in.Version < 1 {
		fields["version"] = "invalid"
	}
	in.HandoverNotes = strings.TrimSpace(in.HandoverNotes)
	if utf8.RuneCountInString(in.HandoverNotes) > maxHandoverNotesRunes {
		fields["handover_notes"] = "too_long"
	} else if !isValidText(in.HandoverNotes, true) {
		fields["handover_notes"] = "invalid_characters"
	}

	seen := make(map[uuid.UUID]struct{}, len(in.LineConditions))
	for i := range in.LineConditions {
		prefix := fmt.Sprintf("line_conditions[%d]", i)
		lc := &in.LineConditions[i]
		if lc.AssetID == uuid.Nil {
			fields[prefix+".asset_id"] = "required"
		} else {
			if _, dup := seen[lc.AssetID]; dup {
				fields[prefix+".asset_id"] = "duplicate"
			}
			seen[lc.AssetID] = struct{}{}
		}
		if lc.ReceivedConditionID != nil && *lc.ReceivedConditionID == uuid.Nil {
			fields[prefix+".received_condition_id"] = "invalid"
		}
		lc.Notes = strings.TrimSpace(lc.Notes)
		if utf8.RuneCountInString(lc.Notes) > maxLineNotesRunes {
			fields[prefix+".notes"] = "too_long"
		} else if !isValidText(lc.Notes, true) {
			fields[prefix+".notes"] = "invalid_characters"
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// ListFilter narrows List.
type ListFilter struct {
	Status     Status
	FromSiteID uuid.UUID
	ToSiteID   uuid.UUID
	SiteID     uuid.UUID
	Direction  Direction
	Query      string
	Limit      int
	Offset     int
}

// Summary holds status counts across visible transfers.
type Summary struct {
	TotalDraft     int
	TotalPending   int
	TotalApproved  int
	TotalInTransit int
	TotalReceived  int
}

// ListResult is a paginated list of transfers plus status summary counts.
type ListResult struct {
	Items   []Transfer
	Total   int
	Summary Summary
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
