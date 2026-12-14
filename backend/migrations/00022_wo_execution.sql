-- Work order mobile execution: checklist completion, actual parts & component events,
-- actual labor & timer, before/after photos, failure codes, and post-work condition (issue #27):
--   * work_orders: failure code hierarchy (symptom/cause/action), post-work asset condition,
--                  completion notes, started_at, completed_at;
--   * wo_parts: actual_qty, component_action (INSTALL/REMOVE), component_event_recorded;
--   * wo_labor: actual_minutes, timer_started_at;
--   * wo_photos: BEFORE/AFTER evidence photos attached to a work order.

-- +goose Up

SET LOCAL lock_timeout = '10s';

ALTER TABLE public.work_orders
    ADD COLUMN failure_symptom_id     uuid,
    ADD COLUMN failure_cause_id       uuid,
    ADD COLUMN failure_action_id      uuid,
    ADD COLUMN post_work_condition_id uuid,
    ADD COLUMN completion_notes       text NOT NULL DEFAULT '',
    ADD COLUMN started_at             timestamptz,
    ADD COLUMN completed_at           timestamptz,
    ADD CONSTRAINT work_orders_failure_symptom_fk FOREIGN KEY (tenant_id, failure_symptom_id)
        REFERENCES public.failure_codes (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT work_orders_failure_cause_fk FOREIGN KEY (tenant_id, failure_cause_id)
        REFERENCES public.failure_codes (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT work_orders_failure_action_fk FOREIGN KEY (tenant_id, failure_action_id)
        REFERENCES public.failure_codes (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT work_orders_post_work_condition_fk FOREIGN KEY (tenant_id, post_work_condition_id)
        REFERENCES public.asset_conditions (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT work_orders_completion_notes_check CHECK (char_length(completion_notes) <= 4000);

CREATE INDEX work_orders_failure_symptom_idx
    ON public.work_orders (tenant_id, failure_symptom_id)
    WHERE failure_symptom_id IS NOT NULL;
CREATE INDEX work_orders_failure_cause_idx
    ON public.work_orders (tenant_id, failure_cause_id)
    WHERE failure_cause_id IS NOT NULL;
CREATE INDEX work_orders_failure_action_idx
    ON public.work_orders (tenant_id, failure_action_id)
    WHERE failure_action_id IS NOT NULL;
CREATE INDEX work_orders_post_work_condition_idx
    ON public.work_orders (tenant_id, post_work_condition_id)
    WHERE post_work_condition_id IS NOT NULL;

GRANT INSERT (started_at) ON public.work_orders TO app_runtime;
GRANT UPDATE (
    failure_symptom_id, failure_cause_id, failure_action_id,
    post_work_condition_id, completion_notes, started_at, completed_at
) ON public.work_orders TO app_runtime;


ALTER TABLE public.wo_parts
    ADD COLUMN actual_qty               numeric(14, 3) NOT NULL DEFAULT 0,
    ADD COLUMN component_action         text,
    ADD COLUMN component_event_recorded boolean        NOT NULL DEFAULT false,
    ADD CONSTRAINT wo_parts_actual_qty_check CHECK (actual_qty >= 0),
    ADD CONSTRAINT wo_parts_component_action_check CHECK (
        component_action IS NULL OR component_action IN ('INSTALL', 'REMOVE')),
    ADD CONSTRAINT wo_parts_component_action_asset_check CHECK (
        component_action IS NULL OR asset_component_id IS NOT NULL),
    ADD CONSTRAINT wo_parts_component_event_shape_check CHECK (
        NOT component_event_recorded OR (asset_component_id IS NOT NULL AND component_action IS NOT NULL));

GRANT INSERT (actual_qty, component_action, component_event_recorded) ON public.wo_parts TO app_runtime;
GRANT UPDATE (actual_qty, component_action, component_event_recorded) ON public.wo_parts TO app_runtime;


ALTER TABLE public.wo_labor
    ADD COLUMN actual_minutes   integer NOT NULL DEFAULT 0,
    ADD COLUMN timer_started_at timestamptz,
    ADD CONSTRAINT wo_labor_actual_minutes_check CHECK (
        actual_minutes >= 0 AND actual_minutes <= 525600);

GRANT INSERT (actual_minutes, timer_started_at) ON public.wo_labor TO app_runtime;
GRANT UPDATE (actual_minutes, timer_started_at) ON public.wo_labor TO app_runtime;


CREATE TABLE public.wo_photos (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    work_order_id uuid        NOT NULL,
    phase         text        NOT NULL,
    file_name     text        NOT NULL,
    content_type  text        NOT NULL,
    size_bytes    bigint      NOT NULL,
    status        text        NOT NULL DEFAULT 'PENDING',
    uploaded_by   uuid        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT wo_photos_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT wo_photos_work_order_fk FOREIGN KEY (tenant_id, work_order_id)
        REFERENCES public.work_orders (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT wo_photos_uploaded_by_fk FOREIGN KEY (tenant_id, uploaded_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT wo_photos_phase_check CHECK (phase IN ('BEFORE', 'AFTER')),
    CONSTRAINT wo_photos_file_name_check CHECK (btrim(file_name) <> '' AND char_length(file_name) <= 100),
    CONSTRAINT wo_photos_content_type_check CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    CONSTRAINT wo_photos_size_bytes_check CHECK (size_bytes > 0 AND size_bytes <= 10485760),
    CONSTRAINT wo_photos_status_check CHECK (status IN ('PENDING', 'READY'))
);

COMMENT ON TABLE public.wo_photos IS
    'Before and after evidence photo metadata attached to work orders; object bytes are stored in object storage.';

CREATE INDEX wo_photos_wo_phase_idx
    ON public.wo_photos (tenant_id, work_order_id, phase, created_at ASC, id ASC);
CREATE INDEX wo_photos_uploaded_by_idx
    ON public.wo_photos (tenant_id, uploaded_by);

SELECT public.enable_tenant_rls('public.wo_photos');
GRANT SELECT, DELETE ON public.wo_photos TO app_runtime;
GRANT INSERT (id, work_order_id, phase, file_name, content_type, size_bytes, status, uploaded_by)
    ON public.wo_photos TO app_runtime;
GRANT UPDATE (status) ON public.wo_photos TO app_runtime;


-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP TABLE public.wo_photos;

ALTER TABLE public.wo_labor
    DROP CONSTRAINT wo_labor_actual_minutes_check,
    DROP COLUMN timer_started_at,
    DROP COLUMN actual_minutes;

ALTER TABLE public.wo_parts
    DROP CONSTRAINT wo_parts_component_event_shape_check,
    DROP CONSTRAINT wo_parts_component_action_asset_check,
    DROP CONSTRAINT wo_parts_component_action_check,
    DROP CONSTRAINT wo_parts_actual_qty_check,
    DROP COLUMN component_event_recorded,
    DROP COLUMN component_action,
    DROP COLUMN actual_qty;

DROP INDEX public.work_orders_post_work_condition_idx;
DROP INDEX public.work_orders_failure_action_idx;
DROP INDEX public.work_orders_failure_cause_idx;
DROP INDEX public.work_orders_failure_symptom_idx;

ALTER TABLE public.work_orders
    DROP CONSTRAINT work_orders_completion_notes_check,
    DROP CONSTRAINT work_orders_post_work_condition_fk,
    DROP CONSTRAINT work_orders_failure_action_fk,
    DROP CONSTRAINT work_orders_failure_cause_fk,
    DROP CONSTRAINT work_orders_failure_symptom_fk,
    DROP COLUMN completed_at,
    DROP COLUMN started_at,
    DROP COLUMN completion_notes,
    DROP COLUMN post_work_condition_id,
    DROP COLUMN failure_action_id,
    DROP COLUMN failure_cause_id,
    DROP COLUMN failure_symptom_id;
