-- Attachments of assets: photos and documents (issue #14, docs/lampiran-label.md).
--
-- The file itself lives in object storage (ADR-0005); this table is the
-- record of it: which asset it belongs to, the key, the checked type and size,
-- and who added it. Rules that must hold whatever code writes are here:
--   * the asset is a (tenant_id, asset_id) foreign key, so a row can never
--     point at another tenant's asset;
--   * the object key starts with this tenant's prefix, and is unique;
--   * type and size stay inside the allowed list and limits;
--   * RLS FORCE per tenant (public.enable_tenant_rls).

-- +goose Up

CREATE TABLE public.attachments (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id    uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    asset_id     uuid        NOT NULL,
    -- Derived from content_type by the application: image/* is a photo.
    kind         text        NOT NULL,
    -- tenants/{tenant_id}/assets/{asset_id}/attachments/{id}. Built from ids
    -- only; the user's file name is never part of it.
    object_key   text        NOT NULL,
    -- Sanitized name for display and for the download header.
    file_name    text        NOT NULL,
    content_type text        NOT NULL,
    size_bytes   bigint      NOT NULL,
    -- PENDING until the server has seen the uploaded object and checked it.
    status       text        NOT NULL DEFAULT 'PENDING',
    uploaded_by  uuid        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    ready_at     timestamptz,
    CONSTRAINT attachments_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT attachments_object_key_key UNIQUE (object_key),
    CONSTRAINT attachments_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id),
    CONSTRAINT attachments_uploader_fk FOREIGN KEY (tenant_id, uploaded_by)
        REFERENCES public.users (tenant_id, id),
    CONSTRAINT attachments_kind_check CHECK (kind IN ('PHOTO', 'DOCUMENT')),
    CONSTRAINT attachments_status_check CHECK (
        (status = 'PENDING' AND ready_at IS NULL) OR (status = 'READY' AND ready_at IS NOT NULL)),
    CONSTRAINT attachments_key_check CHECK (
        starts_with(object_key, 'tenants/' || tenant_id::text || '/') AND length(object_key) <= 512),
    CONSTRAINT attachments_name_check CHECK (length(file_name) BETWEEN 1 AND 150),
    CONSTRAINT attachments_type_check CHECK (content_type IN (
        'image/jpeg', 'image/png', 'image/webp', 'application/pdf',
        'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
        'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet')),
    CONSTRAINT attachments_size_check CHECK (size_bytes BETWEEN 1 AND 26214400)
);

COMMENT ON TABLE public.attachments IS
    'Photo and document records of assets; the bytes are in object storage under object_key.';

CREATE INDEX attachments_asset_idx ON public.attachments (tenant_id, asset_id, created_at, id);

SELECT public.enable_tenant_rls('public.attachments');
GRANT SELECT, DELETE ON public.attachments TO app_runtime;
GRANT INSERT (id, asset_id, kind, object_key, file_name, content_type, size_bytes, uploaded_by)
    ON public.attachments TO app_runtime;
GRANT UPDATE (status, ready_at) ON public.attachments TO app_runtime;

-- Adding and removing an attachment is part of the asset's history.
ALTER TABLE public.asset_events DROP CONSTRAINT asset_events_type_check;
ALTER TABLE public.asset_events ADD CONSTRAINT asset_events_type_check CHECK (
    type IN ('CREATED', 'UPDATED', 'MOVED', 'INSTALLED', 'REMOVED', 'CONDITION_CHANGED',
             'STATUS_CHANGED', 'CUSTODIAN_CHANGED', 'ATTACHMENT_ADDED', 'ATTACHMENT_REMOVED'));

-- +goose Down

DROP TABLE public.attachments;
ALTER TABLE public.asset_events DROP CONSTRAINT asset_events_type_check;
ALTER TABLE public.asset_events ADD CONSTRAINT asset_events_type_check CHECK (
    type IN ('CREATED', 'UPDATED', 'MOVED', 'INSTALLED', 'REMOVED', 'CONDITION_CHANGED',
             'STATUS_CHANGED', 'CUSTODIAN_CHANGED'));
