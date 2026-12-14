-- Asset disposals / write-off requests (issue #34, spec 3.9):
--   * disposals: single-asset disposal requests with method (SOLD/DONATED/SCRAPPED),
--     child component handling (DISPOSE_WITH_PARENT/DETACH_IDLE), and approval engine integration.

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE TABLE public.disposals (
    id                          uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                   uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    disposal_no                 text           NOT NULL,
    company_id                  uuid           NOT NULL,
    site_id                     uuid           NOT NULL,
    department_id               uuid           NOT NULL,
    asset_id                    uuid           NOT NULL,
    method                      text           NOT NULL,
    component_action            text           NOT NULL DEFAULT 'DISPOSE_WITH_PARENT',
    status                      text           NOT NULL DEFAULT 'DRAFT',
    reason                      text           NOT NULL,
    proceeds_amount             numeric(18, 2),
    recipient_name              text           NOT NULL DEFAULT '',
    disposal_date               date,
    current_approval_request_id uuid,
    requested_by                uuid           NOT NULL,
    submitted_at                timestamptz,
    approved_at                 timestamptz,
    completed_at                timestamptz,
    version                     integer        NOT NULL DEFAULT 1,
    created_at                  timestamptz    NOT NULL DEFAULT now(),
    updated_at                  timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT disposals_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT disposals_no_key UNIQUE (tenant_id, disposal_no),
    CONSTRAINT disposals_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT disposals_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT disposals_department_fk FOREIGN KEY (tenant_id, company_id, department_id)
        REFERENCES public.departments (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT disposals_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT disposals_approval_request_fk FOREIGN KEY (tenant_id, current_approval_request_id)
        REFERENCES public.approval_requests (tenant_id, id) ON DELETE SET NULL (current_approval_request_id),
    CONSTRAINT disposals_requested_by_fk FOREIGN KEY (tenant_id, requested_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT disposals_no_check CHECK (btrim(disposal_no) <> '' AND char_length(disposal_no) <= 64),
    CONSTRAINT disposals_method_check CHECK (method IN ('SOLD', 'DONATED', 'SCRAPPED')),
    CONSTRAINT disposals_component_action_check CHECK (component_action IN ('DISPOSE_WITH_PARENT', 'DETACH_IDLE')),
    CONSTRAINT disposals_status_check CHECK (
        status IN ('DRAFT', 'DIAJUKAN', 'DISETUJUI', 'DITOLAK', 'DIBATALKAN')),
    CONSTRAINT disposals_reason_check CHECK (btrim(reason) <> '' AND char_length(reason) <= 2000),
    CONSTRAINT disposals_proceeds_amount_check CHECK (proceeds_amount IS NULL OR proceeds_amount >= 0),
    CONSTRAINT disposals_recipient_name_check CHECK (char_length(recipient_name) <= 200),
    CONSTRAINT disposals_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.disposals IS
    'Asset disposal (write-off) requests with approval engine integration and child component disposition.';

CREATE INDEX disposals_created_idx
    ON public.disposals (tenant_id, created_at DESC, id DESC);
CREATE INDEX disposals_site_status_idx
    ON public.disposals (tenant_id, site_id, status);
CREATE INDEX disposals_asset_idx
    ON public.disposals (tenant_id, asset_id);
CREATE INDEX disposals_company_idx
    ON public.disposals (tenant_id, company_id);
CREATE INDEX disposals_approval_request_idx
    ON public.disposals (tenant_id, current_approval_request_id)
    WHERE current_approval_request_id IS NOT NULL;
CREATE INDEX disposals_requested_by_idx
    ON public.disposals (tenant_id, requested_by);

SELECT public.enable_tenant_rls('public.disposals');
GRANT SELECT ON public.disposals TO app_runtime;
GRANT INSERT (
    disposal_no, company_id, site_id, department_id, asset_id,
    method, component_action, status, reason,
    proceeds_amount, recipient_name, disposal_date, requested_by
) ON public.disposals TO app_runtime;
GRANT UPDATE (
    method, component_action, status, reason,
    proceeds_amount, recipient_name, disposal_date,
    current_approval_request_id, submitted_at, approved_at, completed_at,
    version, updated_at
) ON public.disposals TO app_runtime;

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP TABLE public.disposals;
