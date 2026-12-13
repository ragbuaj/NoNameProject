-- Job templates (checklist, estimated parts, tools, duration) and work order linkage (issue #26):
--   * job_templates: reusable maintenance/repair job templates per tenant (optionally scoped to an asset category);
--   * job_template_tasks, job_template_parts, job_template_tools: template line items;
--   * work_orders: optional job_template_id foreign key recording which template seeded a work order.

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE TABLE public.job_templates (
    id                         uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                  uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    code                       text        NOT NULL,
    name                       text        NOT NULL,
    description                text        NOT NULL DEFAULT '',
    category_id                uuid,
    wo_type                    text        NOT NULL DEFAULT 'MAINTENANCE',
    default_priority           text        NOT NULL DEFAULT 'MEDIUM',
    estimated_duration_minutes integer     NOT NULL DEFAULT 0,
    is_active                  boolean     NOT NULL DEFAULT true,
    version                    integer     NOT NULL DEFAULT 1,
    created_by                 uuid        NOT NULL,
    created_at                 timestamptz NOT NULL DEFAULT now(),
    updated_at                 timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT job_templates_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT job_templates_code_key UNIQUE (tenant_id, code),
    CONSTRAINT job_templates_category_fk FOREIGN KEY (tenant_id, category_id)
        REFERENCES public.asset_categories (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT job_templates_created_by_fk FOREIGN KEY (tenant_id, created_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT job_templates_code_check CHECK (btrim(code) <> '' AND char_length(code) <= 64),
    CONSTRAINT job_templates_name_check CHECK (btrim(name) <> '' AND char_length(name) <= 200),
    CONSTRAINT job_templates_description_check CHECK (char_length(description) <= 4000),
    CONSTRAINT job_templates_wo_type_check CHECK (wo_type IN ('REPAIR', 'MAINTENANCE', 'INSPECTION', 'CALIBRATION')),
    CONSTRAINT job_templates_default_priority_check CHECK (default_priority IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    CONSTRAINT job_templates_estimated_duration_check CHECK (
        estimated_duration_minutes >= 0 AND estimated_duration_minutes <= 525600),
    CONSTRAINT job_templates_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.job_templates IS
    'Reusable job templates defining standard checklists, estimated parts, tools, and duration for work orders.';

CREATE INDEX job_templates_active_name_idx
    ON public.job_templates (tenant_id, is_active DESC, name ASC, id ASC);
CREATE INDEX job_templates_category_idx
    ON public.job_templates (tenant_id, category_id)
    WHERE category_id IS NOT NULL;
CREATE INDEX job_templates_created_by_idx
    ON public.job_templates (tenant_id, created_by);

SELECT public.enable_tenant_rls('public.job_templates');
GRANT SELECT ON public.job_templates TO app_runtime;
GRANT INSERT (
    code, name, description, category_id, wo_type, default_priority,
    estimated_duration_minutes, is_active, created_by
) ON public.job_templates TO app_runtime;
GRANT UPDATE (
    code, name, description, category_id, wo_type, default_priority,
    estimated_duration_minutes, is_active, version, updated_at
) ON public.job_templates TO app_runtime;


CREATE TABLE public.job_template_tasks (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id   uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    template_id uuid        NOT NULL,
    seq         integer     NOT NULL,
    title       text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT job_template_tasks_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT job_template_tasks_template_seq_key UNIQUE (tenant_id, template_id, seq),
    CONSTRAINT job_template_tasks_template_fk FOREIGN KEY (tenant_id, template_id)
        REFERENCES public.job_templates (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT job_template_tasks_seq_check CHECK (seq >= 1),
    CONSTRAINT job_template_tasks_title_check CHECK (btrim(title) <> '' AND char_length(title) <= 200),
    CONSTRAINT job_template_tasks_description_check CHECK (char_length(description) <= 1000)
);

COMMENT ON TABLE public.job_template_tasks IS
    'Ordered checklist tasks belonging to a job template.';

SELECT public.enable_tenant_rls('public.job_template_tasks');
GRANT SELECT, DELETE ON public.job_template_tasks TO app_runtime;
GRANT INSERT (
    template_id, seq, title, description
) ON public.job_template_tasks TO app_runtime;


CREATE TABLE public.job_template_parts (
    id            uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    template_id   uuid           NOT NULL,
    part_name     text           NOT NULL,
    part_code     text           NOT NULL DEFAULT '',
    stock_item_id uuid,
    planned_qty   numeric(14, 3) NOT NULL,
    unit          text           NOT NULL DEFAULT 'pcs',
    unit_cost     numeric(18, 2) NOT NULL DEFAULT 0,
    notes         text           NOT NULL DEFAULT '',
    created_at    timestamptz    NOT NULL DEFAULT now(),
    updated_at    timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT job_template_parts_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT job_template_parts_template_fk FOREIGN KEY (tenant_id, template_id)
        REFERENCES public.job_templates (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT job_template_parts_part_name_check CHECK (btrim(part_name) <> '' AND char_length(part_name) <= 200),
    CONSTRAINT job_template_parts_part_code_check CHECK (char_length(part_code) <= 64),
    CONSTRAINT job_template_parts_planned_qty_check CHECK (planned_qty > 0),
    CONSTRAINT job_template_parts_unit_check CHECK (btrim(unit) <> '' AND char_length(unit) <= 32),
    CONSTRAINT job_template_parts_unit_cost_check CHECK (unit_cost >= 0),
    CONSTRAINT job_template_parts_notes_check CHECK (char_length(notes) <= 1000)
);

COMMENT ON TABLE public.job_template_parts IS
    'Estimated spare parts and materials belonging to a job template.';

CREATE INDEX job_template_parts_template_idx
    ON public.job_template_parts (tenant_id, template_id, created_at ASC, id ASC);

SELECT public.enable_tenant_rls('public.job_template_parts');
GRANT SELECT, DELETE ON public.job_template_parts TO app_runtime;
GRANT INSERT (
    template_id, part_name, part_code, stock_item_id,
    planned_qty, unit, unit_cost, notes
) ON public.job_template_parts TO app_runtime;


CREATE TABLE public.job_template_tools (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id   uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    template_id uuid        NOT NULL,
    tool_name   text        NOT NULL,
    planned_qty integer     NOT NULL DEFAULT 1,
    notes       text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT job_template_tools_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT job_template_tools_template_fk FOREIGN KEY (tenant_id, template_id)
        REFERENCES public.job_templates (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT job_template_tools_tool_name_check CHECK (btrim(tool_name) <> '' AND char_length(tool_name) <= 200),
    CONSTRAINT job_template_tools_planned_qty_check CHECK (planned_qty >= 1 AND planned_qty <= 10000),
    CONSTRAINT job_template_tools_notes_check CHECK (char_length(notes) <= 1000)
);

COMMENT ON TABLE public.job_template_tools IS
    'Required tools and equipment belonging to a job template.';

CREATE INDEX job_template_tools_template_idx
    ON public.job_template_tools (tenant_id, template_id, created_at ASC, id ASC);

SELECT public.enable_tenant_rls('public.job_template_tools');
GRANT SELECT, DELETE ON public.job_template_tools TO app_runtime;
GRANT INSERT (
    template_id, tool_name, planned_qty, notes
) ON public.job_template_tools TO app_runtime;


ALTER TABLE public.work_orders
    ADD COLUMN job_template_id uuid,
    ADD CONSTRAINT work_orders_job_template_fk FOREIGN KEY (tenant_id, job_template_id)
        REFERENCES public.job_templates (tenant_id, id) ON DELETE RESTRICT;

CREATE INDEX work_orders_job_template_idx
    ON public.work_orders (tenant_id, job_template_id)
    WHERE job_template_id IS NOT NULL;

GRANT INSERT (job_template_id) ON public.work_orders TO app_runtime;


-- +goose Down

SET LOCAL lock_timeout = '10s';

ALTER TABLE public.work_orders NO FORCE ROW LEVEL SECURITY;
UPDATE public.work_orders
   SET job_template_id = NULL
 WHERE job_template_id IS NOT NULL;
ALTER TABLE public.work_orders FORCE ROW LEVEL SECURITY;

DROP INDEX public.work_orders_job_template_idx;

ALTER TABLE public.work_orders
    DROP CONSTRAINT work_orders_job_template_fk,
    DROP COLUMN job_template_id;

DROP TABLE public.job_template_tools;
DROP TABLE public.job_template_parts;
DROP TABLE public.job_template_tasks;
DROP TABLE public.job_templates;
