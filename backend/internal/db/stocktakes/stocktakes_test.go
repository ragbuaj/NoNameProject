package stocktakes_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/db/stocktakes"
)

func TestExtractAssetLookup(t *testing.T) {
	id := uuid.MustParse("01960000-1111-7222-8333-444444444444")

	cases := []struct {
		name     string
		raw      string
		wantID   *uuid.UUID
		wantCode string
	}{
		{
			name:     "empty",
			raw:      "   ",
			wantID:   nil,
			wantCode: "",
		},
		{
			name:     "raw uuid",
			raw:      "  " + id.String() + "  ",
			wantID:   &id,
			wantCode: "",
		},
		{
			name:     "qr label assets url",
			raw:      "https://app.test/assets/" + id.String(),
			wantID:   &id,
			wantCode: "",
		},
		{
			name:     "qr label assets url with query and trailing slash",
			raw:      "https://app.test/assets/" + id.String() + "/?src=qr#top",
			wantID:   &id,
			wantCode: "",
		},
		{
			name:     "indonesian aset url",
			raw:      "https://app.test/aset/" + id.String(),
			wantID:   &id,
			wantCode: "",
		},
		{
			name:     "relative path",
			raw:      "/assets/" + id.String(),
			wantID:   &id,
			wantCode: "",
		},
		{
			name:     "manual asset code",
			raw:      "  GS-001  ",
			wantID:   nil,
			wantCode: "GS-001",
		},
		{
			name:     "non-uuid after assets falls back to code",
			raw:      "https://app.test/assets/not-a-uuid",
			wantID:   nil,
			wantCode: "https://app.test/assets/not-a-uuid",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotID, gotCode := stocktakes.ExtractAssetLookup(tc.raw)
			if tc.wantID == nil && gotID != nil {
				t.Fatalf("gotID = %v, want nil", gotID)
			}
			if tc.wantID != nil {
				if gotID == nil || *gotID != *tc.wantID {
					t.Fatalf("gotID = %v, want %v", gotID, tc.wantID)
				}
			}
			if gotCode != tc.wantCode {
				t.Fatalf("gotCode = %q, want %q", gotCode, tc.wantCode)
			}
		})
	}
}

func TestCreateInputValidate(t *testing.T) {
	siteID := uuid.New()
	u1 := uuid.New()
	u2 := uuid.New()

	t.Run("valid with deduped assignees", func(t *testing.T) {
		nilUUID := uuid.Nil
		in := stocktakes.CreateInput{
			Title:           "  Opname Q4 2026  ",
			SiteID:          siteID,
			LocationID:      &nilUUID,
			PeriodStart:     "2026-12-01",
			PeriodEnd:       "2026-12-15",
			Notes:           "  Cek seluruh gedung\nShift pagi  ",
			AssigneeUserIDs: []uuid.UUID{u1, u2, u1},
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error: %v", err)
		}
		if in.Title != "Opname Q4 2026" {
			t.Fatalf("Title = %q, want trimmed", in.Title)
		}
		if in.LocationID != nil {
			t.Fatalf("LocationID = %v, want nil for uuid.Nil", in.LocationID)
		}
		if len(in.AssigneeUserIDs) != 2 {
			t.Fatalf("AssigneeUserIDs len = %d, want 2", len(in.AssigneeUserIDs))
		}
	})

	t.Run("missing required fields and invalid range", func(t *testing.T) {
		in := stocktakes.CreateInput{
			Title:           "   ",
			PeriodStart:     "2026-12-20",
			PeriodEnd:       "2026-12-10",
			AssigneeUserIDs: []uuid.UUID{uuid.Nil},
		}
		err := in.Validate()
		if !errors.Is(err, stocktakes.ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		var ve *stocktakes.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err does not unwrap to *ValidationError")
		}
		for _, field := range []string{"title", "site_id", "period_end", "assignee_user_ids"} {
			if _, ok := ve.Fields[field]; !ok {
				t.Errorf("expected field error %q, got %v", field, ve.Fields)
			}
		}
		if ve.Fields["period_end"] != "before_period_start" {
			t.Errorf("period_end = %q, want before_period_start", ve.Fields["period_end"])
		}
	})

	t.Run("title too long", func(t *testing.T) {
		in := stocktakes.CreateInput{
			Title:       strings.Repeat("a", 201),
			SiteID:      siteID,
			PeriodStart: "2026-12-01",
			PeriodEnd:   "2026-12-01",
		}
		err := in.Validate()
		var ve *stocktakes.ValidationError
		if !errors.As(err, &ve) || ve.Fields["title"] != "too_long" {
			t.Fatalf("err = %v, want title=too_long", err)
		}
	})
}

func TestBatchCountsInputValidate(t *testing.T) {
	now := time.Now().UTC()

	t.Run("valid defaults scan method to QR", func(t *testing.T) {
		in := stocktakes.BatchCountsInput{
			Items: []stocktakes.BatchCountItemInput{
				{
					IdempotencyKey: "  key-1  ",
					ScannedCode:    "  GS-001  ",
					ScannedAt:      now,
					Notes:          "  Kondisi baik  ",
				},
			},
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error: %v", err)
		}
		if in.Items[0].ScanMethod != stocktakes.ScanMethodQR {
			t.Fatalf("ScanMethod = %q, want QR", in.Items[0].ScanMethod)
		}
		if in.Items[0].IdempotencyKey != "key-1" || in.Items[0].ScannedCode != "GS-001" {
			t.Fatalf("unexpected trimming: %+v", in.Items[0])
		}
	})

	t.Run("empty items", func(t *testing.T) {
		in := stocktakes.BatchCountsInput{}
		err := in.Validate()
		var ve *stocktakes.ValidationError
		if !errors.As(err, &ve) || ve.Fields["items"] != "required" {
			t.Fatalf("err = %v, want items=required", err)
		}
	})

	t.Run("too many items", func(t *testing.T) {
		items := make([]stocktakes.BatchCountItemInput, stocktakes.MaxBatchSize+1)
		for i := range items {
			items[i] = stocktakes.BatchCountItemInput{
				IdempotencyKey: uuid.NewString(),
				ScannedCode:    "GS-001",
				ScannedAt:      now,
			}
		}
		in := stocktakes.BatchCountsInput{Items: items}
		err := in.Validate()
		var ve *stocktakes.ValidationError
		if !errors.As(err, &ve) || ve.Fields["items"] != "too_many" {
			t.Fatalf("err = %v, want items=too_many", err)
		}
	})

	t.Run("invalid item fields", func(t *testing.T) {
		in := stocktakes.BatchCountsInput{
			Items: []stocktakes.BatchCountItemInput{
				{
					IdempotencyKey: "",
					ScannedCode:    "",
					ScanMethod:     "BARCODE",
				},
			},
		}
		err := in.Validate()
		var ve *stocktakes.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v, want ValidationError", err)
		}
		for _, field := range []string{
			"items[0].idempotency_key",
			"items[0].scanned_code",
			"items[0].scan_method",
			"items[0].scanned_at",
		} {
			if _, ok := ve.Fields[field]; !ok {
				t.Errorf("expected field error %q, got %v", field, ve.Fields)
			}
		}
	})
}
