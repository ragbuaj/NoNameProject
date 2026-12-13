package tenantconfig

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

// DefaultConditionSeed describes one built-in asset condition (spec 3.6).
type DefaultConditionSeed struct {
	Code     string
	Name     string
	Severity int
}

// DefaultConditions are the starter asset conditions seeded for every tenant.
var DefaultConditions = []DefaultConditionSeed{
	{Code: "BAIK", Name: "Baik", Severity: 0},
	{Code: "RUSAK_RINGAN", Name: "Rusak ringan", Severity: 1},
	{Code: "RUSAK_BERAT", Name: "Rusak berat", Severity: 2},
}

// DefaultFailureSeed describes one starter symptom -> cause -> action branch.
type DefaultFailureSeed struct {
	SymptomCode string
	SymptomName string
	CauseCode   string
	CauseName   string
	ActionCode  string
	ActionName  string
}

// DefaultFailureCodes are the starter failure codes seeded during tenant
// onboarding so technicians can immediately file damage reports and work orders.
var DefaultFailureCodes = []DefaultFailureSeed{
	{
		SymptomCode: "MEKANIS", SymptomName: "Kerusakan mekanis",
		CauseCode: "AUS", CauseName: "Komponen aus",
		ActionCode: "GANTI_PART", ActionName: "Penggantian komponen",
	},
	{
		SymptomCode: "LISTRIK", SymptomName: "Gangguan kelistrikan",
		CauseCode: "KORSLET", CauseName: "Hubung singkat atau kabel rusak",
		ActionCode: "PERBAIKI_KABEL", ActionName: "Perbaikan atau penggantian kabel",
	},
	{
		SymptomCode: "PERFORMA", SymptomName: "Penurunan performa atau panas berlebih",
		CauseCode: "KOTOR", CauseName: "Penumpukan kotoran atau kurang pelumasan",
		ActionCode: "BERSIHKAN", ActionName: "Pembersihan dan pelumasan",
	},
}

// SeedDefaultsTx ensures the tenant has its asset code format, default asset
// conditions, and starter failure codes inside the caller's transaction.
// When customFormat is non-nil, the format is upserted (or updated); when nil,
// DefaultAssetFormat() is inserted only if none is configured yet.
//
// Idempotent: safe to call on an already-seeded tenant.
func SeedDefaultsTx(ctx context.Context, tx db.Tx, customFormat *Format) error {
	if customFormat != nil {
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.asset_code_formats (format, no_width)
			VALUES ($1, $2)
			ON CONFLICT (tenant_id) DO UPDATE
			   SET format = EXCLUDED.format,
			       no_width = EXCLUDED.no_width,
			       version = public.asset_code_formats.version + 1,
			       updated_at = now()`,
			customFormat.Pattern, customFormat.NoWidth); err != nil {
			return fmt.Errorf("tenantconfig: seed format: %w", err)
		}
	} else {
		def := DefaultAssetFormat()
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.asset_code_formats (format, no_width)
			VALUES ($1, $2)
			ON CONFLICT (tenant_id) DO NOTHING`,
			def.Pattern, def.NoWidth); err != nil {
			return fmt.Errorf("tenantconfig: seed default format: %w", err)
		}
	}

	for _, c := range DefaultConditions {
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.asset_conditions (code, name, severity, is_active)
			VALUES ($1, $2, $3, true)
			ON CONFLICT (tenant_id, code) DO NOTHING`,
			c.Code, c.Name, c.Severity); err != nil {
			return fmt.Errorf("tenantconfig: seed condition %s: %w", c.Code, err)
		}
	}

	var existingFailures int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.failure_codes`).Scan(&existingFailures); err != nil {
		return fmt.Errorf("tenantconfig: count failure codes: %w", err)
	}
	if existingFailures > 0 {
		return nil
	}

	for _, f := range DefaultFailureCodes {
		var symptomID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.failure_codes (kind, code, name, is_active)
			VALUES ('SYMPTOM', $1, $2, true)
			ON CONFLICT (tenant_id, parent_id, code) DO UPDATE SET name = public.failure_codes.name
			RETURNING id`, f.SymptomCode, f.SymptomName).Scan(&symptomID); err != nil {
			return fmt.Errorf("tenantconfig: seed symptom %s: %w", f.SymptomCode, err)
		}

		var causeID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.failure_codes (kind, parent_id, parent_kind, code, name, is_active)
			VALUES ('CAUSE', $1, 'SYMPTOM', $2, $3, true)
			ON CONFLICT (tenant_id, parent_id, code) DO UPDATE SET name = public.failure_codes.name
			RETURNING id`, symptomID, f.CauseCode, f.CauseName).Scan(&causeID); err != nil {
			return fmt.Errorf("tenantconfig: seed cause %s: %w", f.CauseCode, err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO public.failure_codes (kind, parent_id, parent_kind, code, name, is_active)
			VALUES ('ACTION', $1, 'CAUSE', $2, $3, true)
			ON CONFLICT (tenant_id, parent_id, code) DO NOTHING`,
			causeID, f.ActionCode, f.ActionName); err != nil {
			return fmt.Errorf("tenantconfig: seed action %s: %w", f.ActionCode, err)
		}
	}
	return nil
}
