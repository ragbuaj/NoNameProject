package pm_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/db/pm"
)

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func int32Ptr(v int32) *int32                    { return &v }
func unitPtr(u pm.IntervalUnit) *pm.IntervalUnit { return &u }
func strPtr(s string) *string                    { return &s }
func timePtr(t time.Time) *time.Time             { return &t }
func uuidPtr(id uuid.UUID) *uuid.UUID            { return &id }

func TestAdvanceDate(t *testing.T) {
	tests := []struct {
		name  string
		base  time.Time
		unit  pm.IntervalUnit
		value int32
		want  time.Time
	}{
		{
			name:  "add days across month boundary",
			base:  date(2025, time.January, 25),
			unit:  pm.UnitDay,
			value: 10,
			want:  date(2025, time.February, 4),
		},
		{
			name:  "jan 31 plus 1 month non-leap year clamps to feb 28",
			base:  date(2025, time.January, 31),
			unit:  pm.UnitMonth,
			value: 1,
			want:  date(2025, time.February, 28),
		},
		{
			name:  "jan 31 plus 1 month leap year clamps to feb 29",
			base:  date(2024, time.January, 31),
			unit:  pm.UnitMonth,
			value: 1,
			want:  date(2024, time.February, 29),
		},
		{
			name:  "jan 31 plus 2 months stays mar 31",
			base:  date(2025, time.January, 31),
			unit:  pm.UnitMonth,
			value: 2,
			want:  date(2025, time.March, 31),
		},
		{
			name:  "mar 31 plus 1 month clamps to apr 30",
			base:  date(2025, time.March, 31),
			unit:  pm.UnitMonth,
			value: 1,
			want:  date(2025, time.April, 30),
		},
		{
			name:  "dec 15 plus 3 months crosses year boundary",
			base:  date(2025, time.December, 15),
			unit:  pm.UnitMonth,
			value: 3,
			want:  date(2026, time.March, 15),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := pm.AdvanceDate(tc.base, tc.unit, tc.value)
			if !got.Equal(tc.want) {
				t.Fatalf("AdvanceDate(%s, %s, %d) = %s, want %s",
					tc.base.Format(time.DateOnly), tc.unit, tc.value,
					got.Format(time.DateOnly), tc.want.Format(time.DateOnly))
			}
		})
	}
}

func TestProjectFixedOccurrences(t *testing.T) {
	t.Run("weekly across january", func(t *testing.T) {
		got := pm.ProjectFixedOccurrences(
			date(2026, time.January, 1),
			date(2026, time.January, 1),
			pm.UnitDay, 7,
			date(2026, time.January, 1),
			date(2026, time.January, 31),
		)
		want := []time.Time{
			date(2026, time.January, 1),
			date(2026, time.January, 8),
			date(2026, time.January, 15),
			date(2026, time.January, 22),
			date(2026, time.January, 29),
		}
		if len(got) != len(want) {
			t.Fatalf("got %d dates (%v), want %d (%v)", len(got), got, len(want), want)
		}
		for i := range want {
			if !got[i].Equal(want[i]) {
				t.Fatalf("date[%d] = %s, want %s", i, got[i].Format(time.DateOnly), want[i].Format(time.DateOnly))
			}
		}
	})

	t.Run("monthly jan 31 anchor preserves month-end day", func(t *testing.T) {
		got := pm.ProjectFixedOccurrences(
			date(2025, time.January, 31),
			date(2025, time.February, 28),
			pm.UnitMonth, 1,
			date(2025, time.February, 1),
			date(2025, time.April, 30),
		)
		want := []time.Time{
			date(2025, time.February, 28),
			date(2025, time.March, 31),
			date(2025, time.April, 30),
		}
		if len(got) != len(want) {
			t.Fatalf("got %d dates (%v), want %d (%v)", len(got), got, len(want), want)
		}
		for i := range want {
			if !got[i].Equal(want[i]) {
				t.Fatalf("date[%d] = %s, want %s", i, got[i].Format(time.DateOnly), want[i].Format(time.DateOnly))
			}
		}
	})

	t.Run("fast forwards when nextDue is before window", func(t *testing.T) {
		got := pm.ProjectFixedOccurrences(
			date(2025, time.January, 1),
			date(2025, time.January, 1),
			pm.UnitDay, 10,
			date(2026, time.March, 1),
			date(2026, time.March, 31),
		)
		if len(got) != 3 {
			t.Fatalf("expected 3 occurrences in March 2026, got %d: %v", len(got), got)
		}
		for _, d := range got {
			if d.Before(date(2026, time.March, 1)) || d.After(date(2026, time.March, 31)) {
				t.Fatalf("date %s outside window", d.Format(time.DateOnly))
			}
		}
	})

	t.Run("caps at 100 occurrences", func(t *testing.T) {
		got := pm.ProjectFixedOccurrences(
			date(2026, time.January, 1),
			date(2026, time.January, 1),
			pm.UnitDay, 1,
			date(2026, time.January, 1),
			date(2026, time.December, 31),
		)
		if len(got) != 100 {
			t.Fatalf("expected cap of 100 occurrences, got %d", len(got))
		}
	})

	t.Run("empty when nextDue after window or to before from", func(t *testing.T) {
		if got := pm.ProjectFixedOccurrences(
			date(2026, time.May, 1),
			date(2026, time.May, 1),
			pm.UnitDay, 7,
			date(2026, time.January, 1),
			date(2026, time.January, 31),
		); len(got) != 0 {
			t.Fatalf("expected empty, got %v", got)
		}
		if got := pm.ProjectFixedOccurrences(
			date(2026, time.January, 1),
			date(2026, time.January, 1),
			pm.UnitDay, 7,
			date(2026, time.February, 1),
			date(2026, time.January, 1),
		); len(got) != 0 {
			t.Fatalf("expected empty when to < from, got %v", got)
		}
	})
}

