-- Work orders, work plans (tasks, parts, tools, labor), and status history (issue #24):
--   * work_orders: lifecycle state machine, execution planning, approval & hold escalation state;
--   * wo_tasks, wo_parts, wo_tools, wo_labor: work plan line items;
--   * wo_status_history: append-only state transition trail;
--   * work_requests: foreign key linking verified damage reports to generated work orders.

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE TABLE public.work_orders (
    id                          uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                   uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    wo_no                       text           NOT NULL,
    work_request_id             uuid,
    asset_id                    uuid           NOT NULL,
    company_id                  uuid           NOT NULL,
    site_id                     uuid           NOT NULL,
    department_id               uuid,
    title                       text           NOT NULL,
    description                 text           NOT NULL DEFAULT '',
    wo_type                     text           NOT NULL,
    priority                    text           NOT NULL DEFAULT 'MEDIUM',
    is_emergency                boolean        NOT NULL DEFAULT false,
    status                      text           NOT NULL DEFAULT 'DRAFT',
    executor_type               text           NOT NULL DEFAULT 'INTERNAL',
    assigned_employee_id        uuid,
    vendor_id                   uuid,
    scheduled_start             timestamptz,
    scheduled_end               timestamptz,
    estimated_duration_minutes  integer        NOT NULL DEFAULT 0,
    estimated_cost              numeric(18, 2) NOT NULL DEFAULT 0,
    approved_estimated_cost     numeric(18, 2),
    approved_plan_hash          text,
    current_approval_request_id uuid,
    hold_reason                 text           NOT NULL DEFAULT '',
    hold_timeout_hours          integer        NOT NULL DEFAULT 48,
    hold_due_at                 timestamptz,
    hold_escalated_at           timestamptz,
    hold_seq                    integer        NOT NULL DEFAULT 0,
    created_by                  uuid           NOT NULL,
    version                     integer        NOT NULL DEFAULT 1,
    created_at                  timestamptz    NOT NULL DEFAULT now(),
    updated_at                  timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT work_orders_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT work_orders_wo_no_key UNIQUE (tenant_id, wo_no),
    CONSTRAINT work_orders_work_request_fk FOREIGN KEY (tenant_id, work_request_id)
        REFERENCES public.work_requests (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_orders_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_orders_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_orders_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_orders_department_fk FOREIGN KEY (tenant_id, company_id, department_id)
        REFERENCES public.departments (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_orders_assigned_employee_fk FOREIGN KEY (tenant_id, assigned_employee_id)
        REFERENCES public.employees (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_orders_vendor_fk FOREIGN KEY (tenant_id, vendor_id)
        REFERENCES public.vendors (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_orders_approval_request_fk FOREIGN KEY (tenant_id, current_approval_request_id)
        REFERENCES public.approval_requests (tenant_id, id) ON DELETE SET NULL (current_approval_request_id),
    CONSTRAINT work_orders_created_by_fk FOREIGN KEY (tenant_id, created_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT work_orders_wo_no_check CHECK (btrim(wo_no) <> '' AND char_length(wo_no) <= 64),
    CONSTRAINT work_orders_title_check CHECK (btrim(title) <> '' AND char_length(title) <= 200),
    CONSTRAINT work_orders_description_check CHECK (char_length(description) <= 4000),
    CONSTRAINT work_orders_wo_type_check CHECK (wo_type IN ('REPAIR', 'MAINTENANCE', 'INSPECTION', 'CALIBRATION')),
    CONSTRAINT work_orders_priority_check CHECK (priority IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    CONSTRAINT work_orders_status_check CHECK (
        status IN ('DRAFT', 'MENUNGGU_APPROVAL', 'DISETUJUI', 'DIJADWALKAN', 'DIKERJAKAN', 'DITUNDA', 'SELESAI', 'DITUTUP')),
    CONSTRAINT work_orders_executor_type_check CHECK (executor_type IN ('INTERNAL', 'VENDOR')),
    CONSTRAINT work_orders_executor_coherence_check CHECK (
        (executor_type = 'INTERNAL' AND vendor_id IS NULL)
        OR (executor_type = 'VENDOR' AND assigned_employee_id IS NULL)),
    CONSTRAINT work_orders_schedule_order_check CHECK (
        scheduled_end IS NULL OR scheduled_start IS NULL OR scheduled_end >= scheduled_start),
    CONSTRAINT work_orders_estimated_duration_check CHECK (
        estimated_duration_minutes >= 0 AND estimated_duration_minutes <= 525600),
    CONSTRAINT work_orders_estimated_cost_check CHECK (estimated_cost >= 0),
    CONSTRAINT work_orders_approved_estimated_cost_check CHECK (
        approved_estimated_cost IS NULL OR approved_estimated_cost >= 0),
    CONSTRAINT work_orders_hold_reason_length_check CHECK (char_length(hold_reason) <= 1000),
    CONSTRAINT work_orders_hold_reason_check CHECK (status <> 'DITUNDA' OR btrim(hold_reason) <> ''),
    CONSTRAINT work_orders_hold_timeout_hours_check CHECK (hold_timeout_hours >= 1 AND hold_timeout_hours <= 720),
    CONSTRAINT work_orders_hold_seq_check CHECK (hold_seq >= 0),
    CONSTRAINT work_orders_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.work_orders IS
    'Maintenance and repair work orders with lifecycle state machine, work plan, approval linkage, and hold escalation.';

CREATE UNIQUE INDEX work_orders_work_request_uniq
    ON public.work_orders (tenant_id, work_request_id)
    WHERE work_request_id IS NOT NULL;
CREATE INDEX work_orders_created_idx
    ON public.work_orders (tenant_id, created_at DESC, id DESC);
CREATE INDEX work_orders_status_idx
    ON public.work_orders (tenant_id, status, created_at DESC, id DESC);
CREATE INDEX work_orders_site_status_idx
    ON public.work_orders (tenant_id, site_id, status, created_at DESC, id DESC);
CREATE INDEX work_orders_asset_idx
    ON public.work_orders (tenant_id, asset_id, created_at DESC, id DESC);
CREATE INDEX work_orders_company_idx
    ON public.work_orders (tenant_id, company_id);
CREATE INDEX work_orders_department_idx
    ON public.work_orders (tenant_id, department_id)
    WHERE department_id IS NOT NULL;
CREATE INDEX work_orders_assigned_employee_idx
    ON public.work_orders (tenant_id, assigned_employee_id)
    WHERE assigned_employee_id IS NOT NULL;
CREATE INDEX work_orders_vendor_idx
    ON public.work_orders (tenant_id, vendor_id)
    WHERE vendor_id IS NOT NULL;
CREATE INDEX work_orders_approval_request_idx
    ON public.work_orders (tenant_id, current_approval_request_id)
    WHERE current_approval_request_id IS NOT NULL;
CREATE INDEX work_orders_created_by_idx
    ON public.work_orders (tenant_id, created_by);
CREATE INDEX work_orders_hold_due_idx
    ON public.work_orders (tenant_id, hold_due_at)
    WHERE status = 'DITUNDA' AND hold_escalated_at IS NULL;

SELECT public.enable_tenant_rls('public.work_orders');
GRANT SELECT ON public.work_orders TO app_runtime;
GRANT INSERT (
    wo_no, work_request_id, asset_id, company_id, site_id, department_id,
    title, description, wo_type, priority, is_emergency, status,
    executor_type, assigned_employee_id, vendor_id,
    scheduled_start, scheduled_end, estimated_duration_minutes, estimated_cost,
    hold_timeout_hours, created_by
) ON public.work_orders TO app_runtime;
GRANT UPDATE (
    title, description, wo_type, priority, is_emergency, status,
    executor_type, assigned_employee_id, vendor_id,
    scheduled_start, scheduled_end, estimated_duration_minutes, estimated_cost,
    approved_estimated_cost, approved_plan_hash, current_approval_request_id,
    hold_reason, hold_timeout_hours, hold_due_at, hold_escalated_at, hold_seq,
    version, updated_at
) ON public.work_orders TO app_runtime;


ALTER TABLE public.work_requests
    ADD CONSTRAINT work_requests_work_order_fk FOREIGN KEY (tenant_id, work_order_id)
        REFERENCES public.work_orders (tenant_id, id) ON DELETE RESTRICT;

CREATE UNIQUE INDEX work_requests_work_order_uniq
    ON public.work_requests (tenant_id, work_order_id)
    WHERE work_order_id IS NOT NULL;


CREATE TABLE public.wo_tasks (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    work_order_id uuid        NOT NULL,
    seq           integer     NOT NULL,
    title         text        NOT NULL,
    description   text        NOT NULL DEFAULT '',
    is_completed  boolean     NOT NULL DEFAULT false,
    completed_by  uuid,
    completed_at  timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT wo_tasks_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT wo_tasks_wo_seq_key UNIQUE (tenant_id, work_order_id, seq),
    CONSTRAINT wo_tasks_work_order_fk FOREIGN KEY (tenant_id, work_order_id)
        REFERENCES public.work_orders (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT wo_tasks_completed_by_fk FOREIGN KEY (tenant_id, completed_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT wo_tasks_seq_check CHECK (seq >= 1),
    CONSTRAINT wo_tasks_title_check CHECK (btrim(title) <> '' AND char_length(title) <= 200),
    CONSTRAINT wo_tasks_description_check CHECK (char_length(description) <= 2000),
    CONSTRAINT wo_tasks_completion_shape_check CHECK (
        (NOT is_completed AND completed_by IS NULL AND completed_at IS NULL)
        OR (is_completed AND completed_at IS NOT NULL))
);

COMMENT ON TABLE public.wo_tasks IS
    'Ordered checklist tasks belonging to a work order plan.';

CREATE INDEX wo_tasks_completed_by_idx
    ON public.wo_tasks (tenant_id, completed_by)
    WHERE completed_by IS NOT NULL;

SELECT public.enable_tenant_rls('public.wo_tasks');
GRANT SELECT, DELETE ON public.wo_tasks TO app_runtime;
GRANT INSERT (
    work_order_id, seq, title, description, is_completed, completed_by, completed_at
) ON public.wo_tasks TO app_runtime;
GRANT UPDATE (
    seq, title, description, is_completed, completed_by, completed_at, updated_at
) ON public.wo_tasks TO app_runtime;


CREATE TABLE public.wo_parts (
    id                 uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id          uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    work_order_id      uuid           NOT NULL,
    part_name          text           NOT NULL,
    part_code          text           NOT NULL DEFAULT '',
    stock_item_id      uuid,
    asset_component_id uuid,
    planned_qty        numeric(14, 3) NOT NULL,
    unit               text           NOT NULL DEFAULT 'pcs',
    unit_cost          numeric(18, 2) NOT NULL DEFAULT 0,
    notes              text           NOT NULL DEFAULT '',
    created_at         timestamptz    NOT NULL DEFAULT now(),
    updated_at         timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT wo_parts_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT wo_parts_work_order_fk FOREIGN KEY (tenant_id, work_order_id)
        REFERENCES public.work_orders (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT wo_parts_asset_component_fk FOREIGN KEY (tenant_id, asset_component_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT wo_parts_part_name_check CHECK (btrim(part_name) <> '' AND char_length(part_name) <= 200),
    CONSTRAINT wo_parts_part_code_check CHECK (char_length(part_code) <= 64),
    CONSTRAINT wo_parts_planned_qty_check CHECK (planned_qty > 0),
    CONSTRAINT wo_parts_unit_check CHECK (btrim(unit) <> '' AND char_length(unit) <= 32),
    CONSTRAINT wo_parts_unit_cost_check CHECK (unit_cost >= 0),
    CONSTRAINT wo_parts_notes_check CHECK (char_length(notes) <= 1000)
);

COMMENT ON TABLE public.wo_parts IS
    'Planned spare parts and materials required for a work order.';

CREATE INDEX wo_parts_work_order_idx
    ON public.wo_parts (tenant_id, work_order_id, created_at ASC, id ASC);
CREATE INDEX wo_parts_asset_component_idx
    ON public.wo_parts (tenant_id, asset_component_id)
    WHERE asset_component_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.wo_parts');
GRANT SELECT, DELETE ON public.wo_parts TO app_runtime;
GRANT INSERT (
    work_order_id, part_name, part_code, stock_item_id, asset_component_id,
    planned_qty, unit, unit_cost, notes
) ON public.wo_parts TO app_runtime;
GRANT UPDATE (
    part_name, part_code, stock_item_id, asset_component_id,
    planned_qty, unit, unit_cost, notes, updated_at
) ON public.wo_parts TO app_runtime;


CREATE TABLE public.wo_tools (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    work_order_id uuid        NOT NULL,
    tool_name     text        NOT NULL,
    tool_asset_id uuid,
    planned_qty   integer     NOT NULL DEFAULT 1,
    notes         text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT wo_tools_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT wo_tools_work_order_fk FOREIGN KEY (tenant_id, work_order_id)
        REFERENCES public.work_orders (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT wo_tools_tool_asset_fk FOREIGN KEY (tenant_id, tool_asset_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT wo_tools_tool_name_check CHECK (btrim(tool_name) <> '' AND char_length(tool_name) <= 200),
    CONSTRAINT wo_tools_planned_qty_check CHECK (planned_qty >= 1 AND planned_qty <= 10000),
    CONSTRAINT wo_tools_notes_check CHECK (char_length(notes) <= 1000)
);

COMMENT ON TABLE public.wo_tools IS
    'Planned tools and equipment required for a work order.';

CREATE INDEX wo_tools_work_order_idx
    ON public.wo_tools (tenant_id, work_order_id, created_at ASC, id ASC);
CREATE INDEX wo_tools_tool_asset_idx
    ON public.wo_tools (tenant_id, tool_asset_id)
    WHERE tool_asset_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.wo_tools');
GRANT SELECT, DELETE ON public.wo_tools TO app_runtime;
GRANT INSERT (
    work_order_id, tool_name, tool_asset_id, planned_qty, notes
) ON public.wo_tools TO app_runtime;
GRANT UPDATE (
    tool_name, tool_asset_id, planned_qty, notes, updated_at
) ON public.wo_tools TO app_runtime;


CREATE TABLE public.wo_labor (
    id              uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id       uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    work_order_id   uuid           NOT NULL,
    employee_id     uuid,
    role_label      text           NOT NULL DEFAULT '',
    planned_minutes integer        NOT NULL DEFAULT 0,
    hourly_rate     numeric(18, 2) NOT NULL DEFAULT 0,
    notes           text           NOT NULL DEFAULT '',
    created_at      timestamptz    NOT NULL DEFAULT now(),
    updated_at      timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT wo_labor_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT wo_labor_work_order_fk FOREIGN KEY (tenant_id, work_order_id)
        REFERENCES public.work_orders (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT wo_labor_employee_fk FOREIGN KEY (tenant_id, employee_id)
        REFERENCES public.employees (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT wo_labor_role_label_check CHECK (char_length(role_label) <= 120),
    CONSTRAINT wo_labor_planned_minutes_check CHECK (planned_minutes >= 0),
    CONSTRAINT wo_labor_hourly_rate_check CHECK (hourly_rate >= 0),
    CONSTRAINT wo_labor_notes_check CHECK (char_length(notes) <= 1000)
);

COMMENT ON TABLE public.wo_labor IS
    'Planned labor assignments and estimated effort for a work order.';

CREATE INDEX wo_labor_work_order_idx
    ON public.wo_labor (tenant_id, work_order_id, created_at ASC, id ASC);
CREATE INDEX wo_labor_employee_idx
    ON public.wo_labor (tenant_id, employee_id)
    WHERE employee_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.wo_labor');
GRANT SELECT, DELETE ON public.wo_labor TO app_runtime;
GRANT INSERT (
    work_order_id, employee_id, role_label, planned_minutes, hourly_rate, notes
) ON public.wo_labor TO app_runtime;
GRANT UPDATE (
    employee_id, role_label, planned_minutes, hourly_rate, notes, updated_at
) ON public.wo_labor TO app_runtime;


CREATE TABLE public.wo_status_history (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    work_order_id uuid        NOT NULL,
    from_status   text,
    to_status     text        NOT NULL,
    actor_user_id uuid,
    reason        text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT wo_status_history_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT wo_status_history_work_order_fk FOREIGN KEY (tenant_id, work_order_id)
        REFERENCES public.work_orders (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT wo_status_history_actor_fk FOREIGN KEY (tenant_id, actor_user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT wo_status_history_from_status_check CHECK (
        from_status IS NULL OR from_status IN ('DRAFT', 'MENUNGGU_APPROVAL', 'DISETUJUI', 'DIJADWALKAN', 'DIKERJAKAN', 'DITUNDA', 'SELESAI', 'DITUTUP')),
    CONSTRAINT wo_status_history_to_status_check CHECK (
        to_status IN ('DRAFT', 'MENUNGGU_APPROVAL', 'DISETUJUI', 'DIJADWALKAN', 'DIKERJAKAN', 'DITUNDA', 'SELESAI', 'DITUTUP')),
    CONSTRAINT wo_status_history_reason_check CHECK (char_length(reason) <= 2000)
);

COMMENT ON TABLE public.wo_status_history IS
    'Append-only history of work order status transitions.';

CREATE INDEX wo_status_history_work_order_idx
    ON public.wo_status_history (tenant_id, work_order_id, created_at ASC, id ASC);
CREATE INDEX wo_status_history_actor_idx
    ON public.wo_status_history (tenant_id, actor_user_id)
    WHERE actor_user_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.wo_status_history');
GRANT SELECT ON public.wo_status_history TO app_runtime;
GRANT INSERT (work_order_id, from_status, to_status, actor_user_id, reason)
    ON public.wo_status_history TO app_runtime;

-- +goose StatementBegin
CREATE FUNCTION public.wo_status_history_append_only() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    RAISE EXCEPTION 'wo_status_history is append-only'
        USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER wo_status_history_append_only
    BEFORE UPDATE OR DELETE ON public.wo_status_history
    FOR EACH ROW EXECUTE FUNCTION public.wo_status_history_append_only();
CREATE TRIGGER wo_status_history_no_truncate
    BEFORE TRUNCATE ON public.wo_status_history
    FOR EACH STATEMENT EXECUTE FUNCTION public.wo_status_history_append_only();

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP TABLE public.wo_status_history;
DROP FUNCTION public.wo_status_history_append_only();
DROP TABLE public.wo_labor;
DROP TABLE public.wo_tools;
DROP TABLE public.wo_parts;
DROP TABLE public.wo_tasks;

DROP INDEX public.work_requests_work_order_uniq;
ALTER TABLE public.work_requests NO FORCE ROW LEVEL SECURITY;
UPDATE public.work_requests SET work_order_id = NULL WHERE work_order_id IS NOT NULL;
ALTER TABLE public.work_requests FORCE ROW LEVEL SECURITY;
ALTER TABLE public.work_requests DROP CONSTRAINT work_requests_work_order_fk;

DROP TABLE public.work_orders;
