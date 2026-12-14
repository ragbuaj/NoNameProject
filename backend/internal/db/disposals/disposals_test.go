package disposals

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func strPtr(s string) *string { return &s }

func validCreateInput() CreateInput {
	return CreateInput{
		AssetID:         uuid.New(),
		Method:          MethodScrapped,
		ComponentAction: ComponentDisposeWithParent,
		Reason:          "Unit rusak berat dan tidak ekonomis untuk diperbaiki",
		ProceedsAmount:  strPtr("1500000.00"),
		RecipientName:   "CV Besi Tua Sejahtera",
		DisposalDate:    strPtr("2026-12-15"),
	}
}

func TestEnumsValid(t *testing.T) {
	for _, m := range []Method{MethodSold, MethodDonated, MethodScrapped} {
		if !m.Valid() {
			t.Errorf("Method(%q).Valid() = false, want true", m)
		}
	}
	if Method("LOST").Valid() {
		t.Error("Method(LOST).Valid() = true, want false")
	}

	for _, a := range []ComponentAction{ComponentDisposeWithParent, ComponentDetachIdle} {
		if !a.Valid() {
			t.Errorf("ComponentAction(%q).Valid() = false, want true", a)
		}
	}
	if ComponentAction("KEEP").Valid() {
		t.Error("ComponentAction(KEEP).Valid() = true, want false")
	}

	for _, s := range []Status{StatusDraft, StatusDiajukan, StatusDisetujui, StatusDitolak, StatusDibatalkan} {
		if !s.Valid() {
			t.Errorf("Status(%q).Valid() = false, want true", s)
		}
	}
	if Status("UNKNOWN").Valid() {
		t.Error("Status(UNKNOWN).Valid() = true, want false")
	}
}

func TestCreateInputValidate(t *testing.T) {
	t.Run("valid input", func(t *testing.T) {
		in := validCreateInput()
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("defaults component_action and trims blank optionals", func(t *testing.T) {
		in := CreateInput{
			AssetID:        uuid.New(),
			Method:         MethodDonated,
			Reason:         "  Hibah ke sekolah vokasi  ",
			ProceedsAmount: strPtr("   "),
			RecipientName:  "  SMK Negeri 1  ",
			DisposalDate:   strPtr("  "),
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if in.ComponentAction != ComponentDisposeWithParent {
			t.Errorf("ComponentAction = %q, want %q", in.ComponentAction, ComponentDisposeWithParent)
		}
		if in.Reason != "Hibah ke sekolah vokasi" {
			t.Errorf("Reason = %q, want trimmed", in.Reason)
		}
		if in.RecipientName != "SMK Negeri 1" {
			t.Errorf("RecipientName = %q, want trimmed", in.RecipientName)
		}
		if in.ProceedsAmount != nil {
			t.Errorf("ProceedsAmount = %v, want nil", in.ProceedsAmount)
		}
		if in.DisposalDate != nil {
			t.Errorf("DisposalDate = %v, want nil", in.DisposalDate)
		}
	})

	t.Run("missing required fields", func(t *testing.T) {
		in := CreateInput{}
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v, want *ValidationError", err)
		}
		for _, k := range []string{"asset_id", "method", "reason"} {
			if ve.Fields[k] != "required" {
				t.Errorf("Fields[%q] = %q, want required", k, ve.Fields[k])
			}
		}
	})

	t.Run("invalid method and component_action", func(t *testing.T) {
		in := validCreateInput()
		in.Method = Method("INVALID")
		in.ComponentAction = ComponentAction("INVALID")
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v, want *ValidationError", err)
		}
		if ve.Fields["method"] != "invalid" || ve.Fields["component_action"] != "invalid" {
			t.Fatalf("unexpected fields: %v", ve.Fields)
		}
	})

	t.Run("invalid proceeds_amount and disposal_date", func(t *testing.T) {
		in := validCreateInput()
		in.ProceedsAmount = strPtr("-100.00")
		in.DisposalDate = strPtr("15-12-2026")
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v, want *ValidationError", err)
		}
		if ve.Fields["proceeds_amount"] != "invalid_format" {
			t.Errorf("proceeds_amount = %q, want invalid_format", ve.Fields["proceeds_amount"])
		}
		if ve.Fields["disposal_date"] != "invalid_format" {
			t.Errorf("disposal_date = %q, want invalid_format", ve.Fields["disposal_date"])
		}
	})

	t.Run("reason and recipient_name length and control chars", func(t *testing.T) {
		in := validCreateInput()
		in.Reason = strings.Repeat("a", maxReasonRunes+1)
		in.RecipientName = strings.Repeat("b", maxRecipientRunes+1)
		err := in.Validate()
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v, want *ValidationError", err)
		}
		if ve.Fields["reason"] != "too_long" || ve.Fields["recipient_name"] != "too_long" {
			t.Fatalf("unexpected fields: %v", ve.Fields)
		}

		in = validCreateInput()
		in.Reason = "bad\x00reason"
		in.RecipientName = "line1\nline2"
		err = in.Validate()
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v, want *ValidationError", err)
		}
		if ve.Fields["reason"] != "invalid_characters" || ve.Fields["recipient_name"] != "invalid_characters" {
			t.Fatalf("unexpected fields: %v", ve.Fields)
		}
	})
}

func TestMapPGError(t *testing.T) {
	t.Run("lock timeout maps to ErrBusy", func(t *testing.T) {
		err := mapPGError(&pgconn.PgError{Code: "55P03"}, "create")
		if !errors.Is(err, ErrBusy) {
			t.Fatalf("err = %v, want ErrBusy", err)
		}
	})

	t.Run("fk violation maps to field ValidationError", func(t *testing.T) {
		err := mapPGError(&pgconn.PgError{Code: "23503", ConstraintName: "disposals_asset_fk"}, "create")
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["asset_id"] != "not_found" {
			t.Fatalf("err = %v, want asset_id=not_found", err)
		}
	})

	t.Run("check violation maps to ErrValidation", func(t *testing.T) {
		err := mapPGError(&pgconn.PgError{Code: "23514", ConstraintName: "disposals_method_check"}, "create")
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})
}
