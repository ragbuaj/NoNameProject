-- Schema and function hardening from Phase 1 audit:
--   * missing foreign-key indexes on onboarding_invitations, attachments,
--     asset_meters, and meter_readings;
--   * query-aligned indexes on assets, employees, locations, audit_log,
--     onboarding_invitations, and users (generated lower(email) column);
--   * cross-tenant advisory lock guards on assets_lock_for_change,
--     sites_lock_for_change, and locations_lock_for_change, plus revoking
--     PUBLIC execute on lock_site_tree;
--   * status/timestamp consistency CHECK constraints on onboarding_invitations.

-- +goose Up

SET LOCAL lock_timeout = '10s';

-- Missing foreign-key indexes.
CREATE INDEX onboarding_invitations_company_idx
    ON public.onboarding_invitations (tenant_id, company_id)
    WHERE company_id IS NOT NULL;
CREATE INDEX onboarding_invitations_site_idx
    ON public.onboarding_invitations (tenant_id, company_id, site_id)
    WHERE site_id IS NOT NULL;
CREATE INDEX onboarding_invitations_department_idx
    ON public.onboarding_invitations (tenant_id, company_id, department_id)
    WHERE department_id IS NOT NULL;
CREATE INDEX onboarding_invitations_invited_by_idx
    ON public.onboarding_invitations (tenant_id, invited_by);
CREATE INDEX onboarding_invitations_revoked_by_idx
    ON public.onboarding_invitations (tenant_id, revoked_by)
    WHERE revoked_by IS NOT NULL;
CREATE INDEX attachments_uploader_idx
    ON public.attachments (tenant_id, uploaded_by);
CREATE INDEX asset_meters_creator_idx
    ON public.asset_meters (tenant_id, created_by);
CREATE INDEX meter_readings_recorder_idx
    ON public.meter_readings (tenant_id, recorded_by);

-- Query-aligned scope and tree indexes.
CREATE INDEX assets_parent_component_idx
    ON public.assets (tenant_id, parent_asset_id)
    WHERE parent_asset_id IS NOT NULL;
CREATE INDEX employees_site_scope_idx
    ON public.employees (tenant_id, site_id);
CREATE INDEX employees_dept_scope_idx
    ON public.employees (tenant_id, department_id);
CREATE INDEX assets_dept_scope_idx
    ON public.assets (tenant_id, department_id);

-- Cross-tenant advisory lock guards.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.assets_lock_for_change(tenant uuid) RETURNS void
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF tenant IS NULL THEN
        RAISE EXCEPTION 'assets_lock_for_change needs a tenant'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    IF tenant IS DISTINCT FROM public.current_tenant_id() AND NOT public.caller_owns('public.tenants'::regclass) THEN
        RAISE EXCEPTION 'assets_lock_for_change: not the tenant of this transaction'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF pg_catalog.current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'asset tree changes must run in READ COMMITTED'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('assets:' || tenant::text, 0));
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.sites_lock_for_change(company uuid) RETURNS void
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t uuid;
BEGIN
    IF company IS NULL THEN
        RAISE EXCEPTION 'sites_lock_for_change needs a company'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    t := public.current_tenant_id();
    IF t IS NULL AND NOT public.caller_owns('public.tenants'::regclass) THEN
        RAISE EXCEPTION 'sites_lock_for_change needs a tenant context'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF pg_catalog.current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'site tree changes must run in READ COMMITTED'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    IF t IS NULL THEN
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('sites:' || company::text, 0));
    ELSE
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('sites:' || t::text || ':' || company::text, 0));
    END IF;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.locations_lock_for_change(site uuid) RETURNS void
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t uuid;
BEGIN
    IF site IS NULL THEN
        RAISE EXCEPTION 'locations_lock_for_change needs a site'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    t := public.current_tenant_id();
    IF t IS NULL AND NOT public.caller_owns('public.tenants'::regclass) THEN
        RAISE EXCEPTION 'locations_lock_for_change needs a tenant context'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF pg_catalog.current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'location tree changes must run in READ COMMITTED'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    IF t IS NULL THEN
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('locations:' || site::text, 0));
    ELSE
        PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('locations:' || t::text || ':' || site::text, 0));
    END IF;
