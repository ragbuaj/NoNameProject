-- Damage reports (work requests) and supervisor verification (issue #23):
--   * work_requests: damage reports filed against an asset, verified or rejected by a supervisor;
--   * work_request_photos: evidence photos attached to a work request (bytes live in object storage);
--   * asset_events: extended with 'DAMAGE_REPORTED'.

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE TABLE public.work_requests (
    id                uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id         uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    request_no        text        NOT NULL,
    asset_id          uuid        NOT NULL,
    company_id        uuid        NOT NULL,
    site_id           uuid        NOT NULL,
    department_id     uuid,
    title             text        NOT NULL,
    description       text        NOT NULL DEFAULT '',
    urgency           text        NOT NULL DEFAULT 'MEDIUM',
    reported_by       uuid        NOT NULL,
    reported_at       timestamptz NOT NULL DEFAULT now(),
    status            text        NOT NULL DEFAULT 'OPEN',
    verified_by       uuid,
    verified_at       timestamptz,
    verification_note text        NOT NULL DEFAULT '',
    rejection_reason  text        NOT NULL DEFAULT '',
    work_order_id     uuid,
    version           integer     NOT NULL DEFAULT 1,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT work_requests_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT work_requests_request_no_key UNIQUE (tenant_id, request_no),
    CONSTRAINT work_requests_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_requests_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_requests_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_requests_department_fk FOREIGN KEY (tenant_id, company_id, department_id)
        REFERENCES public.departments (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_requests_reported_by_fk FOREIGN KEY (tenant_id, reported_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_requests_verified_by_fk FOREIGN KEY (tenant_id, verified_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_requests_request_no_check CHECK (btrim(request_no) <> '' AND char_length(request_no) <= 64),
    CONSTRAINT work_requests_title_check CHECK (btrim(title) <> '' AND char_length(title) <= 200),
    CONSTRAINT work_requests_description_check CHECK (char_length(description) <= 4000),
    CONSTRAINT work_requests_urgency_check CHECK (urgency IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    CONSTRAINT work_requests_status_check CHECK (status IN ('OPEN', 'VERIFIED', 'REJECTED')),
    CONSTRAINT work_requests_verification_note_check CHECK (char_length(verification_note) <= 1000),
    CONSTRAINT work_requests_rejection_reason_length_check CHECK (char_length(rejection_reason) <= 1000),
    CONSTRAINT work_requests_version_check CHECK (version >= 1),
    CONSTRAINT work_requests_decision_shape_check CHECK (
        (status = 'OPEN' AND verified_by IS NULL AND verified_at IS NULL)
        OR (status IN ('VERIFIED', 'REJECTED') AND verified_by IS NOT NULL AND verified_at IS NOT NULL)),
    CONSTRAINT work_requests_rejection_reason_check CHECK (
        status <> 'REJECTED' OR btrim(rejection_reason) <> '')
);

COMMENT ON TABLE public.work_requests IS
    'Damage reports submitted against assets and verified or rejected by supervisors.';

CREATE INDEX work_requests_asset_idx
    ON public.work_requests (tenant_id, asset_id, reported_at DESC, id DESC);
CREATE INDEX work_requests_status_idx
    ON public.work_requests (tenant_id, status, reported_at DESC, id DESC);
CREATE INDEX work_requests_site_status_idx
    ON public.work_requests (tenant_id, site_id, status, reported_at DESC, id DESC);
CREATE INDEX work_requests_company_idx
    ON public.work_requests (tenant_id, company_id);
CREATE INDEX work_requests_department_idx
    ON public.work_requests (tenant_id, department_id)
    WHERE department_id IS NOT NULL;
CREATE INDEX work_requests_reported_by_idx
    ON public.work_requests (tenant_id, reported_by, reported_at DESC, id DESC);
CREATE INDEX work_requests_verified_by_idx
    ON public.work_requests (tenant_id, verified_by)
    WHERE verified_by IS NOT NULL;

SELECT public.enable_tenant_rls('public.work_requests');
GRANT SELECT ON public.work_requests TO app_runtime;
GRANT INSERT (
    request_no, asset_id, company_id, site_id, department_id,
    title, description, urgency, reported_by, reported_at
) ON public.work_requests TO app_runtime;
GRANT UPDATE (
    status, verified_by, verified_at, verification_note,
    rejection_reason, work_order_id, version, updated_at
) ON public.work_requests TO app_runtime;


CREATE TABLE public.work_request_photos (
    id              uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    work_request_id uuid        NOT NULL,
    file_name       text        NOT NULL,
    content_type    text        NOT NULL,
    size_bytes      bigint      NOT NULL,
    status          text        NOT NULL DEFAULT 'PENDING',
    uploaded_by     uuid        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT work_request_photos_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT work_request_photos_request_fk FOREIGN KEY (tenant_id, work_request_id)
        REFERENCES public.work_requests (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT work_request_photos_uploaded_by_fk FOREIGN KEY (tenant_id, uploaded_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_request_photos_file_name_check CHECK (btrim(file_name) <> '' AND char_length(file_name) <= 100),
    CONSTRAINT work_request_photos_content_type_check CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    CONSTRAINT work_request_photos_size_bytes_check CHECK (size_bytes > 0 AND size_bytes <= 10485760),
    CONSTRAINT work_request_photos_status_check CHECK (status IN ('PENDING', 'READY'))
);

COMMENT ON TABLE public.work_request_photos IS
    'Evidence photo metadata attached to work requests; object bytes are stored in object storage.';

CREATE INDEX work_request_photos_request_idx
    ON public.work_request_photos (tenant_id, work_request_id, created_at ASC, id ASC);
CREATE INDEX work_request_photos_uploaded_by_idx
    ON public.work_request_photos (tenant_id, uploaded_by);

SELECT public.enable_tenant_rls('public.work_request_photos');
GRANT SELECT, DELETE ON public.work_request_photos TO app_runtime;
GRANT INSERT (id, work_request_id, file_name, content_type, size_bytes, status, uploaded_by)
    ON public.work_request_photos TO app_runtime;
GRANT UPDATE (status) ON public.work_request_photos TO app_runtime;


ALTER TABLE public.asset_events DROP CONSTRAINT asset_events_type_check;
ALTER TABLE public.asset_events ADD CONSTRAINT asset_events_type_check CHECK (
    type IN ('CREATED', 'UPDATED', 'MOVED', 'INSTALLED', 'REMOVED', 'CONDITION_CHANGED',
             'STATUS_CHANGED', 'CUSTODIAN_CHANGED', 'ATTACHMENT_ADDED', 'ATTACHMENT_REMOVED',
             'METER_ADDED', 'METER_RESET', 'DAMAGE_REPORTED'));

-- +goose Down

SET LOCAL lock_timeout = '10s';

ALTER TABLE public.asset_events DROP CONSTRAINT asset_events_type_check;
ALTER TABLE public.asset_events ADD CONSTRAINT asset_events_type_check CHECK (
    type IN ('CREATED', 'UPDATED', 'MOVED', 'INSTALLED', 'REMOVED', 'CONDITION_CHANGED',
             'STATUS_CHANGED', 'CUSTODIAN_CHANGED', 'ATTACHMENT_ADDED', 'ATTACHMENT_REMOVED',
             'METER_ADDED', 'METER_RESET')) NOT VALID;

DROP TABLE public.work_request_photos;
DROP TABLE public.work_requests;
