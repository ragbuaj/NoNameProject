-- Bulk import of master data from CSV/XLSX (issue #16, docs/import.md).
--
-- import_jobs is one upload and what became of it; import_rows is the result
-- per row of that file. The file itself stays in object storage under a key
-- built from ids (tenants/{tenant}/imports/{id}/source). Rows of the file are
-- NOT copied here: they may hold personal data (employee names, vendor
-- contacts, tax ids). A result row holds the row number, a status, and error
-- codes with the column they are about, and nothing else, so the table is safe
-- to read, export, and keep in backups without extra care.
--
-- Rules that must hold whatever code writes are here:
--   * the uploader is a (tenant_id, created_by) foreign key, rows point at
--     their import by (tenant_id, import_id): never at another tenant's;
--   * the object key starts with this tenant's prefix, and is unique;
--   * the state machine only has the states below, and a counter never goes
--     negative;
--   * an APPLIED row names the record it created (entity_id), and nothing
--     else does. That is the idempotency key: a job that runs twice skips
--     the rows that already have one;
--   * RLS FORCE per tenant (public.enable_tenant_rls).
--
-- River's own tables (river_job, ...) are created by cmd/migrate after this
-- file (internal/db/migrate.go) and are granted to app_runtime there.

-- +goose Up

CREATE TABLE public.import_jobs (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    kind            text        NOT NULL,
    -- UPLOADING: waiting for the client to put the file in storage.
    -- VALIDATING: a job is reading it and doing a dry run.
    -- VALIDATED: rows have a verdict; waiting for the user to apply.
    -- APPLYING: a job is creating the valid rows.
    -- APPLIED / FAILED: final.
    status          text        NOT NULL DEFAULT 'UPLOADING',
    -- Sanitized name for display.
    file_name       text        NOT NULL,
    format          text        NOT NULL,
    size_bytes      bigint      NOT NULL,
    object_key      text        NOT NULL,
    -- Of the bytes that were validated; apply refuses a file that changed.
    content_sha256  text,
    total_rows      integer     NOT NULL DEFAULT 0,
    valid_rows      integer     NOT NULL DEFAULT 0,
    error_rows      integer     NOT NULL DEFAULT 0,
    applied_rows    integer     NOT NULL DEFAULT 0,
    -- Apply the valid rows although some rows have errors.
    skip_error_rows boolean     NOT NULL DEFAULT false,
    -- Why a whole file failed (bad_header, too_many_rows, ...). A code only.
    failure_code    text,
    created_by      uuid        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    validated_at    timestamptz,
    applied_at      timestamptz,
    CONSTRAINT import_jobs_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT import_jobs_object_key_key UNIQUE (object_key),
    CONSTRAINT import_jobs_creator_fk FOREIGN KEY (tenant_id, created_by)
        REFERENCES public.users (tenant_id, id),
    CONSTRAINT import_jobs_kind_check CHECK (kind IN ('ASSET', 'LOCATION', 'EMPLOYEE', 'VENDOR')),
    CONSTRAINT import_jobs_status_check CHECK (
        status IN ('UPLOADING', 'VALIDATING', 'VALIDATED', 'APPLYING', 'APPLIED', 'FAILED')),
    CONSTRAINT import_jobs_failure_check CHECK ((status = 'FAILED') = (failure_code IS NOT NULL)),
    CONSTRAINT import_jobs_format_check CHECK (format IN ('CSV', 'XLSX')),
    CONSTRAINT import_jobs_size_check CHECK (size_bytes BETWEEN 1 AND 5242880),
    CONSTRAINT import_jobs_key_check CHECK (
        starts_with(object_key, 'tenants/' || tenant_id::text || '/imports/') AND length(object_key) <= 512),
    CONSTRAINT import_jobs_name_check CHECK (length(file_name) BETWEEN 1 AND 150),
    CONSTRAINT import_jobs_sha_check CHECK (content_sha256 IS NULL OR content_sha256 ~ '^[0-9a-f]{64}$'),
    CONSTRAINT import_jobs_counts_check CHECK (
        total_rows BETWEEN 0 AND 2000 AND valid_rows >= 0 AND error_rows >= 0 AND applied_rows >= 0
        AND valid_rows + error_rows <= total_rows AND applied_rows <= total_rows)
);

COMMENT ON TABLE public.import_jobs IS
    'One bulk import upload and its progress. The file is in object storage; its rows are never copied here.';

CREATE INDEX import_jobs_creator_idx ON public.import_jobs (tenant_id, created_by, created_at DESC, id);

SELECT public.enable_tenant_rls('public.import_jobs');
GRANT SELECT ON public.import_jobs TO app_runtime;
GRANT INSERT (id, kind, file_name, format, size_bytes, object_key, created_by) ON public.import_jobs TO app_runtime;
GRANT UPDATE (status, content_sha256, total_rows, valid_rows, error_rows, applied_rows, skip_error_rows,
              failure_code, updated_at, validated_at, applied_at) ON public.import_jobs TO app_runtime;

CREATE TABLE public.import_rows (
    tenant_id  uuid    NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    import_id  uuid    NOT NULL,
    -- The row as the person sees it in the sheet (the header is row 1).
    row_no     integer NOT NULL,
    status     text    NOT NULL,
    -- [{"column": "name", "code": "required"}]: codes only, never values.
    errors     jsonb   NOT NULL DEFAULT '[]',
    -- The record this row created; set in the same transaction as the record.
    entity_id  uuid,
    CONSTRAINT import_rows_pkey PRIMARY KEY (tenant_id, import_id, row_no),
    CONSTRAINT import_rows_import_fk FOREIGN KEY (tenant_id, import_id)
        REFERENCES public.import_jobs (tenant_id, id),
    CONSTRAINT import_rows_row_check CHECK (row_no BETWEEN 2 AND 1000000),
    CONSTRAINT import_rows_status_check CHECK (status IN ('VALID', 'ERROR', 'APPLIED')),
    CONSTRAINT import_rows_errors_check CHECK (
        jsonb_typeof(errors) = 'array' AND jsonb_array_length(errors) <= 100
        AND ((status = 'ERROR') = (jsonb_array_length(errors) > 0))),
    CONSTRAINT import_rows_entity_check CHECK ((status = 'APPLIED') = (entity_id IS NOT NULL))
);

COMMENT ON TABLE public.import_rows IS
    'Result per row of an import: number, status, error codes. No cell values (they may be personal data).';

SELECT public.enable_tenant_rls('public.import_rows');
GRANT SELECT ON public.import_rows TO app_runtime;
GRANT INSERT (import_id, row_no, status, errors, entity_id) ON public.import_rows TO app_runtime;
GRANT UPDATE (status, errors, entity_id) ON public.import_rows TO app_runtime;

-- +goose Down

DROP TABLE public.import_rows;
DROP TABLE public.import_jobs;
