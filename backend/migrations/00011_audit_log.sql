-- Audit log (issue #13, spec 9, docs/riwayat-audit.md).
--
-- One row per change that matters for accountability: who (actor), what
-- (action), on which record (entity), and a small payload. It is written in
-- the same transaction as the change, so a change cannot exist without its
-- row and a rolled-back change leaves none.
--
-- Append-only, enforced here and not in code:
--   * app_runtime has SELECT and INSERT only (no UPDATE, no DELETE);
--   * triggers refuse UPDATE, DELETE and TRUNCATE for everybody, the table
--     owner included (the same guard asset_events has, 00010).
--
-- The payload holds ids, codes and the names of changed fields. It never
-- holds personal or sensitive values (vendor contact, tax id, cost); the
-- Go helper internal/db/audit refuses those keys, and the size is capped here.

-- +goose Up

CREATE TABLE public.audit_log (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    -- NULL = the platform itself (e.g. the bootstrap of a first admin). No
    -- foreign key on purpose: the trail must outlive the user row.
    actor_user_id uuid,
    -- 'role.created', 'asset.updated', ... lower case, noun.verb.
    action        text        NOT NULL,
    entity_type   text        NOT NULL,
    entity_id     uuid,
    occurred_at   timestamptz NOT NULL DEFAULT now(),
    data          jsonb       NOT NULL DEFAULT '{}',
    CONSTRAINT audit_log_action_check CHECK (action ~ '^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$' AND length(action) <= 100),
    CONSTRAINT audit_log_entity_type_check CHECK (entity_type ~ '^[a-z][a-z0-9_]*$' AND length(entity_type) <= 60),
    CONSTRAINT audit_log_data_check CHECK (
        jsonb_typeof(data) = 'object' AND octet_length(data::text) <= 8192)
);

COMMENT ON TABLE public.audit_log IS
    'Append-only audit trail, written in the transaction of the change it describes. No personal or sensitive values in data.';

-- Newest first for a tenant, and the trail of one record.
CREATE INDEX audit_log_time_idx ON public.audit_log (tenant_id, occurred_at DESC, id DESC);
CREATE INDEX audit_log_entity_idx ON public.audit_log (tenant_id, entity_type, entity_id, occurred_at DESC);
CREATE INDEX audit_log_actor_idx ON public.audit_log (tenant_id, actor_user_id, occurred_at DESC);

SELECT public.enable_tenant_rls('public.audit_log');
GRANT SELECT ON public.audit_log TO app_runtime;
GRANT INSERT (actor_user_id, action, entity_type, entity_id, data) ON public.audit_log TO app_runtime;

-- +goose StatementBegin
CREATE FUNCTION public.audit_log_append_only() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    RAISE EXCEPTION 'audit_log is append-only'
        USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER audit_log_append_only
    BEFORE UPDATE OR DELETE ON public.audit_log
    FOR EACH ROW EXECUTE FUNCTION public.audit_log_append_only();
CREATE TRIGGER audit_log_no_truncate
    BEFORE TRUNCATE ON public.audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION public.audit_log_append_only();

-- +goose Down

DROP TABLE public.audit_log;
DROP FUNCTION public.audit_log_append_only();
