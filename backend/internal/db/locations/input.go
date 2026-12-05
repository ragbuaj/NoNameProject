package locations

import (
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
)

// Location types (spec 3.1). A warehouse is a location, not a separate
// master (ADR-0014).
const (
	TypeBuilding  = "GEDUNG"
	TypeFloor     = "LANTAI"
	TypeRoom      = "RUANGAN"
	TypeArea      = "AREA"
	TypeWarehouse = "GUDANG"
)

var types = []string{TypeBuilding, TypeFloor, TypeRoom, TypeArea, TypeWarehouse}

// Input is what a client may set on a location. The site is fixed at
// creation and passed separately.
type Input struct {
	ParentLocationID *uuid.UUID
	Type             string
	Code             string
	Name             string
	IsActive         bool
}

// Normalize trims the text fields.
func (in Input) Normalize() Input {
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	return in
}

// Validate reports every invalid field after Normalize. Code and name follow
// the same rules as the rest of the organization master data.
func (in Input) Validate() organization.FieldErrors {
	errs := organization.CompanyInput{Code: in.Code, Name: in.Name}.Validate()
	if !slices.Contains(types, in.Type) {
		errs["type"] = "invalid"
	}
	if in.ParentLocationID != nil && *in.ParentLocationID == uuid.Nil {
		errs["parent_location_id"] = "invalid"
	}
	return errs
}
