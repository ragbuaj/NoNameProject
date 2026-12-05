-- Asset categories and their extra fields (issue #11, spec 3.9, 4.1 and 8,
-- ADR-0010, ADR-0017). Rules of the definitions: docs/kategori-aset.md.
--
-- Categories are tenant-level data: one list for every company and site.
-- The definitions are one jsonb array on the category, so they change
-- atomically with its version and an asset write reads them in one row.
-- Their content is checked by internal/customfields; the database only
-- keeps the shape and the size. The assets table (#12) points here with
-- (tenant_id, category_id), which then blocks deleting a category in use.

-- +goose Up

CREATE TABLE public.asset_categories (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id  uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    code       text        NOT NULL,
    name       text        NOT NULL,
    fields     jsonb       NOT NULL DEFAULT '[]',
    is_active  boolean     NOT NULL DEFAULT true,
    version    integer     NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT asset_categories_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT asset_categories_code_key UNIQUE (tenant_id, code),
    CONSTRAINT asset_categories_code_check CHECK (code ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$'),
    CONSTRAINT asset_categories_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT asset_categories_fields_check CHECK (
        CASE WHEN jsonb_typeof(fields) = 'array' THEN jsonb_array_length(fields) <= 50 ELSE false END
        AND octet_length(fields::text) <= 1048576),
    CONSTRAINT asset_categories_version_check CHECK (version >= 1)
);

SELECT public.enable_tenant_rls('public.asset_categories');
GRANT SELECT, DELETE ON public.asset_categories TO app_runtime;
GRANT INSERT (code, name, fields, is_active) ON public.asset_categories TO app_runtime;
GRANT UPDATE (code, name, fields, is_active, version, updated_at) ON public.asset_categories TO app_runtime;

-- +goose Down

DROP TABLE public.asset_categories;
