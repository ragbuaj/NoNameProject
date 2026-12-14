-- Cross-site asset transfers (issue #33, spec 3.9):
--   * assets: make assets_parent_fk DEFERRABLE INITIALLY DEFERRED so moving a root
--     asset and its installed component subtree updates all rows atomically;
--   * approval_rule_steps / approval_request_steps / approval_requests: support
--     DESTINATION_SITE site_mode for cross-site origin -> destination approval chains;
--   * transfers & transfer_lines: multi-asset transfer requests, shipping, and handover.

-- +goose Up

SET LOCAL lock_timeout = '10s';

ALTER TABLE public.assets
    DROP CONSTRAINT assets_parent_fk,
    ADD CONSTRAINT assets_parent_fk FOREIGN KEY (tenant_id, site_id, parent_asset_id)
        REFERENCES public.assets (tenant_id, site_id, id) DEFERRABLE INITIALLY DEFERRED;

ALTER TABLE public.approval_rule_steps
    DROP CONSTRAINT approval_rule_steps_site_mode_check,
    DROP CONSTRAINT approval_rule_steps_site_mode_shape_check,
    ADD CONSTRAINT approval_rule_steps_site_mode_check CHECK (
        site_mode IS NULL OR site_mode IN ('DOCUMENT_SITE', 'PARENT_SITE', 'SPECIFIC_SITE', 'DESTINATION_SITE')),
    ADD CONSTRAINT approval_rule_steps_site_mode_shape_check CHECK (
        site_mode IS NULL
        OR (site_mode = 'DOCUMENT_SITE' AND parent_levels IS NULL AND specific_site_id IS NULL)
        OR (site_mode = 'DESTINATION_SITE' AND parent_levels IS NULL AND specific_site_id IS NULL)
        OR (site_mode = 'PARENT_SITE' AND parent_levels IS NOT NULL AND specific_site_id IS NULL)
        OR (site_mode = 'SPECIFIC_SITE' AND specific_site_id IS NOT NULL AND parent_levels IS NULL));

ALTER TABLE public.approval_request_steps
    DROP CONSTRAINT approval_request_steps_site_mode_check,
    DROP CONSTRAINT approval_request_steps_site_mode_shape_check,
    ADD CONSTRAINT approval_request_steps_site_mode_check CHECK (
        site_mode IS NULL OR site_mode IN ('DOCUMENT_SITE', 'PARENT_SITE', 'SPECIFIC_SITE', 'DESTINATION_SITE')),
    ADD CONSTRAINT approval_request_steps_site_mode_shape_check CHECK (
        site_mode IS NULL
        OR (site_mode = 'DOCUMENT_SITE' AND parent_levels IS NULL AND specific_site_id IS NULL)
        OR (site_mode = 'DESTINATION_SITE' AND parent_levels IS NULL AND specific_site_id IS NULL)
        OR (site_mode = 'PARENT_SITE' AND parent_levels IS NOT NULL AND specific_site_id IS NULL)
        OR (site_mode = 'SPECIFIC_SITE' AND specific_site_id IS NOT NULL AND parent_levels IS NULL));

ALTER TABLE public.approval_requests
    ADD COLUMN destination_site_id uuid,
    ADD CONSTRAINT approval_requests_destination_site_fk FOREIGN KEY (tenant_id, destination_site_id)
        REFERENCES public.sites (tenant_id, id) ON DELETE RESTRICT;

CREATE INDEX approval_requests_destination_site_idx
    ON public.approval_requests (tenant_id, destination_site_id)
    WHERE destination_site_id IS NOT NULL;

GRANT INSERT (destination_site_id) ON public.approval_requests TO app_runtime;

CREATE TABLE public.transfers (
    id                          uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                   uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    transfer_no                 text        NOT NULL,
    company_id                  uuid        NOT NULL,
    from_site_id                uuid        NOT NULL,
    to_site_id                  uuid        NOT NULL,
    to_location_id              uuid        NOT NULL,
    to_department_id            uuid,
    to_custodian_employee_id    uuid,
    department_id               uuid,
    status                      text        NOT NULL DEFAULT 'DRAFT',
    reason                      text        NOT NULL DEFAULT '',
    shipping_ref                text        NOT NULL DEFAULT '',
    handover_notes              text        NOT NULL DEFAULT '',
    current_approval_request_id uuid,
    requested_by                uuid        NOT NULL,
    submitted_at                timestamptz,
    approved_at                 timestamptz,
    shipped_at                  timestamptz,
    shipped_by                  uuid,
    received_at                 timestamptz,
    received_by                 uuid,
    version                     integer     NOT NULL DEFAULT 1,
    created_at                  timestamptz NOT NULL DEFAULT now(),
    updated_at                  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT transfers_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT transfers_no_key UNIQUE (tenant_id, transfer_no),
    CONSTRAINT transfers_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_from_site_fk FOREIGN KEY (tenant_id, company_id, from_site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_to_site_fk FOREIGN KEY (tenant_id, company_id, to_site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_to_location_fk FOREIGN KEY (tenant_id, to_site_id, to_location_id)
        REFERENCES public.locations (tenant_id, site_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_to_department_fk FOREIGN KEY (tenant_id, company_id, to_department_id)
        REFERENCES public.departments (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_to_custodian_fk FOREIGN KEY (tenant_id, to_custodian_employee_id)
        REFERENCES public.employees (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_department_fk FOREIGN KEY (tenant_id, company_id, department_id)
        REFERENCES public.departments (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_approval_request_fk FOREIGN KEY (tenant_id, current_approval_request_id)
        REFERENCES public.approval_requests (tenant_id, id) ON DELETE SET NULL (current_approval_request_id),
    CONSTRAINT transfers_requested_by_fk FOREIGN KEY (tenant_id, requested_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_shipped_by_fk FOREIGN KEY (tenant_id, shipped_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_received_by_fk FOREIGN KEY (tenant_id, received_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfers_no_check CHECK (btrim(transfer_no) <> '' AND char_length(transfer_no) <= 64),
    CONSTRAINT transfers_different_sites_check CHECK (to_site_id <> from_site_id),
    CONSTRAINT transfers_status_check CHECK (
        status IN ('DRAFT', 'DIAJUKAN', 'DISETUJUI', 'DALAM_PERJALANAN', 'DITERIMA', 'DITOLAK', 'DIBATALKAN')),
    CONSTRAINT transfers_reason_check CHECK (char_length(reason) <= 2000),
    CONSTRAINT transfers_shipping_ref_check CHECK (char_length(shipping_ref) <= 120),
    CONSTRAINT transfers_handover_notes_check CHECK (char_length(handover_notes) <= 2000),
    CONSTRAINT transfers_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.transfers IS
    'Cross-site asset transfer documents with multi-level origin/destination approval, shipping, and handover tracking.';

CREATE INDEX transfers_created_idx
    ON public.transfers (tenant_id, created_at DESC, id DESC);
CREATE INDEX transfers_from_site_status_idx
    ON public.transfers (tenant_id, from_site_id, status);
CREATE INDEX transfers_to_site_status_idx
    ON public.transfers (tenant_id, to_site_id, status);
CREATE INDEX transfers_company_idx
    ON public.transfers (tenant_id, company_id);
CREATE INDEX transfers_approval_request_idx
    ON public.transfers (tenant_id, current_approval_request_id)
    WHERE current_approval_request_id IS NOT NULL;
CREATE INDEX transfers_requested_by_idx
    ON public.transfers (tenant_id, requested_by);

SELECT public.enable_tenant_rls('public.transfers');
GRANT SELECT ON public.transfers TO app_runtime;
GRANT INSERT (
    transfer_no, company_id, from_site_id, to_site_id, to_location_id,
    to_department_id, to_custodian_employee_id, department_id,
    status, reason, shipping_ref, handover_notes, requested_by
) ON public.transfers TO app_runtime;
GRANT UPDATE (
    to_location_id, to_department_id, to_custodian_employee_id,
    status, reason, shipping_ref, handover_notes,
    current_approval_request_id, submitted_at, approved_at,
    shipped_at, shipped_by, received_at, received_by,
    version, updated_at
) ON public.transfers TO app_runtime;

CREATE TABLE public.transfer_lines (
    id                         uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                  uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    transfer_id                uuid        NOT NULL,
    asset_id                   uuid        NOT NULL,
    from_location_id           uuid        NOT NULL,
    from_department_id         uuid        NOT NULL,
    from_custodian_employee_id uuid,
    shipped_condition_id       uuid,
    received_condition_id      uuid,
    notes                      text        NOT NULL DEFAULT '',
    created_at                 timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT transfer_lines_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT transfer_lines_transfer_asset_key UNIQUE (tenant_id, transfer_id, asset_id),
    CONSTRAINT transfer_lines_transfer_fk FOREIGN KEY (tenant_id, transfer_id)
        REFERENCES public.transfers (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT transfer_lines_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfer_lines_from_location_fk FOREIGN KEY (tenant_id, from_location_id)
        REFERENCES public.locations (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfer_lines_from_department_fk FOREIGN KEY (tenant_id, from_department_id)
        REFERENCES public.departments (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfer_lines_from_custodian_fk FOREIGN KEY (tenant_id, from_custodian_employee_id)
        REFERENCES public.employees (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfer_lines_shipped_condition_fk FOREIGN KEY (tenant_id, shipped_condition_id)
        REFERENCES public.asset_conditions (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfer_lines_received_condition_fk FOREIGN KEY (tenant_id, received_condition_id)
        REFERENCES public.asset_conditions (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT transfer_lines_notes_check CHECK (char_length(notes) <= 1000)
);

COMMENT ON TABLE public.transfer_lines IS
    'Individual top-level assets included in a cross-site transfer along with origin snapshots and condition checks.';

CREATE INDEX transfer_lines_transfer_idx
    ON public.transfer_lines (tenant_id, transfer_id);
CREATE INDEX transfer_lines_asset_idx
    ON public.transfer_lines (tenant_id, asset_id);

SELECT public.enable_tenant_rls('public.transfer_lines');
GRANT SELECT, DELETE ON public.transfer_lines TO app_runtime;
GRANT INSERT (
    transfer_id, asset_id, from_location_id, from_department_id,
    from_custodian_employee_id, shipped_condition_id, received_condition_id, notes
) ON public.transfer_lines TO app_runtime;
GRANT UPDATE (shipped_condition_id, received_condition_id, notes) ON public.transfer_lines TO app_runtime;

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP TABLE public.transfer_lines;
DROP TABLE public.transfers;

DROP INDEX public.approval_requests_destination_site_idx;

ALTER TABLE public.approval_requests
    DROP CONSTRAINT approval_requests_destination_site_fk,
    DROP COLUMN destination_site_id;

ALTER TABLE public.approval_request_steps
    DROP CONSTRAINT approval_request_steps_site_mode_check,
    DROP CONSTRAINT approval_request_steps_site_mode_shape_check,
    ADD CONSTRAINT approval_request_steps_site_mode_check CHECK (
        site_mode IS NULL OR site_mode IN ('DOCUMENT_SITE', 'PARENT_SITE', 'SPECIFIC_SITE')),
    ADD CONSTRAINT approval_request_steps_site_mode_shape_check CHECK (
        site_mode IS NULL
        OR (site_mode = 'DOCUMENT_SITE' AND parent_levels IS NULL AND specific_site_id IS NULL)
        OR (site_mode = 'PARENT_SITE' AND parent_levels IS NOT NULL AND specific_site_id IS NULL)
        OR (site_mode = 'SPECIFIC_SITE' AND specific_site_id IS NOT NULL AND parent_levels IS NULL));

ALTER TABLE public.approval_rule_steps
    DROP CONSTRAINT approval_rule_steps_site_mode_check,
    DROP CONSTRAINT approval_rule_steps_site_mode_shape_check,
    ADD CONSTRAINT approval_rule_steps_site_mode_check CHECK (
        site_mode IS NULL OR site_mode IN ('DOCUMENT_SITE', 'PARENT_SITE', 'SPECIFIC_SITE')),
    ADD CONSTRAINT approval_rule_steps_site_mode_shape_check CHECK (
        site_mode IS NULL
        OR (site_mode = 'DOCUMENT_SITE' AND parent_levels IS NULL AND specific_site_id IS NULL)
        OR (site_mode = 'PARENT_SITE' AND parent_levels IS NOT NULL AND specific_site_id IS NULL)
        OR (site_mode = 'SPECIFIC_SITE' AND specific_site_id IS NOT NULL AND parent_levels IS NULL));

ALTER TABLE public.assets
    DROP CONSTRAINT assets_parent_fk,
    ADD CONSTRAINT assets_parent_fk FOREIGN KEY (tenant_id, site_id, parent_asset_id)
        REFERENCES public.assets (tenant_id, site_id, id);
