-- Emergency work orders with retroactive approval tracking and audit reporting (issue #25):
--   * work_orders: emergency_reason, retroactive_approval_status, retroactive_submitted_at, retroactive_approved_at;
--   * constraints enforcing emergency shape and blocking DITUTUP before retroactive approval;
--   * partial indexes for emergency reporting and retroactive status filtering.

-- +goose Up

SET LOCAL lock_timeout = '10s';

ALTER TABLE public.work_orders
    ADD COLUMN emergency_reason text NOT NULL DEFAULT '',
    ADD COLUMN retroactive_approval_status text,
    ADD COLUMN retroactive_submitted_at timestamptz,
    ADD COLUMN retroactive_approved_at timestamptz,
    ADD CONSTRAINT work_orders_emergency_reason_check CHECK (char_length(emergency_reason) <= 1000),
    ADD CONSTRAINT work_orders_retroactive_status_check CHECK (
        retroactive_approval_status IS NULL
        OR retroactive_approval_status IN ('REQUIRED', 'PENDING', 'APPROVED', 'REJECTED')),
    ADD CONSTRAINT work_orders_emergency_shape_check CHECK (
        (NOT is_emergency AND btrim(emergency_reason) = '' AND retroactive_approval_status IS NULL)
        OR (is_emergency AND btrim(emergency_reason) <> '' AND retroactive_approval_status IS NOT NULL)),
    ADD CONSTRAINT work_orders_emergency_close_check CHECK (
        NOT (is_emergency AND status = 'DITUTUP' AND retroactive_approval_status <> 'APPROVED'));

CREATE INDEX work_orders_emergency_site_created_idx
    ON public.work_orders (tenant_id, site_id, created_at DESC, id DESC)
    WHERE is_emergency = true;
CREATE INDEX work_orders_emergency_retro_idx
    ON public.work_orders (tenant_id, retroactive_approval_status, created_at DESC, id DESC)
    WHERE is_emergency = true;

GRANT INSERT (emergency_reason, retroactive_approval_status) ON public.work_orders TO app_runtime;
GRANT UPDATE (retroactive_approval_status, retroactive_submitted_at, retroactive_approved_at) ON public.work_orders TO app_runtime;

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP INDEX public.work_orders_emergency_retro_idx;
DROP INDEX public.work_orders_emergency_site_created_idx;

ALTER TABLE public.work_orders
    DROP CONSTRAINT work_orders_emergency_close_check,
    DROP CONSTRAINT work_orders_emergency_shape_check,
    DROP CONSTRAINT work_orders_retroactive_status_check,
    DROP CONSTRAINT work_orders_emergency_reason_check,
    DROP COLUMN retroactive_approved_at,
    DROP COLUMN retroactive_submitted_at,
    DROP COLUMN retroactive_approval_status,
    DROP COLUMN emergency_reason;
