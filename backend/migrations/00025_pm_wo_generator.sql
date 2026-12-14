-- Preventive maintenance automatic work order generator (issue #30):
--   * work_orders.maintenance_schedule_id: links generated WOs back to their PM schedule;
--   * pm_generation_runs: idempotency ledger keyed on (tenant_id, schedule_id, asset_id, due_key);
--   * list_active_pm_tenant_ids(): SECURITY DEFINER helper for periodic cross-tenant River dispatch.

-- +goose Up

SET LOCAL lock_timeout = '10s';

ALTER TABLE public.work_orders
    ADD COLUMN maintenance_schedule_id uuid,
    ADD CONSTRAINT work_orders_maintenance_schedule_fk FOREIGN KEY (tenant_id, maintenance_schedule_id)
        REFERENCES public.maintenance_schedules (tenant_id, id) ON DELETE RESTRICT;

CREATE INDEX work_orders_maintenance_schedule_idx
    ON public.work_orders (tenant_id, maintenance_schedule_id, created_at DESC)
    WHERE maintenance_schedule_id IS NOT NULL;

GRANT INSERT (maintenance_schedule_id) ON public.work_orders TO app_runtime;


CREATE TABLE public.pm_generation_runs (
    id            uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    schedule_id   uuid           NOT NULL,
    asset_id      uuid           NOT NULL,
    due_key       text           NOT NULL,
    work_order_id uuid           NOT NULL,
    triggered_by  text           NOT NULL,
    due_date      date,
    due_meter     numeric(14, 2),
    created_at    timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT pm_generation_runs_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT pm_generation_runs_idempotency_key UNIQUE (tenant_id, schedule_id, asset_id, due_key),
    CONSTRAINT pm_generation_runs_work_order_uniq UNIQUE (tenant_id, work_order_id),
    CONSTRAINT pm_generation_runs_schedule_fk FOREIGN KEY (tenant_id, schedule_id)
        REFERENCES public.maintenance_schedules (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT pm_generation_runs_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT pm_generation_runs_work_order_fk FOREIGN KEY (tenant_id, work_order_id)
        REFERENCES public.work_orders (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT pm_generation_runs_due_key_check CHECK (
        btrim(due_key) <> '' AND char_length(due_key) <= 64),
    CONSTRAINT pm_generation_runs_triggered_by_check CHECK (
        triggered_by IN ('PERIODIC', 'MANUAL'))
);

COMMENT ON TABLE public.pm_generation_runs IS
    'Idempotency ledger recording each work order generated from a preventive maintenance schedule.';

CREATE INDEX pm_generation_runs_schedule_asset_idx
    ON public.pm_generation_runs (tenant_id, schedule_id, asset_id, created_at DESC);

SELECT public.enable_tenant_rls('public.pm_generation_runs');
GRANT SELECT ON public.pm_generation_runs TO app_runtime;
GRANT INSERT (
    schedule_id, asset_id, due_key, work_order_id, triggered_by, due_date, due_meter
) ON public.pm_generation_runs TO app_runtime;


-- +goose StatementBegin
CREATE FUNCTION public.list_active_pm_tenant_ids() RETURNS SETOF uuid
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, pg_temp
AS $$
    SELECT DISTINCT ms.tenant_id
      FROM public.maintenance_schedules ms
      JOIN public.tenants t ON t.id = ms.tenant_id
     WHERE ms.is_active = true;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.list_active_pm_tenant_ids() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.list_active_pm_tenant_ids() TO app_runtime;


-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP FUNCTION public.list_active_pm_tenant_ids();

DROP TABLE public.pm_generation_runs;

ALTER TABLE public.work_orders NO FORCE ROW LEVEL SECURITY;
UPDATE public.work_orders
   SET maintenance_schedule_id = NULL
 WHERE maintenance_schedule_id IS NOT NULL;
ALTER TABLE public.work_orders FORCE ROW LEVEL SECURITY;

DROP INDEX public.work_orders_maintenance_schedule_idx;

ALTER TABLE public.work_orders
    DROP CONSTRAINT work_orders_maintenance_schedule_fk,
    DROP COLUMN maintenance_schedule_id;
