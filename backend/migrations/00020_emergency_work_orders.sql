-- Emergency work orders with retroactive approval tracking and audit reporting (issue #25):
--   * work_orders: emergency_reason, retroactive_approval_status, retroactive_submitted_at, retroactive_approved_at;
--   * backfill any legacy is_emergency rows before enforcing emergency shape/close constraints;
--   * revoke UPDATE (is_emergency) from app_runtime so is_emergency is immutable after creation;
--   * partial indexes for emergency reporting and retroactive status filtering;
--   * approval_requests.document_owner_id so separation of duties excludes both submitter and document creator (and their delegates).

-- +goose Up

SET LOCAL lock_timeout = '10s';

ALTER TABLE public.work_orders
    ADD COLUMN emergency_reason text NOT NULL DEFAULT '',
    ADD COLUMN retroactive_approval_status text,
    ADD COLUMN retroactive_submitted_at timestamptz,
    ADD COLUMN retroactive_approved_at timestamptz;

ALTER TABLE public.work_orders NO FORCE ROW LEVEL SECURITY;
UPDATE public.work_orders
   SET emergency_reason = CASE WHEN btrim(emergency_reason) = '' THEN 'Legacy emergency work order' ELSE emergency_reason END,
       retroactive_approval_status = CASE WHEN status = 'DITUTUP' THEN 'APPROVED' ELSE 'REQUIRED' END,
       retroactive_approved_at = CASE WHEN status = 'DITUTUP' THEN COALESCE(updated_at, now()) ELSE NULL END
 WHERE is_emergency = true
   AND (btrim(emergency_reason) = '' OR retroactive_approval_status IS NULL);
ALTER TABLE public.work_orders FORCE ROW LEVEL SECURITY;

ALTER TABLE public.work_orders
    ADD CONSTRAINT work_orders_emergency_reason_check CHECK (char_length(emergency_reason) <= 1000),
    ADD CONSTRAINT work_orders_retroactive_status_check CHECK (
        retroactive_approval_status IS NULL
        OR retroactive_approval_status IN ('REQUIRED', 'PENDING', 'APPROVED', 'REJECTED')),
    ADD CONSTRAINT work_orders_emergency_shape_check CHECK (
        (NOT is_emergency AND btrim(emergency_reason) = '' AND retroactive_approval_status IS NULL)
        OR (is_emergency AND btrim(emergency_reason) <> '' AND retroactive_approval_status IS NOT NULL)),
    ADD CONSTRAINT work_orders_emergency_close_check CHECK (
        NOT (is_emergency AND status = 'DITUTUP' AND retroactive_approval_status <> 'APPROVED'));

CREATE INDEX work_orders_emergency_created_idx
    ON public.work_orders (tenant_id, created_at DESC, id DESC)
    WHERE is_emergency = true;
CREATE INDEX work_orders_emergency_site_created_idx
    ON public.work_orders (tenant_id, site_id, created_at DESC, id DESC)
    WHERE is_emergency = true;
CREATE INDEX work_orders_emergency_retro_idx
    ON public.work_orders (tenant_id, retroactive_approval_status, created_at DESC, id DESC)
    WHERE is_emergency = true;

GRANT INSERT (emergency_reason, retroactive_approval_status) ON public.work_orders TO app_runtime;
GRANT UPDATE (retroactive_approval_status, retroactive_submitted_at, retroactive_approved_at) ON public.work_orders TO app_runtime;
REVOKE UPDATE (is_emergency) ON public.work_orders FROM app_runtime;

ALTER TABLE public.approval_requests
    ADD COLUMN document_owner_id uuid,
    ADD CONSTRAINT approval_requests_document_owner_fk FOREIGN KEY (tenant_id, document_owner_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT;

CREATE INDEX approval_requests_document_owner_idx
    ON public.approval_requests (tenant_id, document_owner_id)
    WHERE document_owner_id IS NOT NULL;

GRANT INSERT (document_owner_id) ON public.approval_requests TO app_runtime;

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP INDEX public.approval_requests_document_owner_idx;

ALTER TABLE public.approval_requests
    DROP CONSTRAINT approval_requests_document_owner_fk,
    DROP COLUMN document_owner_id;

GRANT UPDATE (is_emergency) ON public.work_orders TO app_runtime;

DROP INDEX public.work_orders_emergency_retro_idx;
DROP INDEX public.work_orders_emergency_site_created_idx;
DROP INDEX public.work_orders_emergency_created_idx;

ALTER TABLE public.work_orders
    DROP CONSTRAINT work_orders_emergency_close_check,
    DROP CONSTRAINT work_orders_emergency_shape_check,
    DROP CONSTRAINT work_orders_retroactive_status_check,
    DROP CONSTRAINT work_orders_emergency_reason_check,
    DROP COLUMN retroactive_approved_at,
    DROP COLUMN retroactive_submitted_at,
    DROP COLUMN retroactive_approval_status,
    DROP COLUMN emergency_reason;
