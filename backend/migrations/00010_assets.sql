-- Assets and their component tree (issue #12, spec 3.3, 3.5, 3.6, 3.9 and 8,
-- ADR-0010). Rules: docs/aset.md.
--
--   * assets        one row per serialized unit; a component is an asset with
--                   a parent_asset_id (the tree)
--   * asset_events  append-only history: created, moved, installed, removed...
--
-- The rules that must hold whatever code writes are here:
--   * the code is unique per tenant;
--   * category, location, department, custodian, vendors and condition are
--     (tenant_id, id) foreign keys without cascade, so what an asset points
--     at cannot be deleted from under it (409 in_use in those modules);
--   * the site and company of an asset are those of its location, and a
--     component lives in the same site as its parent;
--   * the tree has no cycle and is at most 8 levels deep (triggers);
--   * events cannot be changed or deleted.

-- +goose Up

CREATE TABLE public.assets (
    id                    uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id             uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    -- Made by tenantconfig.NextAssetCode in the same transaction as the
    -- insert; never edited afterwards.
    asset_code            text        NOT NULL,
    name                  text        NOT NULL,
    -- Fixed at creation: the code is built from the category.
    category_id           uuid        NOT NULL,
    -- NULL for a top-level asset; set for a component.
    parent_asset_id       uuid,
    -- company_id and site_id are those of the location (spec 3.9: the site
    -- of an asset is the site of its location). They are columns so scope
    -- filters need no join; the two foreign keys below check the pairs.
    company_id            uuid        NOT NULL,
    site_id               uuid        NOT NULL,
    location_id           uuid        NOT NULL,
    -- The department that bears the cost (spec 3.5).
    department_id         uuid        NOT NULL,
    custodian_employee_id uuid,
    supplier_vendor_id    uuid,
    service_vendor_id     uuid,
    status                text        NOT NULL DEFAULT 'AKTIF',
    -- NULL until set: a tenant may have no conditions at all.
    condition_id          uuid,
    is_tool               boolean     NOT NULL DEFAULT false,
    -- Sensitive: asset.cost.read (spec 3.9, layer 4).
    acquisition_cost      numeric(18, 2),
    acquired_at           date,
    custom_fields         jsonb       NOT NULL DEFAULT '{}',
    version               integer     NOT NULL DEFAULT 1,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT assets_tenant_id_id_key UNIQUE (tenant_id, id),
    -- Target of the parent key: a parent is looked up inside the child's site.
    CONSTRAINT assets_tenant_site_id_key UNIQUE (tenant_id, site_id, id),
    CONSTRAINT assets_code_key UNIQUE (tenant_id, asset_code),
    CONSTRAINT assets_category_fk FOREIGN KEY (tenant_id, category_id)
        REFERENCES public.asset_categories (tenant_id, id),
    -- MATCH SIMPLE: a top-level asset (parent NULL) skips the check.
    CONSTRAINT assets_parent_fk FOREIGN KEY (tenant_id, site_id, parent_asset_id)
        REFERENCES public.assets (tenant_id, site_id, id),
    CONSTRAINT assets_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id),
    CONSTRAINT assets_location_fk FOREIGN KEY (tenant_id, site_id, location_id)
        REFERENCES public.locations (tenant_id, site_id, id),
    CONSTRAINT assets_department_fk FOREIGN KEY (tenant_id, company_id, department_id)
        REFERENCES public.departments (tenant_id, company_id, id),
    CONSTRAINT assets_custodian_fk FOREIGN KEY (tenant_id, custodian_employee_id)
        REFERENCES public.employees (tenant_id, id),
    CONSTRAINT assets_supplier_fk FOREIGN KEY (tenant_id, supplier_vendor_id)
        REFERENCES public.vendors (tenant_id, id),
    CONSTRAINT assets_service_vendor_fk FOREIGN KEY (tenant_id, service_vendor_id)
        REFERENCES public.vendors (tenant_id, id),
    CONSTRAINT assets_condition_fk FOREIGN KEY (tenant_id, condition_id)
        REFERENCES public.asset_conditions (tenant_id, id),
    CONSTRAINT assets_not_own_parent CHECK (parent_asset_id IS DISTINCT FROM id),
    CONSTRAINT assets_code_check CHECK (length(asset_code) BETWEEN 1 AND 100 AND asset_code ~ '^[A-Za-z0-9][A-Za-z0-9._/-]*$'),
    CONSTRAINT assets_name_check CHECK (
        length(name) BETWEEN 1 AND 200 AND name = btrim(name) AND position('  ' IN name) = 0),
    CONSTRAINT assets_status_check CHECK (
        status IN ('DIPESAN', 'AKTIF', 'DALAM_PERBAIKAN', 'IDLE', 'DIPINJAM', 'HILANG', 'DIHAPUSKAN')),
    CONSTRAINT assets_cost_check CHECK (acquisition_cost IS NULL OR acquisition_cost BETWEEN 0 AND 9999999999999999.99),
    CONSTRAINT assets_custom_fields_check CHECK (
        jsonb_typeof(custom_fields) = 'object' AND octet_length(custom_fields::text) <= 65536),
    CONSTRAINT assets_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.assets IS
    'Serialized assets; a component is an asset with a parent_asset_id (ADR-0010). No DELETE: an asset leaves service by status, its history stays.';