END;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION public.lock_site_tree(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION public.assets_lock_for_change(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.assets_lock_for_change(uuid) TO app_runtime;
REVOKE ALL ON FUNCTION public.sites_lock_for_change(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.sites_lock_for_change(uuid) TO app_runtime;
REVOKE ALL ON FUNCTION public.locations_lock_for_change(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.locations_lock_for_change(uuid) TO app_runtime;

-- Hot query indexes.
CREATE INDEX audit_log_action_idx
    ON public.audit_log (tenant_id, action, occurred_at DESC, id DESC);
DROP INDEX public.audit_log_entity_idx;
CREATE INDEX audit_log_entity_idx
    ON public.audit_log (tenant_id, entity_type, entity_id, occurred_at DESC, id DESC);
DROP INDEX public.audit_log_actor_idx;
CREATE INDEX audit_log_actor_idx
    ON public.audit_log (tenant_id, actor_user_id, occurred_at DESC, id DESC)
    WHERE actor_user_id IS NOT NULL;

DROP INDEX public.onboarding_invitations_created_idx;
CREATE INDEX onboarding_invitations_created_idx
    ON public.onboarding_invitations (tenant_id, created_at DESC, id DESC);

CREATE INDEX locations_warehouse_idx
    ON public.locations (tenant_id, warehouse_location_id)
    WHERE warehouse_location_id IS NOT NULL;

ALTER TABLE public.users
    ADD COLUMN email_key text GENERATED ALWAYS AS (lower(email)) STORED;
CREATE INDEX users_email_key_active_idx
    ON public.users (tenant_id, email_key)
    WHERE status = 'active' AND email_key IS NOT NULL;

-- Onboarding invitation state integrity constraints.
ALTER TABLE public.onboarding_invitations
    ADD CONSTRAINT onboarding_invitations_accepted_check CHECK ((status = 'accepted') = (accepted_at IS NOT NULL));
ALTER TABLE public.onboarding_invitations
    ADD CONSTRAINT onboarding_invitations_revoked_by_check CHECK ((status = 'revoked') = (revoked_by IS NOT NULL));

-- +goose Down

SET LOCAL lock_timeout = '10s';

ALTER TABLE public.onboarding_invitations
    DROP CONSTRAINT onboarding_invitations_revoked_by_check,
    DROP CONSTRAINT onboarding_invitations_accepted_check;

DROP INDEX public.users_email_key_active_idx;
ALTER TABLE public.users DROP COLUMN email_key;

DROP INDEX public.locations_warehouse_idx;

DROP INDEX public.onboarding_invitations_created_idx;
CREATE INDEX onboarding_invitations_created_idx
    ON public.onboarding_invitations (tenant_id, created_at DESC);

DROP INDEX public.audit_log_actor_idx;
CREATE INDEX audit_log_actor_idx
    ON public.audit_log (tenant_id, actor_user_id, occurred_at DESC);
DROP INDEX public.audit_log_entity_idx;
CREATE INDEX audit_log_entity_idx
    ON public.audit_log (tenant_id, entity_type, entity_id, occurred_at DESC);
DROP INDEX public.audit_log_action_idx;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.locations_lock_for_change(site uuid) RETURNS void
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF pg_catalog.current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'location tree changes must run in READ COMMITTED'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('locations:' || site::text, 0));
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.sites_lock_for_change(company uuid) RETURNS void
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF pg_catalog.current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'site tree changes must run in READ COMMITTED'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    PERFORM public.lock_site_tree(company);
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION public.assets_lock_for_change(tenant uuid) RETURNS void
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF pg_catalog.current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'asset tree changes must run in READ COMMITTED'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('assets:' || tenant::text, 0));
END;
$$;
-- +goose StatementEnd

GRANT EXECUTE ON FUNCTION public.locations_lock_for_change(uuid) TO PUBLIC;
GRANT EXECUTE ON FUNCTION public.sites_lock_for_change(uuid) TO PUBLIC;
GRANT EXECUTE ON FUNCTION public.assets_lock_for_change(uuid) TO PUBLIC;
GRANT EXECUTE ON FUNCTION public.lock_site_tree(uuid) TO PUBLIC;

DROP INDEX public.assets_dept_scope_idx;
DROP INDEX public.employees_dept_scope_idx;
DROP INDEX public.employees_site_scope_idx;
DROP INDEX public.assets_parent_component_idx;

DROP INDEX public.meter_readings_recorder_idx;
DROP INDEX public.asset_meters_creator_idx;
DROP INDEX public.attachments_uploader_idx;
DROP INDEX public.onboarding_invitations_revoked_by_idx;
DROP INDEX public.onboarding_invitations_invited_by_idx;
DROP INDEX public.onboarding_invitations_department_idx;
DROP INDEX public.onboarding_invitations_site_idx;
DROP INDEX public.onboarding_invitations_company_idx;
