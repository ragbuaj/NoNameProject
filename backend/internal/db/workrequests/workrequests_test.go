package workrequests

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

func TestCreateInputValidate(t *testing.T) {
	validAsset := uuid.New()

	t.Run("defaults urgency to MEDIUM and trims fields", func(t *testing.T) {
		in := CreateInput{
			AssetID:     validAsset,
			Title:       "  Pompa bocor  ",
			Description: "  Oli menetes di seal utama\nPerlu pengecekan  ",
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("Validate() = %v, want nil", err)
		}
		if in.Urgency != UrgencyMedium {
			t.Errorf("Urgency = %q, want %q", in.Urgency, UrgencyMedium)
		}
		if in.Title != "Pompa bocor" {
			t.Errorf("Title = %q", in.Title)
		}
		if in.Description != "Oli menetes di seal utama\nPerlu pengecekan" {
			t.Errorf("Description = %q", in.Description)
		}
	})

	t.Run("rejects missing asset_id and empty title", func(t *testing.T) {
		in := CreateInput{Title: "   ", Urgency: Urgency("INVALID")}
		err := in.Validate()
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *ValidationError")
		}
		for _, field := range []string{"asset_id", "title", "urgency"} {
			if _, ok := ve.Fields[field]; !ok {
				t.Errorf("missing field error for %q in %v", field, ve.Fields)
			}
		}
	})

	t.Run("rejects control chars, invalid UTF-8, and overlong text", func(t *testing.T) {
		cases := []struct {
			name  string
			in    CreateInput
			field string
		}{
			{
				name:  "nul in title",
				in:    CreateInput{AssetID: validAsset, Title: "bad\x00title"},
				field: "title",
			},
			{
				name:  "newline in title",
				in:    CreateInput{AssetID: validAsset, Title: "line1\nline2"},
				field: "title",
			},
			{
				name:  "invalid utf8 in title",
				in:    CreateInput{AssetID: validAsset, Title: string([]byte{0xff, 0xfe})},
				field: "title",
			},
			{
				name:  "title too long",
				in:    CreateInput{AssetID: validAsset, Title: strings.Repeat("a", maxTitleRunes+1)},
				field: "title",
			},
			{
				name:  "nul in description",
				in:    CreateInput{AssetID: validAsset, Title: "ok", Description: "a\x00b"},
				field: "description",
			},
			{
				name:  "description too long",
				in:    CreateInput{AssetID: validAsset, Title: "ok", Description: strings.Repeat("x", maxDescriptionRunes+1)},
				field: "description",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.in.Validate()
				var ve *ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("err = %v, want *ValidationError", err)
				}
				if _, ok := ve.Fields[tc.field]; !ok {
					t.Errorf("expected error on field %q, got %v", tc.field, ve.Fields)
				}
			})
		}
	})
}

func TestValidateNoteAndRejectionReason(t *testing.T) {
	if got, err := ValidateNote("  cek segera\nshift pagi  "); err != nil || got != "cek segera\nshift pagi" {
		t.Fatalf("ValidateNote valid = (%q, %v)", got, err)
	}
	if _, err := ValidateNote(strings.Repeat("a", maxNoteRunes+1)); !errors.Is(err, ErrValidation) {
		t.Fatalf("ValidateNote too long = %v, want ErrValidation", err)
	} else {
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["note"] != "too_long" {
			t.Errorf("ValidateNote too long fields = %v, want note=too_long", ve)
		}
	}
	if _, err := ValidateNote("bad\x00note"); !errors.Is(err, ErrValidation) {
		t.Fatalf("ValidateNote nul = %v, want ErrValidation", err)
	} else {
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["note"] != "invalid_characters" {
			t.Errorf("ValidateNote nul fields = %v, want note=invalid_characters", ve)
		}
	}

	if _, err := ValidateRejectionReason("   "); !errors.Is(err, ErrReasonRequired) {
		t.Fatalf("ValidateRejectionReason blank = %v, want ErrReasonRequired", err)
	}
	if _, err := ValidateRejectionReason("bad\x07bell"); !errors.Is(err, ErrValidation) {
		t.Fatalf("ValidateRejectionReason control = %v, want ErrValidation", err)
	} else {
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields["reason"] != "invalid_characters" {
			t.Errorf("ValidateRejectionReason control fields = %v, want reason=invalid_characters", ve)
		}
	}
	if got, err := ValidateRejectionReason("  Duplikat laporan  "); err != nil || got != "Duplikat laporan" {
		t.Fatalf("ValidateRejectionReason valid = (%q, %v)", got, err)
	}
}

func TestValidatePhotoInput(t *testing.T) {
	name, err := ValidatePhotoInput("  foto-1.jpg  ", "image/jpeg", 1024)
	if err != nil || name != "foto-1.jpg" {
		t.Fatalf("valid photo = (%q, %v)", name, err)
	}

	_, err = ValidatePhotoInput("", "application/pdf", MaxPhotoBytes+1)
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want *ValidationError", err)
	}
	for _, field := range []string{"file_name", "content_type", "size"} {
		if _, ok := ve.Fields[field]; !ok {
			t.Errorf("expected field error %q in %v", field, ve.Fields)
		}
	}
}

func TestGenerateRequestNo(t *testing.T) {
	re := regexp.MustCompile(`^WR-20261213-[0-9A-F]{8}$`)
	ts := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	got, err := generateRequestNo(ts)
	if err != nil {
		t.Fatalf("generateRequestNo: %v", err)
	}
	if !re.MatchString(got) {
		t.Fatalf("request_no = %q, want match %s", got, re)
	}
}

func TestMapPGError(t *testing.T) {
	if err := mapPGError(db.ErrNoRows, "get"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ErrNoRows -> %v, want ErrNotFound", err)
	}
	if err := mapPGError(&pgconn.PgError{Code: "55P03"}, "lock"); !errors.Is(err, ErrBusy) {
		t.Errorf("55P03 -> %v, want ErrBusy", err)
	}
	if err := mapPGError(&pgconn.PgError{Code: "40P01"}, "lock"); !errors.Is(err, ErrBusy) {
		t.Errorf("40P01 -> %v, want ErrBusy", err)
	}
	if err := mapPGError(&pgconn.PgError{Code: "23514", ConstraintName: "work_requests_rejection_reason_check"}, "reject"); !errors.Is(err, ErrReasonRequired) {
		t.Errorf("rejection check -> %v, want ErrReasonRequired", err)
	}
	if err := mapPGError(&pgconn.PgError{Code: "23503", ConstraintName: "work_requests_asset_fk"}, "create"); !errors.Is(err, ErrValidation) {
		t.Errorf("asset fk -> %v, want ErrValidation", err)
	}
}

func TestVisibilitySQL(t *testing.T) {
	actor := uuid.New()
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return "$1"
	}

	got := visibilitySQL(authz.Scoped{}, true, actor, arg)
	if got != "(FALSE OR r.reported_by = $1)" {
		t.Errorf("visibilitySQL(empty, true) = %q", got)
	}
	if len(args) != 1 || args[0] != actor {
		t.Errorf("args = %v, want [%s]", args, actor)
	}

	args = nil
	got = visibilitySQL(authz.Scoped{}, false, actor, arg)
	if got != "(FALSE)" {
		t.Errorf("visibilitySQL(empty, false) = %q", got)
	}
}
