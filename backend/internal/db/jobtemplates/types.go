package jobtemplates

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

// WOType classifies the kind of maintenance or repair work for a template.
type WOType string

const (
	TypeRepair      WOType = "REPAIR"
	TypeMaintenance WOType = "MAINTENANCE"
	TypeInspection  WOType = "INSPECTION"
	TypeCalibration WOType = "CALIBRATION"
)

// Valid reports whether t is a known work order type.
func (t WOType) Valid() bool {
	switch t {
	case TypeRepair, TypeMaintenance, TypeInspection, TypeCalibration:
		return true
	default:
		return false
	}
}

// Priority is the default urgency / priority level of a job template.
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
	DefaultListLimit     = 50
	MaxListLimit         = 200
	MaxOffset            = 100000
	MaxEstimatedDuration = 525600
	MaxPlanItems         = 200
	MaxToolQty           = 10000

	maxCodeRunes        = 64
	maxNameRunes        = 200
	maxDescriptionRunes = 4000
	maxTaskDescRunes    = 1000
	maxPartCodeRunes    = 64
	maxUnitRunes        = 32
	maxNotesRunes       = 1000
)

var (
	moneyRE = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,2})?$`)
	qtyRE   = regexp.MustCompile(`^[0-9]{1,11}(\.[0-9]{1,3})?$`)
)

// Template is the header record of a reusable job template.
type Template struct {
	ID                       uuid.UUID
	Code                     string
	Name                     string
	Description              string
	CategoryID               *uuid.UUID
	CategoryCode             string
	CategoryName             string
	WOType                   WOType
	DefaultPriority          Priority
	EstimatedDurationMinutes int32
	IsActive                 bool
	Version                  int32
	CreatedBy                uuid.UUID
	CreatedByName            string
	TaskCount                int
	PartCount                int
	ToolCount                int
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

// TemplateTask is one ordered checklist item in a job template.
type TemplateTask struct {
	ID          uuid.UUID
	TemplateID  uuid.UUID
	Seq         int32
	Title       string
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TemplatePart is one estimated spare part or material line in a job template.
type TemplatePart struct {
	ID          uuid.UUID
	TemplateID  uuid.UUID
	PartName    string
	PartCode    string
	StockItemID *uuid.UUID
	PlannedQty  string
	Unit        string
	UnitCost    string
	Notes       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TemplateTool is one required tool or equipment line in a job template.
type TemplateTool struct {
	ID         uuid.UUID
	TemplateID uuid.UUID
	ToolName   string
	PlannedQty int32
	Notes      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// TemplateDetail is a job template with its full checklist, parts, and tools.
type TemplateDetail struct {
	Template
	Tasks []TemplateTask
	Parts []TemplatePart
	Tools []TemplateTool
}

// ListFilter narrows job template listing queries.
type ListFilter struct {
	Query      string
	CategoryID uuid.UUID
	WOType     WOType
	ActiveOnly *bool
	Limit      int
	Offset     int
}

// ListResult is a paginated slice of job templates and the total matching count.
type ListResult struct {
	Items []Template
	Total int
}

// TaskInput is one checklist item when creating or updating a job template.
type TaskInput struct {
	Seq         int32
	Title       string
	Description string
}

// PartInput is one estimated part line when creating or updating a job template.
type PartInput struct {
	PartName    string
	PartCode    string
	StockItemID *uuid.UUID
	PlannedQty  string
	Unit        string
	UnitCost    string
	Notes       string
}

// ToolInput is one required tool line when creating or updating a job template.
type ToolInput struct {
	ToolName   string
	PlannedQty int32
	Notes      string
}

// CreateInput holds fields for creating a new job template.
type CreateInput struct {
	Code                     string
	Name                     string
	Description              string
	CategoryID               *uuid.UUID
	WOType                   WOType
	DefaultPriority          Priority
	EstimatedDurationMinutes int32
	IsActive                 *bool
	Tasks                    []TaskInput
	Parts                    []PartInput
	Tools                    []ToolInput
}

// UpdateInput holds fields for updating an existing job template and replacing its line items.
type UpdateInput struct {
	Version                  int32
	Code                     string
	Name                     string
	Description              string
	CategoryID               *uuid.UUID
	WOType                   WOType
	DefaultPriority          Priority
	EstimatedDurationMinutes int32
	Tasks                    []TaskInput
	Parts                    []PartInput
	Tools                    []ToolInput
}

// Validate normalizes and validates CreateInput.
func (in *CreateInput) Validate() error {
	fields := map[string]string{}

	validateHeader(
		fields,
		&in.Code, &in.Name, &in.Description,
		in.CategoryID, &in.WOType, &in.DefaultPriority,
		in.EstimatedDurationMinutes,
	)
	validateItems(fields, in.Tasks, in.Parts, in.Tools)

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
	validateHeader(
		fields,
		&in.Code, &in.Name, &in.Description,
		in.CategoryID, &in.WOType, &in.DefaultPriority,
		in.EstimatedDurationMinutes,
	)
	validateItems(fields, in.Tasks, in.Parts, in.Tools)

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

func validateHeader(
	fields map[string]string,
	code *string,
	name *string,
	description *string,
	categoryID *uuid.UUID,
	woType *WOType,
	defaultPriority *Priority,
	estimatedDuration int32,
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

	if categoryID != nil && *categoryID == uuid.Nil {
		fields["category_id"] = "invalid"
	}

	if *woType == "" {
		*woType = TypeMaintenance
	} else if !woType.Valid() {
		fields["wo_type"] = "invalid"
	}

	if *defaultPriority == "" {
		*defaultPriority = PriorityMedium
	} else if !defaultPriority.Valid() {
		fields["default_priority"] = "invalid"
	}

	if estimatedDuration < 0 || estimatedDuration > MaxEstimatedDuration {
		fields["estimated_duration_minutes"] = "out_of_range"
	}
}

func validateItems(
	fields map[string]string,
	tasks []TaskInput,
	parts []PartInput,
	tools []ToolInput,
) {
	if len(tasks) > MaxPlanItems {
		fields["tasks"] = "too_many"
	} else {
		seenSeq := make(map[int32]bool, len(tasks))
		for i := range tasks {
			if tasks[i].Seq == 0 {
				tasks[i].Seq = int32(i + 1) //nolint:gosec // bounded by MaxPlanItems (200)
			}
			if tasks[i].Seq < 1 {
				fields[fmt.Sprintf("tasks[%d].seq", i)] = "invalid"
			} else if seenSeq[tasks[i].Seq] {
				fields[fmt.Sprintf("tasks[%d].seq", i)] = "duplicate"
			} else {
				seenSeq[tasks[i].Seq] = true
			}

			tasks[i].Title = strings.TrimSpace(tasks[i].Title)
			switch {
			case tasks[i].Title == "":
				fields[fmt.Sprintf("tasks[%d].title", i)] = "required"
			case !isValidText(tasks[i].Title, false):
				fields[fmt.Sprintf("tasks[%d].title", i)] = "invalid_characters"
			case utf8.RuneCountInString(tasks[i].Title) > maxNameRunes:
				fields[fmt.Sprintf("tasks[%d].title", i)] = "too_long"
			}

			tasks[i].Description = strings.TrimSpace(tasks[i].Description)
			if tasks[i].Description != "" {
				switch {
				case !isValidText(tasks[i].Description, true):
					fields[fmt.Sprintf("tasks[%d].description", i)] = "invalid_characters"
				case utf8.RuneCountInString(tasks[i].Description) > maxTaskDescRunes:
					fields[fmt.Sprintf("tasks[%d].description", i)] = "too_long"
				}
			}
		}
	}

	if len(parts) > MaxPlanItems {
		fields["parts"] = "too_many"
	} else {
		for i := range parts {
			parts[i].PartName = strings.TrimSpace(parts[i].PartName)
			switch {
			case parts[i].PartName == "":
				fields[fmt.Sprintf("parts[%d].part_name", i)] = "required"
			case !isValidText(parts[i].PartName, false):
				fields[fmt.Sprintf("parts[%d].part_name", i)] = "invalid_characters"
			case utf8.RuneCountInString(parts[i].PartName) > maxNameRunes:
				fields[fmt.Sprintf("parts[%d].part_name", i)] = "too_long"
			}

			parts[i].PartCode = strings.TrimSpace(parts[i].PartCode)
			if parts[i].PartCode != "" {
				switch {
				case !isValidText(parts[i].PartCode, false):
					fields[fmt.Sprintf("parts[%d].part_code", i)] = "invalid_characters"
				case utf8.RuneCountInString(parts[i].PartCode) > maxPartCodeRunes:
					fields[fmt.Sprintf("parts[%d].part_code", i)] = "too_long"
				}
			}

			if parts[i].StockItemID != nil && *parts[i].StockItemID == uuid.Nil {
				fields[fmt.Sprintf("parts[%d].stock_item_id", i)] = "invalid"
			}

			if _, normQty, ok := parseQty(parts[i].PlannedQty); !ok {
				fields[fmt.Sprintf("parts[%d].planned_qty", i)] = "invalid"
			} else {
				parts[i].PlannedQty = normQty
			}

			parts[i].Unit = strings.TrimSpace(parts[i].Unit)
			if parts[i].Unit == "" {
				parts[i].Unit = "pcs"
			} else if !isValidText(parts[i].Unit, false) {
				fields[fmt.Sprintf("parts[%d].unit", i)] = "invalid_characters"
			} else if utf8.RuneCountInString(parts[i].Unit) > maxUnitRunes {
				fields[fmt.Sprintf("parts[%d].unit", i)] = "too_long"
			}

			costStr := strings.TrimSpace(parts[i].UnitCost)
			if costStr == "" {
				parts[i].UnitCost = "0.00"
			} else if _, normCost, ok := parseMoney(costStr); !ok {
				fields[fmt.Sprintf("parts[%d].unit_cost", i)] = "invalid"
			} else {
				parts[i].UnitCost = normCost
			}

			parts[i].Notes = strings.TrimSpace(parts[i].Notes)
			if parts[i].Notes != "" {
				switch {
				case !isValidText(parts[i].Notes, true):
					fields[fmt.Sprintf("parts[%d].notes", i)] = "invalid_characters"
				case utf8.RuneCountInString(parts[i].Notes) > maxNotesRunes:
					fields[fmt.Sprintf("parts[%d].notes", i)] = "too_long"
				}
			}
		}
	}

	if len(tools) > MaxPlanItems {
		fields["tools"] = "too_many"
	} else {
		for i := range tools {
			tools[i].ToolName = strings.TrimSpace(tools[i].ToolName)
			switch {
			case tools[i].ToolName == "":
				fields[fmt.Sprintf("tools[%d].tool_name", i)] = "required"
			case !isValidText(tools[i].ToolName, false):
				fields[fmt.Sprintf("tools[%d].tool_name", i)] = "invalid_characters"
			case utf8.RuneCountInString(tools[i].ToolName) > maxNameRunes:
				fields[fmt.Sprintf("tools[%d].tool_name", i)] = "too_long"
			}

			if tools[i].PlannedQty == 0 {
				tools[i].PlannedQty = 1
			}
			switch {
			case tools[i].PlannedQty < 1:
				fields[fmt.Sprintf("tools[%d].planned_qty", i)] = "invalid"
			case tools[i].PlannedQty > MaxToolQty:
				fields[fmt.Sprintf("tools[%d].planned_qty", i)] = "out_of_range"
			}

			tools[i].Notes = strings.TrimSpace(tools[i].Notes)
			if tools[i].Notes != "" {
				switch {
				case !isValidText(tools[i].Notes, true):
					fields[fmt.Sprintf("tools[%d].notes", i)] = "invalid_characters"
				case utf8.RuneCountInString(tools[i].Notes) > maxNotesRunes:
					fields[fmt.Sprintf("tools[%d].notes", i)] = "too_long"
				}
			}
		}
	}
}

func parseMoney(s string) (*big.Rat, string, bool) {
	s = strings.TrimSpace(s)
	if !moneyRE.MatchString(s) {
		return nil, "", false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() < 0 {
		return nil, "", false
	}
	return r, r.FloatString(2), true
}

func parseQty(s string) (*big.Rat, string, bool) {
	s = strings.TrimSpace(s)
	if !qtyRE.MatchString(s) {
		return nil, "", false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok || r.Sign() <= 0 {
		return nil, "", false
	}
	return r, r.FloatString(3), true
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