func TestCreateInputValidate(t *testing.T) {
	assetID := uuid.New()
	catID := uuid.New()
	tmplID := uuid.New()
	meterID := uuid.New()

	t.Run("valid asset time fixed applies defaults", func(t *testing.T) {
		in := pm.CreateInput{
			Code:          " PM-001 ",
			Name:          " Servis Bulanan ",
			TargetType:    pm.TargetAsset,
			AssetID:       uuidPtr(assetID),
			JobTemplateID: tmplID,
			TriggerType:   pm.TriggerTimeFixed,
			IntervalValue: int32Ptr(1),
			IntervalUnit:  unitPtr(pm.UnitMonth),
			AnchorDate:    timePtr(time.Date(2026, time.March, 15, 14, 30, 0, 0, time.FixedZone("WIB", 7*3600))),
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error: %v", err)
		}
		if in.Code != "PM-001" || in.Name != "Servis Bulanan" {
			t.Fatalf("expected trimmed code/name, got %q / %q", in.Code, in.Name)
		}
		if in.Priority != pm.PriorityMedium {
			t.Fatalf("Priority = %q, want MEDIUM", in.Priority)
		}
		if in.LeadDays == nil || *in.LeadDays != pm.DefaultLeadDays {
			t.Fatalf("LeadDays = %v, want %d", in.LeadDays, pm.DefaultLeadDays)
		}
		if !in.AnchorDate.Equal(date(2026, time.March, 15)) {
			t.Fatalf("AnchorDate = %v, want 2026-03-15 UTC", in.AnchorDate)
		}
	})

	t.Run("valid asset meter normalizes decimals", func(t *testing.T) {
		in := pm.CreateInput{
			Code:          "PM-MTR-01",
			Name:          "Servis 500 Jam",
			TargetType:    pm.TargetAsset,
			AssetID:       uuidPtr(assetID),
			JobTemplateID: tmplID,
			TriggerType:   pm.TriggerMeter,
			MeterID:       uuidPtr(meterID),
			MeterInterval: strPtr("500"),
			MeterLead:     "25.5",
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error: %v", err)
		}
		if *in.MeterInterval != "500.00" || in.MeterLead != "25.50" {
			t.Fatalf("got interval=%q lead=%q, want 500.00 / 25.50", *in.MeterInterval, in.MeterLead)
		}
	})

	t.Run("valid category meter requires name and unit", func(t *testing.T) {
		in := pm.CreateInput{
			Code:          "PM-CAT-MTR",
			Name:          "Servis Genset 250 Jam",
			TargetType:    pm.TargetCategory,
			CategoryID:    uuidPtr(catID),
			JobTemplateID: tmplID,
			TriggerType:   pm.TriggerMeter,
			MeterName:     "Jam Operasi",
			MeterUnit:     "jam",
			MeterInterval: strPtr("250"),
		}
		if err := in.Validate(); err != nil {
			t.Fatalf("Validate() unexpected error: %v", err)
		}
	})

	t.Run("rejects mismatched target and trigger fields", func(t *testing.T) {
		in := pm.CreateInput{
			Code:          "",
			Name:          "",
			TargetType:    pm.TargetAsset,
			CategoryID:    uuidPtr(catID),
			TriggerType:   pm.TriggerTimeFixed,
			LeadDays:      int32Ptr(400),
			MeterID:       uuidPtr(meterID),
			MeterInterval: strPtr("100"),
		}
		err := in.Validate()
		if !errors.Is(err, pm.ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
		var ve *pm.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *ValidationError, got %T", err)
		}
		for _, field := range []string{
			"code", "name", "asset_id", "category_id", "job_template_id",
			"interval_value", "interval_unit", "anchor_date",
			"lead_days", "meter_id", "meter_interval",
		} {
			if _, ok := ve.Fields[field]; !ok {
				t.Errorf("expected validation error for %q, got fields: %v", field, ve.Fields)
			}
		}
	})

	t.Run("rejects meter trigger with time fields or zero interval", func(t *testing.T) {
		in := pm.CreateInput{
			Code:          "PM-BAD-MTR",
			Name:          "Bad Meter",
			TargetType:    pm.TargetCategory,
			CategoryID:    uuidPtr(catID),
			JobTemplateID: tmplID,
			TriggerType:   pm.TriggerMeter,
			IntervalValue: int32Ptr(30),
			IntervalUnit:  unitPtr(pm.UnitDay),
			AnchorDate:    timePtr(date(2026, time.January, 1)),
			MeterID:       uuidPtr(meterID),
			MeterInterval: strPtr("0"),
			MeterLead:     "-5",
		}
		err := in.Validate()
		var ve *pm.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("expected *ValidationError, got %v", err)
		}
		for _, field := range []string{
			"interval_value", "interval_unit", "anchor_date",
			"meter_id", "meter_name", "meter_unit", "meter_interval", "meter_lead",
		} {
			if _, ok := ve.Fields[field]; !ok {
				t.Errorf("expected validation error for %q, got fields: %v", field, ve.Fields)
			}
		}
	})
}
