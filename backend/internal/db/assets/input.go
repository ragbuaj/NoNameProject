package assets

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Life-cycle statuses of an asset (spec 3.6).
const (
	StatusOrdered    = "DIPESAN"
	StatusActive     = "AKTIF"
	StatusRepair     = "DALAM_PERBAIKAN"
	StatusIdle       = "IDLE"
	StatusLoaned     = "DIPINJAM"
	StatusLost       = "HILANG"
	StatusWrittenOff = "DIHAPUSKAN"
)

const maxNameLen = 200

// reserved reports whether s is one of the statuses a flow owns: work
// orders (DALAM_PERBAIKAN), loans (DIPINJAM), stocktake (HILANG) and
// disposal (DIHAPUSKAN). A person sets only DIPESAN, AKTIF and IDLE by hand;
// those flows come with their own issues.
func reserved(s string) bool {
	switch s {
	case StatusRepair, StatusLoaned, StatusLost, StatusWrittenOff:
		return true
	}
	return false
}

// Same rule as the CHECK constraint assets_cost_check: a plain decimal with
// at most two decimals, no sign, no exponent.
var costPattern = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,2})?$`)

// Input is what a client may set on an asset. The category is fixed at
// creation, and the parent changes only through Install and Remove.
type Input struct {
	Name         string
	CategoryID   uuid.UUID  // create only
	ParentID     *uuid.UUID // create only
	LocationID   uuid.UUID
	DepartmentID uuid.UUID
	CustodianID  *uuid.UUID
	SupplierID   *uuid.UUID
	ServiceID    *uuid.UUID
	ConditionID  *uuid.UUID
	Status       string
	IsTool       bool
	// CostSet tells a cost that was sent from one left out: on update a
	// caller who may not see the cost sends nothing and keeps it.
	CostSet    bool
	Cost       *string // decimal, e.g. "1500000.50"; nil with CostSet clears it
	AcquiredAt *string // "YYYY-MM-DD"
	// CustomFields replaces the whole object (customfields.ValidateValues).
	CustomFields map[string]json.RawMessage
}

// Normalize collapses runs of spaces in the name, as the database check
// expects, and defaults the status.
func (in Input) Normalize() Input {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if in.Status == "" {
		in.Status = StatusActive
	}
	return in
}

// Validate reports every invalid field after Normalize, keyed by JSON field
// name. Empty means valid. Whether the referenced records exist is checked
// by the store.
func (in Input) Validate(creating bool) map[string]string {
	in = in.Normalize()
	errs := map[string]string{}
	switch {
	case in.Name == "":
		errs["name"] = "required"
	case !utf8.ValidString(in.Name) || strings.ContainsFunc(in.Name, invisible):
		errs["name"] = "invalid_characters"
	case utf8.RuneCountInString(in.Name) > maxNameLen:
		errs["name"] = "too_long"
	}
	if creating && in.CategoryID == uuid.Nil {
		errs["category_id"] = "required"
	}
	if in.LocationID == uuid.Nil {
		errs["location_id"] = "required"
	}
	if in.DepartmentID == uuid.Nil {
		errs["department_id"] = "required"
	}
	for field, id := range map[string]*uuid.UUID{
		"parent_asset_id": in.ParentID, "custodian_employee_id": in.CustodianID,
		"supplier_vendor_id": in.SupplierID, "service_vendor_id": in.ServiceID, "condition_id": in.ConditionID,
	} {
		if id != nil && *id == uuid.Nil {
			errs[field] = "invalid"
		}
	}
	if !validStatus(in.Status) {
		errs["status"] = "invalid"
	}
	if in.Cost != nil && !costPattern.MatchString(*in.Cost) {
		errs["acquisition_cost"] = "invalid_format"
	}
	if in.AcquiredAt != nil {
		if d, err := time.Parse(time.DateOnly, *in.AcquiredAt); err != nil || d.Format(time.DateOnly) != *in.AcquiredAt {
			errs["acquired_at"] = "invalid_format"
		}
	}
	return errs
}

func validStatus(s string) bool {
	switch s {
	case StatusOrdered, StatusActive, StatusRepair, StatusIdle, StatusLoaned, StatusLost, StatusWrittenOff:
		return true
	}
	return false
}

// invisible: control and format characters could make one name look like
// another.
func invisible(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }
