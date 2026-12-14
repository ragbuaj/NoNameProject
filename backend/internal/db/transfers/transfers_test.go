package transfers

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func uuidPtr(id uuid.UUID) *uuid.UUID { return &id }

func validCreateInput() CreateInput {
	return CreateInput{
		ToSiteID:     uuid.New(),
		ToLocationID: uuid.New(),
		Reason:       "Relokasi aset ke cabang baru",
		Lines: []CreateLineInput{
			{AssetID: uuid.New(), Notes: "Unit lengkap"},
		},
	}
}

func TestStatusAndDirectionValid(t *testing.T) {
	for _, s := range []Status{
		StatusDraft, StatusDiajukan, StatusDisetujui,
		StatusDalamPerjalanan, StatusDiterima, StatusDitolak, StatusDibatalkan,
	} {
		if !s.Valid() {
			t.Errorf("Status(%q).Valid() = false, want true", s)
		}
	}
	if Status("UNKNOWN").Valid() {
		t.Error("Status(UNKNOWN).Valid() = true, want false")
	}

	if !DirectionIncoming.Valid() || !DirectionOutgoing.Valid() {
		t.Error("expected incoming/outgoing directions to be valid")
	}
	if Direction("sideways").Valid() {
		t.Error("Direction(sideways).Valid() = true, want false")
	}
}

func TestCreateInputValidate(t *testing.T) {
	t.Run("valid input", func(t *testing.T) {
		in := validCreateInput()
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("missing required fields", func(t *testing.T) {
		in := CreateInput{}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v, want *ValidationError", err)
		}
		for _, k := range []string{"to_site_id", "to_location_id", "reason", "lines"} {
			if ve.Fields[k] != "required" {
				t.Errorf("Fields[%q] = %q, want required", k, ve.Fields[k])
			}
		}
	})

	t.Run("duplicate asset_id rejected", func(t *testing.T) {
		id := uuid.New()
		in := validCreateInput()
		in.Lines = []CreateLineInput{
			{AssetID: id},
			{AssetID: id},
		}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["lines[1].asset_id"] != "duplicate" {
			t.Fatalf("err = %v, want duplicate lines[1].asset_id", err)
		}
	})

	t.Run("too many lines rejected", func(t *testing.T) {
		in := validCreateInput()
		in.Lines = make([]CreateLineInput, MaxLines+1)
		for i := range in.Lines {
			in.Lines[i] = CreateLineInput{AssetID: uuid.New()}
		}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["lines"] != "too_many" {
			t.Fatalf("err = %v, want lines=too_many", err)
		}
	})

	t.Run("reason too long and control chars rejected", func(t *testing.T) {
		in := validCreateInput()
		in.Reason = strings.Repeat("a", maxReasonRunes+1)
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		in.Reason = "bad\x00reason"
		if err := in.Validate(); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})
}

func TestShipInputValidate(t *testing.T) {
	t.Run("valid input", func(t *testing.T) {
		in := ShipInput{
			Version:     1,
			ShippingRef: "SJ-2026-001",
			LineConditions: []ShipLineCondition{
				{AssetID: uuid.New(), ShippedConditionID: uuidPtr(uuid.New())},
			},
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("invalid version and duplicate asset", func(t *testing.T) {
		id := uuid.New()
		in := ShipInput{
			Version: 0,
			LineConditions: []ShipLineCondition{
				{AssetID: id},
				{AssetID: id},
			},
		}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v, want *ValidationError", err)
		}
		if ve.Fields["version"] != "invalid" || ve.Fields["line_conditions[1].asset_id"] != "duplicate" {
			t.Fatalf("unexpected fields: %v", ve.Fields)
		}
	})
}

func TestReceiveInputValidate(t *testing.T) {
	t.Run("valid input", func(t *testing.T) {
		in := ReceiveInput{
			Version:       2,
			HandoverNotes: "Diterima dalam kondisi baik",
			LineConditions: []ReceiveLineCondition{
				{AssetID: uuid.New(), ReceivedConditionID: uuidPtr(uuid.New()), Notes: "OK"},
			},
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("invalid version and nil condition uuid", func(t *testing.T) {
		zero := uuid.Nil
		in := ReceiveInput{
			Version: 0,
			LineConditions: []ReceiveLineCondition{
				{AssetID: uuid.New(), ReceivedConditionID: &zero},
			},
		}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v, want *ValidationError", err)
		}
		if ve.Fields["version"] != "invalid" || ve.Fields["line_conditions[0].received_condition_id"] != "invalid" {
			t.Fatalf("unexpected fields: %v", ve.Fields)
		}
	})
}

func TestMapPGError(t *testing.T) {
	t.Run("different sites check maps to ErrSameSite", func(t *testing.T) {
		err := mapPGError(&pgconn.PgError{Code: "23514", ConstraintName: "transfers_different_sites_check"}, "create")
		if !errors.Is(err, ErrSameSite) {
			t.Fatalf("err = %v, want ErrSameSite", err)
		}
	})

	t.Run("lock timeout maps to ErrBusy", func(t *testing.T) {
		err := mapPGError(&pgconn.PgError{Code: "55P03"}, "receive")
		if !errors.Is(err, ErrBusy) {
			t.Fatalf("err = %v, want ErrBusy", err)
		}
	})

	t.Run("fk violation maps to field ValidationError", func(t *testing.T) {
		err := mapPGError(&pgconn.PgError{Code: "23503", ConstraintName: "transfers_to_location_fk"}, "create")
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["to_location_id"] != "not_found" {
			t.Fatalf("err = %v, want to_location_id=not_found", err)
		}
	})
}
