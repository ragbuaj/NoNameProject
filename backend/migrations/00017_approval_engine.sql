-- Multi-level approval engine (issue #20, spec 3.9, 4.1, 8, ADR-0007, ADR-0009, ADR-0017):
--   * approval_rules & approval_rule_steps: configurable rule matrix and step chain;
--   * approval_delegations: time-bounded acting-on-behalf-of delegations;
--   * approval_requests & approval_request_steps: immutable submission-time snapshots;
--   * approval_actions: append-only decision and escalation trail.

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE TABLE public.approval_rules (
    id             uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id      uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    name           text           NOT NULL,
    document_type  text           NOT NULL,
    min_cost       numeric(18, 2),
    max_cost       numeric(18, 2),
    site_id        uuid,
    category_id    uuid,
    priority       text,
    priority_order integer        NOT NULL DEFAULT 100,
    is_active      boolean        NOT NULL DEFAULT true,
    version        integer        NOT NULL DEFAULT 1,
    created_by     uuid           NOT NULL,
    created_at     timestamptz    NOT NULL DEFAULT now(),
    updated_at     timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT approval_rules_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT approval_rules_site_fk FOREIGN KEY (tenant_id, site_id)
        REFERENCES public.sites (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_rules_category_fk FOREIGN KEY (tenant_id, category_id)
        REFERENCES public.asset_categories (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_rules_created_by_fk FOREIGN KEY (tenant_id, created_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_rules_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    CONSTRAINT approval_rules_document_type_check CHECK (
        document_type IN ('WORK_ORDER', 'EMERGENCY_WO', 'TRANSFER', 'STOCKTAKE_ADJUSTMENT', 'DISPOSAL')),
    CONSTRAINT approval_rules_min_cost_check CHECK (min_cost IS NULL OR min_cost >= 0),
    CONSTRAINT approval_rules_max_cost_check CHECK (max_cost IS NULL OR max_cost >= 0),
    CONSTRAINT approval_rules_cost_range_check CHECK (
        min_cost IS NULL OR max_cost IS NULL OR max_cost >= min_cost),
    CONSTRAINT approval_rules_priority_check CHECK (
        priority IS NULL OR priority IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    CONSTRAINT approval_rules_priority_order_check CHECK (priority_order BETWEEN 1 AND 10000),
    CONSTRAINT approval_rules_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.approval_rules IS
    'Configurable multi-level approval rules matched by document type, cost range, site, category, and priority.';

CREATE INDEX approval_rules_match_idx
    ON public.approval_rules (tenant_id, document_type, priority_order, created_at, id)
    WHERE is_active;
CREATE INDEX approval_rules_site_idx
    ON public.approval_rules (tenant_id, site_id)
    WHERE site_id IS NOT NULL;
CREATE INDEX approval_rules_category_idx
    ON public.approval_rules (tenant_id, category_id)
    WHERE category_id IS NOT NULL;
CREATE INDEX approval_rules_created_by_idx
    ON public.approval_rules (tenant_id, created_by);

SELECT public.enable_tenant_rls('public.approval_rules');
GRANT SELECT, DELETE ON public.approval_rules TO app_runtime;
GRANT INSERT (
    name, document_type, min_cost, max_cost, site_id, category_id,
    priority, priority_order, is_active, created_by
) ON public.approval_rules TO app_runtime;
GRANT UPDATE (
    name, document_type, min_cost, max_cost, site_id, category_id,
    priority, priority_order, is_active, version, updated_at
) ON public.approval_rules TO app_runtime;


CREATE TABLE public.approval_rule_steps (
    id                 uuid    PRIMARY KEY DEFAULT uuidv7(),
    tenant_id          uuid    NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    rule_id            uuid    NOT NULL,
    step_no            integer NOT NULL,
    approver_type      text    NOT NULL,
    role_id            uuid,
    site_mode          text,
    parent_levels      integer,
    specific_site_id   uuid,
    user_id            uuid,
    reminder_hours     integer,
    timeout_hours      integer,
    escalation_type    text    NOT NULL DEFAULT 'NEXT_STEP',
    escalation_role_id uuid,
    escalation_user_id uuid,
    CONSTRAINT approval_rule_steps_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT approval_rule_steps_rule_step_key UNIQUE (tenant_id, rule_id, step_no),
    CONSTRAINT approval_rule_steps_rule_fk FOREIGN KEY (tenant_id, rule_id)
        REFERENCES public.approval_rules (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT approval_rule_steps_role_fk FOREIGN KEY (tenant_id, role_id)
        REFERENCES public.roles (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_rule_steps_specific_site_fk FOREIGN KEY (tenant_id, specific_site_id)
        REFERENCES public.sites (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_rule_steps_user_fk FOREIGN KEY (tenant_id, user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_rule_steps_escalation_role_fk FOREIGN KEY (tenant_id, escalation_role_id)
        REFERENCES public.roles (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_rule_steps_escalation_user_fk FOREIGN KEY (tenant_id, escalation_user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_rule_steps_step_no_check CHECK (step_no BETWEEN 1 AND 20),
    CONSTRAINT approval_rule_steps_approver_type_check CHECK (approver_type IN ('ROLE', 'USER')),
    CONSTRAINT approval_rule_steps_site_mode_check CHECK (
        site_mode IS NULL OR site_mode IN ('DOCUMENT_SITE', 'PARENT_SITE', 'SPECIFIC_SITE')),
    CONSTRAINT approval_rule_steps_parent_levels_check CHECK (
        parent_levels IS NULL OR parent_levels BETWEEN 1 AND 10),
    CONSTRAINT approval_rule_steps_approver_shape_check CHECK (
        (approver_type = 'ROLE' AND role_id IS NOT NULL AND site_mode IS NOT NULL AND user_id IS NULL)
        OR (approver_type = 'USER' AND user_id IS NOT NULL AND role_id IS NULL AND site_mode IS NULL AND parent_levels IS NULL AND specific_site_id IS NULL)),
    CONSTRAINT approval_rule_steps_site_mode_shape_check CHECK (
        site_mode IS NULL
        OR (site_mode = 'DOCUMENT_SITE' AND parent_levels IS NULL AND specific_site_id IS NULL)
        OR (site_mode = 'PARENT_SITE' AND parent_levels IS NOT NULL AND specific_site_id IS NULL)
        OR (site_mode = 'SPECIFIC_SITE' AND specific_site_id IS NOT NULL AND parent_levels IS NULL)),
    CONSTRAINT approval_rule_steps_reminder_hours_check CHECK (
        reminder_hours IS NULL OR reminder_hours BETWEEN 1 AND 720),
    CONSTRAINT approval_rule_steps_timeout_hours_check CHECK (
        timeout_hours IS NULL OR timeout_hours BETWEEN 1 AND 720),
    CONSTRAINT approval_rule_steps_sla_order_check CHECK (
        reminder_hours IS NULL OR timeout_hours IS NULL OR reminder_hours < timeout_hours),
    CONSTRAINT approval_rule_steps_escalation_type_check CHECK (
        escalation_type IN ('NEXT_STEP', 'ROLE', 'USER', 'TENANT_ADMIN')),
    CONSTRAINT approval_rule_steps_escalation_shape_check CHECK (
        (escalation_type IN ('NEXT_STEP', 'TENANT_ADMIN') AND escalation_role_id IS NULL AND escalation_user_id IS NULL)
        OR (escalation_type = 'ROLE' AND escalation_role_id IS NOT NULL AND escalation_user_id IS NULL)
        OR (escalation_type = 'USER' AND escalation_user_id IS NOT NULL AND escalation_role_id IS NULL))
);

COMMENT ON TABLE public.approval_rule_steps IS
    'Ordered approver chain for an approval rule, supporting relative site hierarchy resolution and SLA escalation.';

CREATE INDEX approval_rule_steps_role_idx
    ON public.approval_rule_steps (tenant_id, role_id)
    WHERE role_id IS NOT NULL;
CREATE INDEX approval_rule_steps_specific_site_idx
    ON public.approval_rule_steps (tenant_id, specific_site_id)
    WHERE specific_site_id IS NOT NULL;
CREATE INDEX approval_rule_steps_user_idx
    ON public.approval_rule_steps (tenant_id, user_id)
    WHERE user_id IS NOT NULL;
CREATE INDEX approval_rule_steps_escalation_role_idx
    ON public.approval_rule_steps (tenant_id, escalation_role_id)
    WHERE escalation_role_id IS NOT NULL;
CREATE INDEX approval_rule_steps_escalation_user_idx
    ON public.approval_rule_steps (tenant_id, escalation_user_id)
    WHERE escalation_user_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.approval_rule_steps');
GRANT SELECT, DELETE ON public.approval_rule_steps TO app_runtime;
GRANT INSERT (
    rule_id, step_no, approver_type, role_id, site_mode, parent_levels,
    specific_site_id, user_id, reminder_hours, timeout_hours,
    escalation_type, escalation_role_id, escalation_user_id
) ON public.approval_rule_steps TO app_runtime;


CREATE TABLE public.approval_delegations (
    id                uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id         uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    delegator_user_id uuid        NOT NULL,
    delegate_user_id  uuid        NOT NULL,
    document_type     text,
    starts_at         timestamptz NOT NULL,
    ends_at           timestamptz NOT NULL,
    reason            text        NOT NULL DEFAULT '',
    status            text        NOT NULL DEFAULT 'ACTIVE',
    revoked_at        timestamptz,
    revoked_by        uuid,
    created_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT approval_delegations_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT approval_delegations_delegator_fk FOREIGN KEY (tenant_id, delegator_user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_delegations_delegate_fk FOREIGN KEY (tenant_id, delegate_user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_delegations_revoked_by_fk FOREIGN KEY (tenant_id, revoked_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_delegations_distinct_users_check CHECK (delegator_user_id <> delegate_user_id),
    CONSTRAINT approval_delegations_document_type_check CHECK (
        document_type IS NULL OR document_type IN ('WORK_ORDER', 'EMERGENCY_WO', 'TRANSFER', 'STOCKTAKE_ADJUSTMENT', 'DISPOSAL')),
    CONSTRAINT approval_delegations_period_check CHECK (ends_at > starts_at),
    CONSTRAINT approval_delegations_reason_check CHECK (length(reason) <= 500),
    CONSTRAINT approval_delegations_status_check CHECK (status IN ('ACTIVE', 'REVOKED')),
    CONSTRAINT approval_delegations_revoked_at_check CHECK ((status = 'REVOKED') = (revoked_at IS NOT NULL)),
    CONSTRAINT approval_delegations_revoked_by_check CHECK ((status = 'REVOKED') = (revoked_by IS NOT NULL))
);

COMMENT ON TABLE public.approval_delegations IS
    'Time-bounded approval delegations allowing a delegate to act on behalf of a delegator.';

CREATE INDEX approval_delegations_delegator_idx
    ON public.approval_delegations (tenant_id, delegator_user_id, created_at DESC, id DESC);
CREATE INDEX approval_delegations_delegate_idx
    ON public.approval_delegations (tenant_id, delegate_user_id, created_at DESC, id DESC);
CREATE INDEX approval_delegations_delegator_active_idx
    ON public.approval_delegations (tenant_id, delegator_user_id, starts_at, ends_at)
    WHERE status = 'ACTIVE';
CREATE INDEX approval_delegations_delegate_active_idx
    ON public.approval_delegations (tenant_id, delegate_user_id, starts_at, ends_at)
    WHERE status = 'ACTIVE';
CREATE INDEX approval_delegations_revoked_by_idx
    ON public.approval_delegations (tenant_id, revoked_by)
    WHERE revoked_by IS NOT NULL;
CREATE INDEX approval_delegations_created_idx
    ON public.approval_delegations (tenant_id, created_at DESC, id DESC);

SELECT public.enable_tenant_rls('public.approval_delegations');
GRANT SELECT ON public.approval_delegations TO app_runtime;
GRANT INSERT (
    delegator_user_id, delegate_user_id, document_type, starts_at, ends_at, reason, status
) ON public.approval_delegations TO app_runtime;
GRANT UPDATE (status, revoked_at, revoked_by) ON public.approval_delegations TO app_runtime;


CREATE TABLE public.approval_requests (
    id                uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id         uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    document_type     text           NOT NULL,
    document_id       uuid           NOT NULL,
    document_ref      text           NOT NULL DEFAULT '',
    round             integer        NOT NULL DEFAULT 1,
    -- Snapshot rule identifier without FK RESTRICT so historical requests do not block rule deletion.
    rule_id           uuid,
    rule_name         text           NOT NULL,
    company_id        uuid           NOT NULL,
    site_id           uuid           NOT NULL,
    department_id     uuid,
    category_id       uuid,
    cost              numeric(18, 2),
    priority          text,
    requester_user_id uuid           NOT NULL,
    status            text           NOT NULL DEFAULT 'PENDING',
    current_step_no   integer        NOT NULL DEFAULT 1,
    total_steps       integer        NOT NULL,
    version           integer        NOT NULL DEFAULT 1,
    submitted_at      timestamptz    NOT NULL DEFAULT now(),
    decided_at        timestamptz,
    CONSTRAINT approval_requests_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT approval_requests_doc_round_key UNIQUE (tenant_id, document_type, document_id, round),
    CONSTRAINT approval_requests_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_requests_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_requests_department_fk FOREIGN KEY (tenant_id, company_id, department_id)
        REFERENCES public.departments (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_requests_category_fk FOREIGN KEY (tenant_id, category_id)
        REFERENCES public.asset_categories (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_requests_requester_fk FOREIGN KEY (tenant_id, requester_user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_requests_document_type_check CHECK (
        document_type IN ('WORK_ORDER', 'EMERGENCY_WO', 'TRANSFER', 'STOCKTAKE_ADJUSTMENT', 'DISPOSAL')),
    CONSTRAINT approval_requests_document_ref_check CHECK (length(document_ref) <= 200),
    CONSTRAINT approval_requests_round_check CHECK (round >= 1),
    CONSTRAINT approval_requests_rule_name_check CHECK (length(btrim(rule_name)) BETWEEN 1 AND 120),
    CONSTRAINT approval_requests_cost_check CHECK (cost IS NULL OR cost >= 0),
    CONSTRAINT approval_requests_priority_check CHECK (
        priority IS NULL OR priority IN ('LOW', 'MEDIUM', 'HIGH', 'CRITICAL')),
    CONSTRAINT approval_requests_status_check CHECK (
        status IN ('PENDING', 'APPROVED', 'REJECTED', 'ESCALATED', 'CANCELLED')),
    CONSTRAINT approval_requests_current_step_check CHECK (current_step_no >= 1),
    CONSTRAINT approval_requests_total_steps_check CHECK (total_steps BETWEEN 1 AND 20),
    CONSTRAINT approval_requests_step_bounds_check CHECK (current_step_no <= total_steps),
    CONSTRAINT approval_requests_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.approval_requests IS
    'Submitted approval requests holding a snapshot of document attributes and matched rule metadata.';

CREATE UNIQUE INDEX approval_requests_active_doc_key
    ON public.approval_requests (tenant_id, document_type, document_id)
    WHERE status IN ('PENDING', 'ESCALATED');
CREATE INDEX approval_requests_status_idx
    ON public.approval_requests (tenant_id, status, submitted_at DESC, id DESC);
CREATE INDEX approval_requests_requester_idx
    ON public.approval_requests (tenant_id, requester_user_id, submitted_at DESC, id DESC);
CREATE INDEX approval_requests_company_idx
    ON public.approval_requests (tenant_id, company_id);
CREATE INDEX approval_requests_site_idx
    ON public.approval_requests (tenant_id, company_id, site_id);
CREATE INDEX approval_requests_department_idx
    ON public.approval_requests (tenant_id, company_id, department_id)
    WHERE department_id IS NOT NULL;
CREATE INDEX approval_requests_category_idx
    ON public.approval_requests (tenant_id, category_id)
    WHERE category_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.approval_requests');
GRANT SELECT ON public.approval_requests TO app_runtime;
GRANT INSERT (
    document_type, document_id, document_ref, round, rule_id, rule_name,
    company_id, site_id, department_id, category_id, cost, priority,
    requester_user_id, status, current_step_no, total_steps
) ON public.approval_requests TO app_runtime;
GRANT UPDATE (status, current_step_no, version, decided_at) ON public.approval_requests TO app_runtime;


CREATE TABLE public.approval_request_steps (
    id                 uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id          uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    request_id         uuid        NOT NULL,
    step_no            integer     NOT NULL,
    approver_type      text        NOT NULL,
    role_id            uuid,
    site_mode          text,
    parent_levels      integer,
    specific_site_id   uuid,
    user_id            uuid,
    reminder_hours     integer,
    timeout_hours      integer,
    escalation_type    text        NOT NULL DEFAULT 'NEXT_STEP',
    escalation_role_id uuid,
    escalation_user_id uuid,
    resolved_site_id   uuid,
    status             text        NOT NULL DEFAULT 'WAITING',
    activated_at       timestamptz,
    reminded_at        timestamptz,
    due_at             timestamptz,
    decided_at         timestamptz,
    CONSTRAINT approval_request_steps_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT approval_request_steps_request_step_key UNIQUE (tenant_id, request_id, step_no),
    CONSTRAINT approval_request_steps_request_fk FOREIGN KEY (tenant_id, request_id)
        REFERENCES public.approval_requests (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT approval_request_steps_step_no_check CHECK (step_no BETWEEN 1 AND 20),
    CONSTRAINT approval_request_steps_approver_type_check CHECK (approver_type IN ('ROLE', 'USER')),
    CONSTRAINT approval_request_steps_site_mode_check CHECK (
        site_mode IS NULL OR site_mode IN ('DOCUMENT_SITE', 'PARENT_SITE', 'SPECIFIC_SITE')),
    CONSTRAINT approval_request_steps_parent_levels_check CHECK (
        parent_levels IS NULL OR parent_levels BETWEEN 1 AND 10),
    CONSTRAINT approval_request_steps_approver_shape_check CHECK (
        (approver_type = 'ROLE' AND role_id IS NOT NULL AND site_mode IS NOT NULL AND user_id IS NULL)
        OR (approver_type = 'USER' AND user_id IS NOT NULL AND role_id IS NULL AND site_mode IS NULL AND parent_levels IS NULL AND specific_site_id IS NULL)),
    CONSTRAINT approval_request_steps_site_mode_shape_check CHECK (
        site_mode IS NULL
        OR (site_mode = 'DOCUMENT_SITE' AND parent_levels IS NULL AND specific_site_id IS NULL)
        OR (site_mode = 'PARENT_SITE' AND parent_levels IS NOT NULL AND specific_site_id IS NULL)
        OR (site_mode = 'SPECIFIC_SITE' AND specific_site_id IS NOT NULL AND parent_levels IS NULL)),
    CONSTRAINT approval_request_steps_reminder_hours_check CHECK (
        reminder_hours IS NULL OR reminder_hours BETWEEN 1 AND 720),
    CONSTRAINT approval_request_steps_timeout_hours_check CHECK (
        timeout_hours IS NULL OR timeout_hours BETWEEN 1 AND 720),
    CONSTRAINT approval_request_steps_sla_order_check CHECK (
        reminder_hours IS NULL OR timeout_hours IS NULL OR reminder_hours < timeout_hours),
    CONSTRAINT approval_request_steps_escalation_type_check CHECK (
        escalation_type IN ('NEXT_STEP', 'ROLE', 'USER', 'TENANT_ADMIN')),
    CONSTRAINT approval_request_steps_escalation_shape_check CHECK (
        (escalation_type IN ('NEXT_STEP', 'TENANT_ADMIN') AND escalation_role_id IS NULL AND escalation_user_id IS NULL)
        OR (escalation_type = 'ROLE' AND escalation_role_id IS NOT NULL AND escalation_user_id IS NULL)
        OR (escalation_type = 'USER' AND escalation_user_id IS NOT NULL AND escalation_role_id IS NULL)),
    CONSTRAINT approval_request_steps_status_check CHECK (
        status IN ('WAITING', 'PENDING', 'APPROVED', 'REJECTED', 'ESCALATED', 'SKIPPED_CANCELLED'))
);

COMMENT ON TABLE public.approval_request_steps IS
    'Submission-time snapshot of each approval step and its runtime SLA/decision state.';

CREATE INDEX approval_request_steps_pending_due_idx
    ON public.approval_request_steps (tenant_id, status, due_at)
    WHERE status = 'PENDING';

SELECT public.enable_tenant_rls('public.approval_request_steps');
GRANT SELECT ON public.approval_request_steps TO app_runtime;
GRANT INSERT (
    request_id, step_no, approver_type, role_id, site_mode, parent_levels,
    specific_site_id, user_id, reminder_hours, timeout_hours,
    escalation_type, escalation_role_id, escalation_user_id,
    resolved_site_id, status, activated_at, due_at
) ON public.approval_request_steps TO app_runtime;
GRANT UPDATE (
    approver_type, role_id, site_mode, parent_levels, specific_site_id, user_id,
    resolved_site_id, status, activated_at, reminded_at, due_at, decided_at
) ON public.approval_request_steps TO app_runtime;


CREATE TABLE public.approval_actions (
    id                   uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id            uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    request_id           uuid        NOT NULL,
    step_no              integer     NOT NULL,
    action               text        NOT NULL,
    actor_user_id        uuid,
    on_behalf_of_user_id uuid,
    note                 text        NOT NULL DEFAULT '',
    created_at           timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT approval_actions_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT approval_actions_request_fk FOREIGN KEY (tenant_id, request_id)
        REFERENCES public.approval_requests (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_actions_actor_fk FOREIGN KEY (tenant_id, actor_user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_actions_on_behalf_of_fk FOREIGN KEY (tenant_id, on_behalf_of_user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT approval_actions_step_no_check CHECK (step_no BETWEEN 0 AND 20),
    CONSTRAINT approval_actions_action_check CHECK (
        action IN ('SUBMITTED', 'APPROVED', 'REJECTED', 'ESCALATED', 'REMINDED', 'CANCELLED')),
    CONSTRAINT approval_actions_note_length_check CHECK (length(note) <= 2000),
    CONSTRAINT approval_actions_reject_note_check CHECK (action <> 'REJECTED' OR btrim(note) <> '')
);

COMMENT ON TABLE public.approval_actions IS
    'Append-only history of approval submissions, decisions, reminders, escalations, and cancellations.';

CREATE INDEX approval_actions_request_idx
    ON public.approval_actions (tenant_id, request_id, created_at ASC, id ASC);
CREATE INDEX approval_actions_actor_idx
    ON public.approval_actions (tenant_id, actor_user_id, created_at DESC)
    WHERE actor_user_id IS NOT NULL;
CREATE INDEX approval_actions_on_behalf_of_idx
    ON public.approval_actions (tenant_id, on_behalf_of_user_id)
    WHERE on_behalf_of_user_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.approval_actions');
GRANT SELECT ON public.approval_actions TO app_runtime;
GRANT INSERT (request_id, step_no, action, actor_user_id, on_behalf_of_user_id, note)
    ON public.approval_actions TO app_runtime;

-- +goose StatementBegin
CREATE FUNCTION public.approval_actions_append_only() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    RAISE EXCEPTION 'approval_actions is append-only'
        USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER approval_actions_append_only
    BEFORE UPDATE OR DELETE ON public.approval_actions
    FOR EACH ROW EXECUTE FUNCTION public.approval_actions_append_only();
CREATE TRIGGER approval_actions_no_truncate
    BEFORE TRUNCATE ON public.approval_actions
    FOR EACH STATEMENT EXECUTE FUNCTION public.approval_actions_append_only();

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP TABLE public.approval_actions;
DROP FUNCTION public.approval_actions_append_only();
DROP TABLE public.approval_request_steps;
DROP TABLE public.approval_requests;
DROP TABLE public.approval_delegations;
DROP TABLE public.approval_rule_steps;
DROP TABLE public.approval_rules;
