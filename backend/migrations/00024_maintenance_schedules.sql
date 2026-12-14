-- Preventive maintenance schedules: time-based (fixed/floating) and meter-based (issue #29).

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE TABLE public.maintenance_schedules (
    id                   uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id            uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    code                 text           NOT NULL,
    name                 text           NOT NULL,
    description          text           NOT NULL DEFAULT '',
    target_type          text           NOT NULL,
    asset_id             uuid,
    category_id          uuid,
    site_id              uuid,
    department_id        uuid,
    job_template_id      uuid           NOT NULL,
    trigger_type         text           NOT NULL,
    interval_value       integer,
    interval_unit        text,
    lead_days            integer        NOT NULL DEFAULT 7,
    anchor_date          date,
    next_due_date        date,
    last_completed_at    timestamptz,
    meter_id             uuid,
    meter_name           text           NOT NULL DEFAULT '',
    meter_unit           text           NOT NULL DEFAULT '',
    meter_interval       numeric(14, 2),
    meter_lead           numeric(14, 2) NOT NULL DEFAULT 0,
    last_meter_value     numeric(14, 2),
    next_due_meter       numeric(14, 2),
    priority             text           NOT NULL DEFAULT 'MEDIUM',
    assigned_employee_id uuid,
    vendor_id            uuid,
    is_active            boolean        NOT NULL DEFAULT true,
    version              integer        NOT NULL DEFAULT 1,
    created_by           uuid           NOT NULL,
    created_at           timestamptz    NOT NULL DEFAULT now(),
    updated_at           timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT maintenance_schedules_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT maintenance_schedules_code_key UNIQUE (tenant_id, code),
    CONSTRAINT maintenance_schedules_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT maintenance_schedules_category_fk FOREIGN KEY (tenant_id, category_id)
        REFERENCES public.asset_categories (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT maintenance_schedules_site_fk FOREIGN KEY (tenant_id, site_id)
        REFERENCES public.sites (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT maintenance_schedules_department_fk FOREIGN KEY (tenant_id, department_id)
        REFERENCES public.departments (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT maintenance_schedules_job_template_fk FOREIGN KEY (tenant_id, job_template_id)
        REFERENCES public.job_templates (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT maintenance_schedules_meter_fk FOREIGN KEY (tenant_id, meter_id)
        REFERENCES public.asset_meters (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT maintenance_schedules_assigned_employee_fk FOREIGN KEY (tenant_id, assigned_employee_id)
        REFERENCES public.employees (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT maintenance_schedules_vendor_fk FOREIGN KEY (tenant_id, vendor_id)
        REFERENCES public.vendors (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT maintenance_schedules_created_by_fk FOREIGN KEY (tenant_id, created_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT maintenance_schedules_code_check CHECK (
        btrim(code) <> '' AND char_length(code) <= 64),
    CONSTRAINT maintenance_schedules_name_check CHECK (
        btrim(name) <> '' AND char_length(name) <= 200),
    CONSTRAINT maintenance_schedules_description_check CHECK (
        char_length(description) <= 4000),
    CONSTRAINT maintenance_schedules_target_type_check CHECK (
        target_type IN ('ASSET', 'CATEGORY')),
    CONSTRAINT maintenance_schedules_target_shape_check CHECK (
        (target_type = 'ASSET'
            AND asset_id IS NOT NULL
            AND category_id IS NULL
            AND site_id IS NOT NULL
            AND department_id IS NOT NULL)
        OR
        (target_type = 'CATEGORY'
            AND category_id IS NOT NULL
            AND asset_id IS NULL
            AND site_id IS NULL
            AND department_id IS NULL)),
    CONSTRAINT maintenance_schedules_trigger_type_check CHECK (
        trigger_type IN ('TIME_FIXED', 'TIME_FLOATING', 'METER')),
    CONSTRAINT maintenance_schedules_time_trigger_shape_check CHECK (
        (trigger_type IN ('TIME_FIXED', 'TIME_FLOATING')
            AND interval_value BETWEEN 1 AND 3650
            AND interval_unit IN ('DAY', 'MONTH')
            AND anchor_date IS NOT NULL
            AND next_due_date IS NOT NULL
            AND meter_id IS NULL
            AND meter_interval IS NULL)
        OR
        (trigger_type = 'METER'
            AND interval_value IS NULL
            AND interval_unit IS NULL
            AND anchor_date IS NULL
            AND next_due_date IS NULL
            AND meter_interval IS NOT NULL
            AND meter_interval > 0
            AND meter_lead >= 0
            AND ((target_type = 'ASSET' AND meter_id IS NOT NULL)
                OR (target_type = 'CATEGORY'
                    AND meter_id IS NULL
                    AND btrim(meter_name) <> ''
                    AND btrim(meter_unit) <> '')))),
    CONSTRAINT maintenance_schedules_lead_days_check CHECK (
        lead_days BETWEEN 0 AND 365),
    CONSTRAINT maintenance_schedules_priority_check CHECK (
        priority IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    CONSTRAINT maintenance_schedules_version_check CHECK (
        version >= 1)
);

COMMENT ON TABLE public.maintenance_schedules IS
    'Preventive maintenance schedules triggered by fixed time, floating time, or asset meter usage.';

CREATE INDEX maintenance_schedules_active_due_idx
    ON public.maintenance_schedules (tenant_id, is_active DESC, next_due_date ASC NULLS LAST, id ASC);
CREATE INDEX maintenance_schedules_asset_idx
    ON public.maintenance_schedules (tenant_id, asset_id)
    WHERE asset_id IS NOT NULL;
CREATE INDEX maintenance_schedules_category_idx
    ON public.maintenance_schedules (tenant_id, category_id)
    WHERE category_id IS NOT NULL;
CREATE INDEX maintenance_schedules_template_idx
    ON public.maintenance_schedules (tenant_id, job_template_id);
CREATE INDEX maintenance_schedules_meter_idx
    ON public.maintenance_schedules (tenant_id, meter_id)
    WHERE meter_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.maintenance_schedules');
GRANT SELECT ON public.maintenance_schedules TO app_runtime;
GRANT INSERT (
    code, name, description, target_type, asset_id, category_id, site_id, department_id,
    job_template_id, trigger_type, interval_value, interval_unit, lead_days,
    anchor_date, next_due_date, last_completed_at,
    meter_id, meter_name, meter_unit, meter_interval, meter_lead, last_meter_value, next_due_meter,
    priority, assigned_employee_id, vendor_id, is_active, created_by
) ON public.maintenance_schedules TO app_runtime;
GRANT UPDATE (
    code, name, description, target_type, asset_id, category_id, site_id, department_id,
    job_template_id, trigger_type, interval_value, interval_unit, lead_days,
    anchor_date, next_due_date, last_completed_at,
    meter_id, meter_name, meter_unit, meter_interval, meter_lead, last_meter_value, next_due_meter,
    priority, assigned_employee_id, vendor_id, is_active, version, updated_at
) ON public.maintenance_schedules TO app_runtime;

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP TABLE public.maintenance_schedules;
