package pm

import (
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// TargetType specifies whether a schedule targets a single asset or an asset category.
type TargetType string

const (
	TargetAsset    TargetType = "ASSET"
	TargetCategory TargetType = "CATEGORY"
)

// Valid reports whether t is a known target type.
func (t TargetType) Valid() bool {
	return t == TargetAsset || t == TargetCategory
}

// TriggerType specifies what triggers preventive maintenance.
type TriggerType string

const (
	TriggerTimeFixed    TriggerType = "TIME_FIXED"
	TriggerTimeFloating TriggerType = "TIME_FLOATING"
	TriggerMeter        TriggerType = "METER"
)

// Valid reports whether t is a known trigger type.
func (t TriggerType) Valid() bool {
	switch t {
	case TriggerTimeFixed, TriggerTimeFloating, TriggerMeter:
		return true
	default:
		return false
	}
}

// IntervalUnit is the time unit for time-based schedules.
type IntervalUnit string

const (
	UnitDay   IntervalUnit = "DAY"
	UnitMonth IntervalUnit = "MONTH"
)

// Valid reports whether u is a known interval unit.
func (u IntervalUnit) Valid() bool {
	return u == UnitDay || u == UnitMonth
}

// Priority is the urgency / priority level of a maintenance schedule.
type Priority string

const (
	PriorityLow      Priority = "LOW"
	PriorityMedium   Priority = "MEDIUM"
	PriorityHigh     Priority = "HIGH"
	PriorityCritical Priority = "CRITICAL"
)

// Valid reports whether p is a known priority value.
func (p Priority) Valid() bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityCritical:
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

	DefaultLeadDays  = 7
	MaxLeadDays      = 365
	MinIntervalValue = 1
	MaxIntervalValue = 3650

	maxCodeRunes        = 64
	maxNameRunes        = 200
	maxDescriptionRunes = 4000
	maxMeterNameRunes   = 60
	maxMeterUnitRunes   = 12
)