-- Foreign key checks when the target is deleted or changed, and list filters.
CREATE INDEX assets_category_idx ON public.assets (tenant_id, category_id);
CREATE INDEX assets_parent_idx ON public.assets (tenant_id, site_id, parent_asset_id);
CREATE INDEX assets_site_idx ON public.assets (tenant_id, company_id, site_id);
CREATE INDEX assets_location_idx ON public.assets (tenant_id, site_id, location_id);
CREATE INDEX assets_department_idx ON public.assets (tenant_id, company_id, department_id);
CREATE INDEX assets_custodian_idx ON public.assets (tenant_id, custodian_employee_id);
CREATE INDEX assets_supplier_idx ON public.assets (tenant_id, supplier_vendor_id);
CREATE INDEX assets_service_vendor_idx ON public.assets (tenant_id, service_vendor_id);
CREATE INDEX assets_condition_idx ON public.assets (tenant_id, condition_id);
-- Default list order.
CREATE INDEX assets_name_idx ON public.assets (tenant_id, name, id);

SELECT public.enable_tenant_rls('public.assets');
GRANT SELECT ON public.assets TO app_runtime;
-- Not granted: UPDATE (asset_code, category_id), DELETE.
GRANT INSERT (asset_code, name, category_id, parent_asset_id, company_id, site_id, location_id, department_id,
              custodian_employee_id, supplier_vendor_id, service_vendor_id, status, condition_id, is_tool,
              acquisition_cost, acquired_at, custom_fields)
    ON public.assets TO app_runtime;
GRANT UPDATE (name, parent_asset_id, company_id, site_id, location_id, department_id, custodian_employee_id,
              supplier_vendor_id, service_vendor_id, status, condition_id, is_tool, acquisition_cost,
              acquired_at, custom_fields, version, updated_at)
    ON public.assets TO app_runtime;

-- Changing the component tree of a tenant runs one at a time, so two
-- concurrent installs cannot each pass the cycle check. READ COMMITTED only:
-- a snapshot taken before the lock would not see the other change (see
-- sites_lock_for_change in 00003).
-- +goose StatementBegin
CREATE FUNCTION public.assets_lock_for_change(tenant uuid) RETURNS void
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

-- +goose StatementBegin
CREATE FUNCTION public.assets_guard_tree() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW.parent_asset_id IS NOT NULL
       AND (TG_OP = 'INSERT' OR NEW.parent_asset_id IS DISTINCT FROM OLD.parent_asset_id) THEN
        PERFORM public.assets_lock_for_change(NEW.tenant_id);
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- AFTER a new parent: no cycle, and no deeper than 8 levels. AFTER triggers
-- see every row of the statement. UNION (not UNION ALL) and the level bounds
-- end the walks even on a cycle.
-- +goose StatementBegin
CREATE FUNCTION public.assets_check_tree() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    cyclic boolean;
    above  integer;
    height integer;
