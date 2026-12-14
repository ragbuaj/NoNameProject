-- Stocktake reconciliation findings and proposed adjustments (issue #32, spec 3.3, 3.9, ADR-0012):
--   * stocktake_reconciliations: discrepancy records generated when a BERJALAN stocktake
--     transitions to REKONSILIASI. Proposed actions are reviewed before submission to the
--     approval engine and only applied to public.assets upon APPROVED decision.

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE TABLE public.stocktake_reconciliations (
    id                    uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id             uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    stocktake_id          uuid        NOT NULL,
    asset_id              uuid,
    count_id              uuid,
    scanned_code          text        NOT NULL DEFAULT '',
    finding_type          text        NOT NULL,
    expected_location_id  uuid,
    observed_location_id  uuid,
    expected_condition_id uuid,
    observed_condition_id uuid,
    proposed_action       text        NOT NULL,
    proposed_payload      jsonb       NOT NULL DEFAULT '{}'::jsonb,
    resolution_notes      text        NOT NULL DEFAULT '',
    applied_at            timestamptz,
    applied_result        jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stocktake_reconciliations_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT stocktake_reconciliations_stocktake_fk FOREIGN KEY (tenant_id, stocktake_id)
        REFERENCES public.stocktakes (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT stocktake_reconciliations_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktake_reconciliations_count_fk FOREIGN KEY (tenant_id, count_id)
        REFERENCES public.stocktake_counts (tenant_id, id) ON DELETE SET NULL (count_id),
    CONSTRAINT stocktake_reconciliations_expected_loc_fk FOREIGN KEY (tenant_id, expected_location_id)
        REFERENCES public.locations (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktake_reconciliations_observed_loc_fk FOREIGN KEY (tenant_id, observed_location_id)
        REFERENCES public.locations (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktake_reconciliations_expected_cond_fk FOREIGN KEY (tenant_id, expected_condition_id)
        REFERENCES public.asset_conditions (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktake_reconciliations_observed_cond_fk FOREIGN KEY (tenant_id, observed_condition_id)
        REFERENCES public.asset_conditions (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktake_reconciliations_finding_type_check CHECK (
        finding_type IN ('SESUAI', 'PINDAH_LOKASI', 'TIDAK_DITEMUKAN', 'TIDAK_TERDAFTAR', 'KONDISI_BERBEDA')),
    CONSTRAINT stocktake_reconciliations_proposed_action_check CHECK (
        proposed_action IN ('NONE', 'MOVE_LOCATION', 'MARK_LOST', 'REGISTER_ASSET', 'UPDATE_CONDITION', 'CREATE_DAMAGE_REPORT', 'IGNORE')),
    CONSTRAINT stocktake_reconciliations_proposed_payload_check CHECK (
        jsonb_typeof(proposed_payload) = 'object' AND octet_length(proposed_payload::text) <= 8192),
    CONSTRAINT stocktake_reconciliations_resolution_notes_check CHECK (
        char_length(resolution_notes) <= 1000),
    CONSTRAINT stocktake_reconciliations_applied_result_check CHECK (
        jsonb_typeof(applied_result) = 'object' AND octet_length(applied_result::text) <= 8192)
);

COMMENT ON TABLE public.stocktake_reconciliations IS
    'Reconciliation findings and proposed asset adjustments generated from a stocktake session before approval.';

CREATE INDEX stocktake_reconciliations_stocktake_finding_idx
    ON public.stocktake_reconciliations (tenant_id, stocktake_id, finding_type, id);
CREATE INDEX stocktake_reconciliations_asset_idx
    ON public.stocktake_reconciliations (tenant_id, stocktake_id, asset_id)
    WHERE asset_id IS NOT NULL;
CREATE INDEX stocktake_reconciliations_count_idx
    ON public.stocktake_reconciliations (tenant_id, count_id)
    WHERE count_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.stocktake_reconciliations');
GRANT SELECT, DELETE ON public.stocktake_reconciliations TO app_runtime;
GRANT INSERT (
    stocktake_id, asset_id, count_id, scanned_code, finding_type,
    expected_location_id, observed_location_id,
    expected_condition_id, observed_condition_id,
    proposed_action, proposed_payload, resolution_notes
) ON public.stocktake_reconciliations TO app_runtime;
GRANT UPDATE (
    proposed_action, proposed_payload, resolution_notes,
    applied_at, applied_result, updated_at
) ON public.stocktake_reconciliations TO app_runtime;

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP TABLE public.stocktake_reconciliations;