// meterDecimalRE matches numeric(14, 2) non-negative values: up to 12 integer digits and 2 fractional digits.
var meterDecimalRE = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,2})?$`)

// Schedule is one preventive maintenance schedule with enriched display and live meter fields.
type Schedule struct {
	ID                   uuid.UUID
	Code                 string
	Name                 string
	Description          string
	TargetType           TargetType
	AssetID              *uuid.UUID
	AssetCode            string
	AssetName            string
	CategoryID           *uuid.UUID
	CategoryName         string
	SiteID               *uuid.UUID
	SiteName             string
	DepartmentID         *uuid.UUID
	DepartmentName       string
	JobTemplateID        uuid.UUID
	JobTemplateCode      string
	JobTemplateName      string
	TriggerType          TriggerType
	IntervalValue        *int32
	IntervalUnit         *IntervalUnit
	LeadDays             int32
	AnchorDate           *time.Time
	NextDueDate          *time.Time
	LastCompletedAt      *time.Time
	MeterID              *uuid.UUID
	MeterName            string
	MeterUnit            string
	MeterInterval        *string
	MeterLead            string
	LastMeterValue       *string
	NextDueMeter         *string
	CurrentMeterValue    *string
	RemainingMeter       *string
	Priority             Priority
	AssignedEmployeeID   *uuid.UUID
	AssignedEmployeeName string
	VendorID             *uuid.UUID
	VendorName           string
	IsActive             bool
	IsOverdue            bool
	IsDueSoon            bool
	Version              int32
	CreatedBy            uuid.UUID
	CreatedByName        string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// Summary aggregates schedule counts across the caller's read scope.
type Summary struct {
	TotalActive    int
	DueWithin7Days int
	Overdue        int
	MeterBased     int
}

// ListFilter narrows schedule listing queries.
type ListFilter struct {
	Query         string
	TargetType    TargetType
	TriggerType   TriggerType
	AssetID       uuid.UUID
	CategoryID    uuid.UUID
	SiteID        uuid.UUID
	JobTemplateID uuid.UUID
	ActiveOnly    *bool
	DueOnly       bool
	Limit         int
	Offset        int
}

// ListResult is a paginated slice of schedules with summary KPIs and total matching count.
type ListResult struct {
	Summary Summary
	Items   []Schedule
	Total   int
}

// CalendarEvent is one scheduled or projected maintenance occurrence on the calendar.
type CalendarEvent struct {
	ScheduleID      uuid.UUID
	ScheduleCode    string
	ScheduleName    string
	TargetType      TargetType
	AssetID         *uuid.UUID
	AssetCode       string
	AssetName       string
	SiteName        string
	CategoryName    string
	TriggerType     TriggerType
	JobTemplateCode string
	JobTemplateName string
	Priority        Priority
	Date            time.Time
	IsOverdue       bool
	IsDueSoon       bool
	IsProjected     bool
}

// CreateInput holds fields for creating a new maintenance schedule.
type CreateInput struct {
	Code               string
	Name               string
	Description        string
	TargetType         TargetType
	AssetID            *uuid.UUID
	CategoryID         *uuid.UUID
	JobTemplateID      uuid.UUID
	TriggerType        TriggerType
	IntervalValue      *int32
	IntervalUnit       *IntervalUnit
	LeadDays           *int32
	AnchorDate         *time.Time
	NextDueDate        *time.Time
	MeterID            *uuid.UUID
	MeterName          string
	MeterUnit          string
	MeterInterval      *string
	MeterLead          string
	LastMeterValue     *string
	Priority           Priority
	AssignedEmployeeID *uuid.UUID
	VendorID           *uuid.UUID
	IsActive           *bool
}

// UpdateInput holds fields for updating an existing maintenance schedule.
type UpdateInput struct {
	Version            int32
	Code               string
	Name               string
	Description        string
	TargetType         TargetType
	AssetID            *uuid.UUID
	CategoryID         *uuid.UUID
	JobTemplateID      uuid.UUID
	TriggerType        TriggerType
	IntervalValue      *int32
	IntervalUnit       *IntervalUnit
	LeadDays           *int32
	AnchorDate         *time.Time
	NextDueDate        *time.Time
	MeterID            *uuid.UUID
	MeterName          string
	MeterUnit          string
	MeterInterval      *string
	MeterLead          string
	LastMeterValue     *string
	Priority           Priority
	AssignedEmployeeID *uuid.UUID
	VendorID           *uuid.UUID
}

// Validate normalizes and validates CreateInput.
func (in *CreateInput) Validate() error {
	fields := map[string]string{}
	validateScheduleFields(
		fields,
		&in.Code, &in.Name, &in.Description,
		&in.TargetType, in.AssetID, in.CategoryID,
		in.JobTemplateID,
		&in.TriggerType, in.IntervalValue, in.IntervalUnit,
		&in.LeadDays, &in.AnchorDate, &in.NextDueDate,
		in.MeterID, &in.MeterName, &in.MeterUnit,
		&in.MeterInterval, &in.MeterLead, &in.LastMeterValue,
		&in.Priority, in.AssignedEmployeeID, in.VendorID,
	)
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// Validate normalizes and validates UpdateInput.
func (in *UpdateInput) Validate() error {
	fields := map[string]string{}
	if in.Version < 1 {
		fields["version"] = "invalid"
	}
	validateScheduleFields(
		fields,
		&in.Code, &in.Name, &in.Description,
		&in.TargetType, in.AssetID, in.CategoryID,
		in.JobTemplateID,
		&in.TriggerType, in.IntervalValue, in.IntervalUnit,
		&in.LeadDays, &in.AnchorDate, &in.NextDueDate,
		in.MeterID, &in.MeterName, &in.MeterUnit,
		&in.MeterInterval, &in.MeterLead, &in.LastMeterValue,
		&in.Priority, in.AssignedEmployeeID, in.VendorID,
	)
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

func validateScheduleFields(
	fields map[string]string,
	code *string,
	name *string,
	description *string,
	targetType *TargetType,
	assetID *uuid.UUID,
	categoryID *uuid.UUID,
	jobTemplateID uuid.UUID,
	triggerType *TriggerType,
	intervalValue *int32,
	intervalUnit *IntervalUnit,
	leadDays **int32,
	anchorDate **time.Time,
	nextDueDate **time.Time,
	meterID *uuid.UUID,
	meterName *string,
	meterUnit *string,
	meterInterval **string,
	meterLead *string,
	lastMeterValue **string,
	priority *Priority,
	assignedEmployeeID *uuid.UUID,
	vendorID *uuid.UUID,
) {
	*code = strings.TrimSpace(*code)
	switch {
	case *code == "":
		fields["code"] = "required"
	case !isValidText(*code, false):
		fields["code"] = "invalid_characters"
	case utf8.RuneCountInString(*code) > maxCodeRunes:
		fields["code"] = "too_long"
	}

	*name = strings.TrimSpace(*name)
	switch {
	case *name == "":
		fields["name"] = "required"
	case !isValidText(*name, false):
		fields["name"] = "invalid_characters"
	case utf8.RuneCountInString(*name) > maxNameRunes:
		fields["name"] = "too_long"
	}

	*description = strings.TrimSpace(*description)
	if *description != "" {
		switch {
		case !isValidText(*description, true):
			fields["description"] = "invalid_characters"
		case utf8.RuneCountInString(*description) > maxDescriptionRunes:
			fields["description"] = "too_long"
		}
	}

	if !targetType.Valid() {
		fields["target_type"] = "invalid"
	} else {
		switch *targetType {
		case TargetAsset:
			if assetID == nil || *assetID == uuid.Nil {
				fields["asset_id"] = "required"
			}
			if categoryID != nil {
				fields["category_id"] = "not_allowed"
			}
		case TargetCategory:
			if categoryID == nil || *categoryID == uuid.Nil {
				fields["category_id"] = "required"
			}
			if assetID != nil {
				fields["asset_id"] = "not_allowed"
			}
		}
	}

	if jobTemplateID == uuid.Nil {
		fields["job_template_id"] = "required"
	}

	if *leadDays == nil {
		d := int32(DefaultLeadDays)
		*leadDays = &d
	} else if **leadDays < 0 || **leadDays > MaxLeadDays {
		fields["lead_days"] = "out_of_range"
	}

	if *priority == "" {
		*priority = PriorityMedium
	} else if !priority.Valid() {
		fields["priority"] = "invalid"
	}

	if assignedEmployeeID != nil && *assignedEmployeeID == uuid.Nil {
		fields["assigned_employee_id"] = "invalid"
	}
	if vendorID != nil && *vendorID == uuid.Nil {
		fields["vendor_id"] = "invalid"
	}

	*meterName = strings.TrimSpace(*meterName)
	*meterUnit = strings.TrimSpace(*meterUnit)
	*meterLead = strings.TrimSpace(*meterLead)

	if !triggerType.Valid() {
		fields["trigger_type"] = "invalid"
		return
	}

	switch *triggerType {
	case TriggerTimeFixed, TriggerTimeFloating:
		if intervalValue == nil {
			fields["interval_value"] = "required"
		} else if *intervalValue < MinIntervalValue || *intervalValue > MaxIntervalValue {
			fields["interval_value"] = "out_of_range"
		}
		if intervalUnit == nil {
			fields["interval_unit"] = "required"
		} else if !intervalUnit.Valid() {
			fields["interval_unit"] = "invalid"
		}
		if *anchorDate == nil || (*anchorDate).IsZero() {
			fields["anchor_date"] = "required"
		} else {
			norm := dateOnly(**anchorDate)
			*anchorDate = &norm
		}
		if *nextDueDate != nil {
			if (*nextDueDate).IsZero() {
				fields["next_due_date"] = "invalid"
			} else {
				norm := dateOnly(**nextDueDate)
				*nextDueDate = &norm
			}
		}
		if meterID != nil {
			fields["meter_id"] = "not_allowed"
		}
		if *meterInterval != nil && strings.TrimSpace(**meterInterval) != "" {
			fields["meter_interval"] = "not_allowed"
		} else {
			*meterInterval = nil
		}
		if *lastMeterValue != nil && strings.TrimSpace(**lastMeterValue) != "" {
			fields["last_meter_value"] = "not_allowed"
		} else {
			*lastMeterValue = nil
		}
		*meterName = ""
		*meterUnit = ""
		*meterLead = "0.00"

	case TriggerMeter:
		if intervalValue != nil {
			fields["interval_value"] = "not_allowed"
		}
		if intervalUnit != nil {
			fields["interval_unit"] = "not_allowed"
		}
		if *anchorDate != nil {
			fields["anchor_date"] = "not_allowed"
		}
		if *nextDueDate != nil {
			fields["next_due_date"] = "not_allowed"
		}

		if *meterInterval == nil || strings.TrimSpace(**meterInterval) == "" {
			fields["meter_interval"] = "required"
		} else if _, norm, ok := parsePositiveMeterDecimal(**meterInterval); !ok {
			fields["meter_interval"] = "invalid"
		} else {
			*meterInterval = &norm
		}

		if *meterLead == "" {
			*meterLead = "0.00"
		} else if _, norm, ok := parseNonNegativeMeterDecimal(*meterLead); !ok {
			fields["meter_lead"] = "invalid"
		} else {
			*meterLead = norm
		}

		if *lastMeterValue != nil {
			if strings.TrimSpace(**lastMeterValue) == "" {
				*lastMeterValue = nil
			} else if _, norm, ok := parseNonNegativeMeterDecimal(**lastMeterValue); !ok {
				fields["last_meter_value"] = "invalid"
			} else {
				*lastMeterValue = &norm
			}
		}

		switch *targetType {
		case TargetAsset:
			if meterID == nil || *meterID == uuid.Nil {
				fields["meter_id"] = "required"
			}
		case TargetCategory:
			if meterID != nil {
				fields["meter_id"] = "not_allowed"
			}
			switch {
			case *meterName == "":
				fields["meter_name"] = "required"
			case !isValidText(*meterName, false):
				fields["meter_name"] = "invalid_characters"
			case utf8.RuneCountInString(*meterName) > maxMeterNameRunes:
				fields["meter_name"] = "too_long"
			}
			switch {
			case *meterUnit == "":
				fields["meter_unit"] = "required"
			case !isValidText(*meterUnit, false):
				fields["meter_unit"] = "invalid_characters"
			case utf8.RuneCountInString(*meterUnit) > maxMeterUnitRunes:
				fields["meter_unit"] = "too_long"
			}
		}
	}
}

func parsePositiveMeterDecimal(s string) (*big.Rat, string, bool) {
	r, norm, ok := parseNonNegativeMeterDecimal(s)
	if !ok || r.Sign() <= 0 {
		return nil, "", false
	}
	return r, norm, true
}

func parseNonNegativeMeterDecimal(s string) (*big.Rat, string, bool) {
	s = strings.TrimSpace(s)
	if !meterDecimalRE.MatchString(s) {
		return nil, "", false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() < 0 {
		return nil, "", false
	}
	return r, r.FloatString(2), true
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
