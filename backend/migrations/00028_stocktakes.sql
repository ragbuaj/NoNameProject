-- Stocktake (stock opname) sessions, assignees, and offline-capable QR scan counts
-- (issue #31, spec 3.3, 3.9, ADR-0012):
--   * stocktakes: session header scoped to company + site (and optional location subtree / category).
--   * stocktake_assignees: users assigned to count a session.
--   * stocktake_counts: idempotent scan records collected online or synced from mobile offline queue;
--     never mutates public.assets directly (reconciliation & approval happen in a later phase).

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE TABLE public.stocktakes (
    id                          uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                   uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    session_no                  text        NOT NULL,
    title                       text        NOT NULL,
    company_id                  uuid        NOT NULL,
    site_id                     uuid        NOT NULL,
    location_id                 uuid,
    category_id                 uuid,
    status                      text        NOT NULL DEFAULT 'DRAFT',
    period_start                date        NOT NULL,
    period_end                  date        NOT NULL,
    notes                       text        NOT NULL DEFAULT '',
    expected_count              integer     NOT NULL DEFAULT 0,
    current_approval_request_id uuid,
    created_by                  uuid        NOT NULL,
    started_at                  timestamptz,
    reconciliation_started_at   timestamptz,
    completed_at                timestamptz,
    version                     integer     NOT NULL DEFAULT 1,
    created_at                  timestamptz NOT NULL DEFAULT now(),
    updated_at                  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stocktakes_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT stocktakes_session_no_key UNIQUE (tenant_id, session_no),
    CONSTRAINT stocktakes_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktakes_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktakes_location_fk FOREIGN KEY (tenant_id, site_id, location_id)
        REFERENCES public.locations (tenant_id, site_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktakes_category_fk FOREIGN KEY (tenant_id, category_id)
        REFERENCES public.asset_categories (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktakes_approval_request_fk FOREIGN KEY (tenant_id, current_approval_request_id)
        REFERENCES public.approval_requests (tenant_id, id) ON DELETE SET NULL (current_approval_request_id),
    CONSTRAINT stocktakes_created_by_fk FOREIGN KEY (tenant_id, created_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktakes_session_no_check CHECK (btrim(session_no) <> '' AND char_length(session_no) <= 64),
    CONSTRAINT stocktakes_title_check CHECK (btrim(title) <> '' AND char_length(title) <= 200),
    CONSTRAINT stocktakes_status_check CHECK (
        status IN ('DRAFT', 'BERJALAN', 'REKONSILIASI', 'MENUNGGU_APPROVAL', 'SELESAI', 'DIBATALKAN')),
    CONSTRAINT stocktakes_period_check CHECK (period_end >= period_start),
    CONSTRAINT stocktakes_notes_check CHECK (char_length(notes) <= 2000),
    CONSTRAINT stocktakes_expected_count_check CHECK (expected_count >= 0),
    CONSTRAINT stocktakes_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.stocktakes IS
    'Stocktake (stock opname) sessions scoped by site (and optional location subtree / asset category).';

CREATE INDEX stocktakes_created_idx
    ON public.stocktakes (tenant_id, created_at DESC, id DESC);
CREATE INDEX stocktakes_site_status_idx
    ON public.stocktakes (tenant_id, site_id, status);
CREATE INDEX stocktakes_company_idx
    ON public.stocktakes (tenant_id, company_id);
CREATE INDEX stocktakes_location_idx
    ON public.stocktakes (tenant_id, site_id, location_id)
    WHERE location_id IS NOT NULL;
CREATE INDEX stocktakes_category_idx
    ON public.stocktakes (tenant_id, category_id)
    WHERE category_id IS NOT NULL;
CREATE INDEX stocktakes_approval_request_idx
    ON public.stocktakes (tenant_id, current_approval_request_id)
    WHERE current_approval_request_id IS NOT NULL;
CREATE INDEX stocktakes_created_by_idx
    ON public.stocktakes (tenant_id, created_by);

SELECT public.enable_tenant_rls('public.stocktakes');
GRANT SELECT ON public.stocktakes TO app_runtime;
GRANT INSERT (
    session_no, title, company_id, site_id, location_id, category_id,
    status, period_start, period_end, notes, expected_count, created_by
) ON public.stocktakes TO app_runtime;
GRANT UPDATE (
    title, location_id, category_id, status, period_start, period_end,
    notes, expected_count, current_approval_request_id,
    started_at, reconciliation_started_at, completed_at,
    version, updated_at
) ON public.stocktakes TO app_runtime;

CREATE TABLE public.stocktake_assignees (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id    uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    stocktake_id uuid        NOT NULL,
    user_id      uuid        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stocktake_assignees_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT stocktake_assignees_uniq UNIQUE (tenant_id, stocktake_id, user_id),
    CONSTRAINT stocktake_assignees_stocktake_fk FOREIGN KEY (tenant_id, stocktake_id)
        REFERENCES public.stocktakes (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT stocktake_assignees_user_fk FOREIGN KEY (tenant_id, user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT
);

COMMENT ON TABLE public.stocktake_assignees IS
    'Users assigned to perform field counting in a stocktake session.';

CREATE INDEX stocktake_assignees_stocktake_idx
    ON public.stocktake_assignees (tenant_id, stocktake_id);
CREATE INDEX stocktake_assignees_user_idx
    ON public.stocktake_assignees (tenant_id, user_id);

SELECT public.enable_tenant_rls('public.stocktake_assignees');
GRANT SELECT, DELETE ON public.stocktake_assignees TO app_runtime;
GRANT INSERT (stocktake_id, user_id) ON public.stocktake_assignees TO app_runtime;

CREATE TABLE public.stocktake_counts (
    id                    uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id             uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    stocktake_id          uuid        NOT NULL,
    idempotency_key       text        NOT NULL,
    scanned_code          text        NOT NULL,
    asset_id              uuid,
    observed_location_id  uuid,
    observed_condition_id uuid,
    scan_method           text        NOT NULL DEFAULT 'QR',
    scanned_at            timestamptz NOT NULL,
    synced_at             timestamptz NOT NULL DEFAULT now(),
    counted_by            uuid        NOT NULL,
    notes                 text        NOT NULL DEFAULT '',
    CONSTRAINT stocktake_counts_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT stocktake_counts_idempotency_uniq UNIQUE (tenant_id, stocktake_id, idempotency_key),
    CONSTRAINT stocktake_counts_stocktake_fk FOREIGN KEY (tenant_id, stocktake_id)
        REFERENCES public.stocktakes (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT stocktake_counts_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktake_counts_location_fk FOREIGN KEY (tenant_id, observed_location_id)
        REFERENCES public.locations (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktake_counts_condition_fk FOREIGN KEY (tenant_id, observed_condition_id)
        REFERENCES public.asset_conditions (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktake_counts_counted_by_fk FOREIGN KEY (tenant_id, counted_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stocktake_counts_idempotency_check CHECK (
        btrim(idempotency_key) <> '' AND char_length(idempotency_key) <= 128),
    CONSTRAINT stocktake_counts_scanned_code_check CHECK (
        btrim(scanned_code) <> '' AND char_length(scanned_code) <= 256),
    CONSTRAINT stocktake_counts_scan_method_check CHECK (scan_method IN ('QR', 'MANUAL')),
    CONSTRAINT stocktake_counts_notes_check CHECK (char_length(notes) <= 1000)
);

COMMENT ON TABLE public.stocktake_counts IS
    'Idempotent field scan records for a stocktake session (QR or manual entry, online or offline queue).';

CREATE INDEX stocktake_counts_stocktake_scanned_idx
    ON public.stocktake_counts (tenant_id, stocktake_id, scanned_at DESC, id DESC);
CREATE INDEX stocktake_counts_asset_idx
    ON public.stocktake_counts (tenant_id, stocktake_id, asset_id)
    WHERE asset_id IS NOT NULL;
CREATE INDEX stocktake_counts_counted_by_idx
    ON public.stocktake_counts (tenant_id, counted_by);
CREATE INDEX stocktake_counts_location_idx
    ON public.stocktake_counts (tenant_id, observed_location_id)
    WHERE observed_location_id IS NOT NULL;
CREATE INDEX stocktake_counts_condition_idx
    ON public.stocktake_counts (tenant_id, observed_condition_id)
    WHERE observed_condition_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.stocktake_counts');
GRANT SELECT ON public.stocktake_counts TO app_runtime;
GRANT INSERT (
    stocktake_id, idempotency_key, scanned_code, asset_id,
    observed_location_id, observed_condition_id, scan_method,
    scanned_at, counted_by, notes
) ON public.stocktake_counts TO app_runtime;
GRANT UPDATE (
    observed_location_id, observed_condition_id, notes
) ON public.stocktake_counts TO app_runtime;

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP TABLE public.stocktake_counts;
DROP TABLE public.stocktake_assignees;
DROP TABLE public.stocktakes;