BEGIN
    WITH RECURSIVE up (id, parent_id, level) AS (
        SELECT a.id, a.parent_asset_id, 1 FROM public.assets a
         WHERE a.tenant_id = NEW.tenant_id AND a.id = NEW.parent_asset_id
        UNION
        SELECT a.id, a.parent_asset_id, u.level + 1
          FROM up u JOIN public.assets a ON a.tenant_id = NEW.tenant_id AND a.id = u.parent_id
         WHERE u.level <= 8
    )
    SELECT COALESCE(pg_catalog.bool_or(id = NEW.id), false), COALESCE(pg_catalog.max(level), 0)
      INTO cyclic, above FROM up;

    IF cyclic THEN
        RAISE EXCEPTION 'asset % cannot be installed under its own component', NEW.id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'assets_no_cycle';
    END IF;

    -- Levels of the subtree that hangs from this asset, itself included.
    WITH RECURSIVE down (id, level) AS (
        SELECT NEW.id, 1
        UNION
        SELECT a.id, d.level + 1
          FROM down d JOIN public.assets a
            ON a.tenant_id = NEW.tenant_id AND a.parent_asset_id = d.id
         WHERE d.level <= 8
    )
    SELECT pg_catalog.max(level) INTO height FROM down;

    IF above + height > 8 THEN
        RAISE EXCEPTION 'the component tree is limited to 8 levels'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'assets_max_depth';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER assets_guard_tree
    BEFORE INSERT OR UPDATE OF parent_asset_id ON public.assets
    FOR EACH ROW EXECUTE FUNCTION public.assets_guard_tree();
CREATE TRIGGER assets_check_insert
    AFTER INSERT ON public.assets
    FOR EACH ROW WHEN (NEW.parent_asset_id IS NOT NULL)
    EXECUTE FUNCTION public.assets_check_tree();
CREATE TRIGGER assets_check_move
    AFTER UPDATE OF parent_asset_id ON public.assets
    FOR EACH ROW WHEN (NEW.parent_asset_id IS NOT NULL AND OLD.parent_asset_id IS DISTINCT FROM NEW.parent_asset_id)
    EXECUTE FUNCTION public.assets_check_tree();

-- History of an asset, oldest first by (occurred_at, id). Append-only: the
-- application has INSERT and SELECT only, and the trigger below stops the
-- table owner too. The payload holds ids and codes of the things involved,
-- never the acquisition cost or personal data.
CREATE TABLE public.asset_events (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    asset_id      uuid        NOT NULL,
    type          text        NOT NULL,
    actor_user_id uuid        NOT NULL,
    occurred_at   timestamptz NOT NULL DEFAULT now(),
    data          jsonb       NOT NULL DEFAULT '{}',
    CONSTRAINT asset_events_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id),
    CONSTRAINT asset_events_actor_fk FOREIGN KEY (tenant_id, actor_user_id)
        REFERENCES public.users (tenant_id, id),
    CONSTRAINT asset_events_type_check CHECK (
        type IN ('CREATED', 'UPDATED', 'MOVED', 'INSTALLED', 'REMOVED', 'CONDITION_CHANGED',
                 'STATUS_CHANGED', 'CUSTODIAN_CHANGED')),
    CONSTRAINT asset_events_data_check CHECK (
        jsonb_typeof(data) = 'object' AND octet_length(data::text) <= 8192)
);

CREATE INDEX asset_events_asset_idx ON public.asset_events (tenant_id, asset_id, occurred_at, id);
CREATE INDEX asset_events_actor_idx ON public.asset_events (tenant_id, actor_user_id);

SELECT public.enable_tenant_rls('public.asset_events');
GRANT SELECT ON public.asset_events TO app_runtime;
GRANT INSERT (asset_id, type, actor_user_id, data) ON public.asset_events TO app_runtime;

-- +goose StatementBegin
CREATE FUNCTION public.asset_events_append_only() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    RAISE EXCEPTION 'asset_events is append-only'
        USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER asset_events_append_only
    BEFORE UPDATE OR DELETE ON public.asset_events
    FOR EACH ROW EXECUTE FUNCTION public.asset_events_append_only();
CREATE TRIGGER asset_events_no_truncate
    BEFORE TRUNCATE ON public.asset_events
    FOR EACH STATEMENT EXECUTE FUNCTION public.asset_events_append_only();

-- +goose Down

DROP TABLE public.asset_events;
DROP FUNCTION public.asset_events_append_only();
DROP TABLE public.assets;
DROP FUNCTION public.assets_check_tree();
DROP FUNCTION public.assets_guard_tree();
DROP FUNCTION public.assets_lock_for_change(uuid);
