-- Tenant configuration (issue #17, spec 3.6 and 4.1, ADR-0010).
-- Rules: docs/konfigurasi-tenant.md.
--
--   * asset_code_formats    one row per tenant: how asset codes are built
--   * asset_code_counters   the running number per code prefix
--   * asset_conditions      the list of asset conditions (BAIK, ...)
--   * failure_codes         symptom -> cause -> action catalogue
--
-- All of it is tenant-level data. Conditions and failure codes are pointed
-- at by assets (#12), work orders and damage reports with
-- (tenant_id, id), which blocks deleting one that is in use: deactivate it
-- instead. The format is read and the counter is bumped by the same
-- transaction that inserts the asset (tenantconfig.NextAssetCode), so a
-- rolled back asset does not burn a number.

-- +goose Up

-- One row per tenant. No row means the default, so a tenant works before an
-- admin has configured anything. Tokens are checked in Go (they must stay
-- in step with tenantconfig.Tokens); here only the shape and the size, and
-- that the running number {NO} appears exactly once.
CREATE TABLE public.asset_code_formats (
    tenant_id  uuid        PRIMARY KEY DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    format     text        NOT NULL,
    no_width   smallint    NOT NULL,
    version    integer     NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT asset_code_formats_format_check CHECK (
        format ~ '^[A-Za-z0-9._/{}-]{1,60}$'
        AND length(format) - length(replace(format, '{NO}', '')) = 4),
    CONSTRAINT asset_code_formats_width_check CHECK (no_width BETWEEN 1 AND 10),
    CONSTRAINT asset_code_formats_version_check CHECK (version >= 1)
);

SELECT public.enable_tenant_rls('public.asset_code_formats');
GRANT SELECT ON public.asset_code_formats TO app_runtime;
GRANT INSERT (format, no_width) ON public.asset_code_formats TO app_runtime;
GRANT UPDATE (format, no_width, version, updated_at) ON public.asset_code_formats TO app_runtime;

-- The last number given out per prefix: the code with {NO} left in, for
-- example "HQ-IT-{NO}". A new format starts its own counters, and two
-- formats that build the same prefix share one, so a code is never given
-- out twice. The row lock of the upsert serializes concurrent asset
-- creation on the same prefix until the asset's transaction ends.
CREATE TABLE public.asset_code_counters (
    tenant_id uuid   NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    prefix    text   NOT NULL,
    last_no   bigint NOT NULL,
    PRIMARY KEY (tenant_id, prefix),
    CONSTRAINT asset_code_counters_prefix_check CHECK (length(prefix) BETWEEN 1 AND 200),
    CONSTRAINT asset_code_counters_no_check CHECK (last_no >= 1)
);

SELECT public.enable_tenant_rls('public.asset_code_counters');
GRANT SELECT ON public.asset_code_counters TO app_runtime;
GRANT INSERT (prefix, last_no) ON public.asset_code_counters TO app_runtime;
GRANT UPDATE (last_no) ON public.asset_code_counters TO app_runtime;

CREATE TABLE public.asset_conditions (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id  uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    code       text        NOT NULL,
    name       text        NOT NULL,
    -- 0 is the best condition; a bigger number is worse. Orders the list
    -- and lets reports say "worse than".
    severity   smallint    NOT NULL,
    is_active  boolean     NOT NULL DEFAULT true,
    version    integer     NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT asset_conditions_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT asset_conditions_code_key UNIQUE (tenant_id, code),
    CONSTRAINT asset_conditions_code_check CHECK (code ~ '^[A-Z][A-Z0-9_]{0,29}$'),
    CONSTRAINT asset_conditions_name_check CHECK (
        length(name) BETWEEN 1 AND 100 AND name = btrim(name) AND position('  ' IN name) = 0),
    CONSTRAINT asset_conditions_severity_check CHECK (severity BETWEEN 0 AND 100),
    CONSTRAINT asset_conditions_version_check CHECK (version >= 1)
);

SELECT public.enable_tenant_rls('public.asset_conditions');
GRANT SELECT, DELETE ON public.asset_conditions TO app_runtime;
GRANT INSERT (code, name, severity, is_active) ON public.asset_conditions TO app_runtime;
GRANT UPDATE (name, severity, is_active, version, updated_at) ON public.asset_conditions TO app_runtime;

-- The conditions of spec 3.6, for every new tenant (trigger below) and once
-- per existing tenant by this migration. Idempotent. Runs as the caller,
-- who must act as tenant t (inserting the tenant already requires that).
-- +goose StatementBegin
CREATE FUNCTION public.create_default_asset_conditions(t uuid) RETURNS void
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF t IS DISTINCT FROM public.current_tenant_id() THEN
        RAISE EXCEPTION 'create_default_asset_conditions(%) must run with app.tenant_id = %', t, t
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    INSERT INTO public.asset_conditions (tenant_id, code, name, severity)
    VALUES
        (t, 'BAIK',         'Baik',         0),
        (t, 'RUSAK_RINGAN', 'Rusak ringan', 1),
        (t, 'RUSAK_BERAT',  'Rusak berat',  2)
    ON CONFLICT (tenant_id, code) DO NOTHING;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.create_default_asset_conditions(uuid) FROM PUBLIC;

-- +goose StatementBegin
CREATE FUNCTION public.tenants_create_default_conditions() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    PERFORM public.create_default_asset_conditions(NEW.id);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER tenants_create_default_conditions
    AFTER INSERT ON public.tenants
    FOR EACH ROW EXECUTE FUNCTION public.tenants_create_default_conditions();

-- Backfill existing tenants, as migration 00004 does for roles.
-- +goose StatementBegin
DO $$
DECLARE
    t uuid;
BEGIN
    ALTER TABLE public.tenants NO FORCE ROW LEVEL SECURITY;
    FOR t IN SELECT id FROM public.tenants LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
        PERFORM public.create_default_asset_conditions(t);
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', '', true);
    ALTER TABLE public.tenants FORCE ROW LEVEL SECURITY;
END
$$;
-- +goose StatementEnd

-- Symptom -> cause -> action (spec 5). One table, three levels: the level
-- is `kind`, and the parent must be exactly one level up. That is a
-- composite foreign key on (tenant_id, parent_id, parent_kind), so no code
-- path can hang an action under a symptom. Deleting a code that still has
-- children is refused (RESTRICT); a code a work order uses is protected by
-- that work order's own foreign key.
CREATE TABLE public.failure_codes (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id   uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    kind        text        NOT NULL,
    parent_id   uuid,
    parent_kind text,
    code        text        NOT NULL,
    name        text        NOT NULL,
    is_active   boolean     NOT NULL DEFAULT true,
    version     integer     NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT failure_codes_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT failure_codes_tenant_id_id_kind_key UNIQUE (tenant_id, id, kind),
    -- NULLS NOT DISTINCT: two symptoms (no parent) cannot share a code.
    CONSTRAINT failure_codes_code_key UNIQUE NULLS NOT DISTINCT (tenant_id, parent_id, code),
    CONSTRAINT failure_codes_parent_fk FOREIGN KEY (tenant_id, parent_id, parent_kind)
        REFERENCES public.failure_codes (tenant_id, id, kind) ON DELETE RESTRICT,
    CONSTRAINT failure_codes_kind_check CHECK (
        (kind = 'SYMPTOM' AND parent_id IS NULL AND parent_kind IS NULL)
        OR (kind = 'CAUSE' AND parent_id IS NOT NULL AND parent_kind = 'SYMPTOM')
        OR (kind = 'ACTION' AND parent_id IS NOT NULL AND parent_kind = 'CAUSE')),
    CONSTRAINT failure_codes_code_check CHECK (code ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,29}$'),
    CONSTRAINT failure_codes_name_check CHECK (
        length(name) BETWEEN 1 AND 200 AND name = btrim(name) AND position('  ' IN name) = 0),
    CONSTRAINT failure_codes_version_check CHECK (version >= 1)
);

CREATE INDEX failure_codes_parent_idx ON public.failure_codes (tenant_id, parent_id);

SELECT public.enable_tenant_rls('public.failure_codes');
GRANT SELECT, DELETE ON public.failure_codes TO app_runtime;
GRANT INSERT (kind, parent_id, parent_kind, code, name, is_active) ON public.failure_codes TO app_runtime;
GRANT UPDATE (code, name, is_active, version, updated_at) ON public.failure_codes TO app_runtime;

-- +goose Down

DROP TABLE public.failure_codes;
DROP TRIGGER tenants_create_default_conditions ON public.tenants;
DROP FUNCTION public.tenants_create_default_conditions();
DROP FUNCTION public.create_default_asset_conditions(uuid);
DROP TABLE public.asset_conditions;
DROP TABLE public.asset_code_counters;
DROP TABLE public.asset_code_formats;
