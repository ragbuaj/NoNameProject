-- Location tree of a site (issue #6, spec 3.1, 3.9 and 8, ADR-0002,
-- ADR-0014). A warehouse is a location of type GUDANG, not a separate master.
-- Rules for the code that uses locations: docs/lokasi.md.
--
-- The tree rules live here so no code path can skip them:
--   * a parent location belongs to the same site (composite foreign key);
--   * a location cannot move under itself or one of its descendants, and the
--     tree is at most 16 levels deep (trigger);
--   * warehouse_location_id always names the nearest GUDANG at or above the
--     location (triggers, same transaction). Only rows where it is not NULL
--     may hold stock (#22).

-- +goose Up

CREATE TABLE public.locations (
    id                    uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id             uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    -- The site's company, kept here for scope filters. A site never changes
    -- company and a location never changes site (no UPDATE grant), and the
    -- site foreign key checks the pair.
    company_id            uuid        NOT NULL,
    site_id               uuid        NOT NULL,
    parent_location_id    uuid,
    type                  text        NOT NULL,
    -- Derived by the triggers below; whatever a writer sends is replaced.
    warehouse_location_id uuid,
    code                  text        NOT NULL,
    name                  text        NOT NULL,
    is_active             boolean     NOT NULL DEFAULT true,
    version               integer     NOT NULL DEFAULT 1,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT locations_tenant_id_id_key UNIQUE (tenant_id, id),
    -- Target of the parent key: a parent is looked up inside the child's site.
    CONSTRAINT locations_tenant_site_id_key UNIQUE (tenant_id, site_id, id),
    CONSTRAINT locations_code_key UNIQUE (tenant_id, site_id, code),
    CONSTRAINT locations_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id),
    -- MATCH SIMPLE: a root location (parent NULL) skips the check.
    CONSTRAINT locations_parent_fk FOREIGN KEY (tenant_id, site_id, parent_location_id)
        REFERENCES public.locations (tenant_id, site_id, id),
    CONSTRAINT locations_not_own_parent CHECK (parent_location_id IS DISTINCT FROM id),
    CONSTRAINT locations_type_check CHECK (type IN ('GEDUNG', 'LANTAI', 'RUANGAN', 'AREA', 'GUDANG')),
    CONSTRAINT locations_warehouse_check CHECK ((type = 'GUDANG') = (warehouse_location_id IS NOT DISTINCT FROM id)),
    CONSTRAINT locations_code_check CHECK (code ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$'),
    CONSTRAINT locations_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT locations_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.locations IS
    'Places inside a site: a tree of buildings, floors, rooms, areas and warehouses (spec 3.1, ADR-0014).';
COMMENT ON COLUMN public.locations.warehouse_location_id IS
    'Nearest GUDANG at or above this location; NULL = this location cannot hold stock.';

-- Children of a location (cascade, parent key check on delete).
CREATE INDEX locations_parent_idx ON public.locations (tenant_id, site_id, parent_location_id);
-- Foreign key check when a site is deleted.
CREATE INDEX locations_site_idx ON public.locations (tenant_id, company_id, site_id);

SELECT public.enable_tenant_rls('public.locations');
GRANT SELECT, DELETE ON public.locations TO app_runtime;
GRANT INSERT (company_id, site_id, parent_location_id, type, code, name, is_active)
    ON public.locations TO app_runtime;
-- warehouse_location_id: the cascade trigger runs as the caller. The BEFORE
-- trigger recomputes it, so a direct write cannot make it wrong.
GRANT UPDATE (parent_location_id, type, warehouse_location_id, code, name, is_active, version, updated_at)
    ON public.locations TO app_runtime;

-- Structural changes to one site's location tree run one at a time, so two
-- concurrent moves cannot each pass the cycle check, and a new child cannot
-- miss a type change above it. The application takes the lock as the first
-- statement of a change (locations.Store), before any row lock; the trigger
-- takes it again as a safety net. See sites_lock_for_change (00003) for why
-- only READ COMMITTED is accepted.
-- +goose StatementBegin
CREATE FUNCTION public.locations_lock_for_change(site uuid) RETURNS void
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

-- BEFORE: take the tree lock and derive warehouse_location_id.
-- +goose StatementBegin
CREATE FUNCTION public.locations_guard_tree() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM public.locations_lock_for_change(OLD.site_id);
        RETURN OLD;
    END IF;

    IF TG_OP = 'UPDATE' THEN
        IF NEW.site_id IS DISTINCT FROM OLD.site_id THEN
            RAISE EXCEPTION 'a location cannot move to another site'
                USING ERRCODE = 'check_violation', CONSTRAINT = 'locations_site_fixed';
        END IF;
        IF NEW.parent_location_id IS NOT DISTINCT FROM OLD.parent_location_id
           AND NEW.type = OLD.type
           AND NEW.warehouse_location_id IS NOT DISTINCT FROM OLD.warehouse_location_id THEN
            RETURN NEW;
        END IF;
    END IF;

    PERFORM public.locations_lock_for_change(NEW.site_id);
    IF NEW.type = 'GUDANG' THEN
        NEW.warehouse_location_id := NEW.id;
    ELSE
        -- NULL for a root; a parent that does not exist fails its foreign key.
        NEW.warehouse_location_id := (SELECT l.warehouse_location_id FROM public.locations l
                                       WHERE l.tenant_id = NEW.tenant_id AND l.id = NEW.parent_location_id);
        -- A parent that still names this row as its warehouse is one of its
        -- descendants (a GUDANG changing type while moving under itself).
        -- Reported here: locations_warehouse_check would fire before the
        -- AFTER cycle check.
        IF NEW.warehouse_location_id = NEW.id THEN
            RAISE EXCEPTION 'location % cannot move under its own descendant', NEW.id
                USING ERRCODE = 'check_violation', CONSTRAINT = 'locations_no_cycle';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- AFTER a new parent: no cycle, and no deeper than 16 levels. AFTER triggers
-- see every row of the statement, so one UPDATE that swaps two locations is
-- caught too. UNION (not UNION ALL) and the level bounds end the walks even
-- on a cycle.
-- +goose StatementBegin
CREATE FUNCTION public.locations_check_tree() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    cyclic boolean;
    above  integer;
    height integer;
BEGIN
    WITH RECURSIVE up (id, parent_id, level) AS (
        SELECT l.id, l.parent_location_id, 1 FROM public.locations l
         WHERE l.tenant_id = NEW.tenant_id AND l.id = NEW.parent_location_id
        UNION
        SELECT l.id, l.parent_location_id, u.level + 1
          FROM up u JOIN public.locations l ON l.tenant_id = NEW.tenant_id AND l.id = u.parent_id
         WHERE u.level <= 16
    )
    SELECT COALESCE(pg_catalog.bool_or(id = NEW.id), false), COALESCE(pg_catalog.max(level), 0)
      INTO cyclic, above FROM up;

    IF cyclic THEN
        RAISE EXCEPTION 'location % cannot move under its own descendant', NEW.id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'locations_no_cycle';
    END IF;

    -- Levels of the subtree that hangs from this location, itself included.
    WITH RECURSIVE down (id, level) AS (
        SELECT NEW.id, 1
        UNION
        SELECT l.id, d.level + 1
          FROM down d JOIN public.locations l
            ON l.tenant_id = NEW.tenant_id AND l.site_id = NEW.site_id AND l.parent_location_id = d.id
         WHERE d.level <= 16
    )
    SELECT pg_catalog.max(level) INTO height FROM down;

    IF above + height > 16 THEN
        RAISE EXCEPTION 'the location tree is limited to 16 levels'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'locations_max_depth';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- AFTER the derived warehouse changed: pass it on to the children. A GUDANG
-- child keeps itself, so its subtree is untouched. Each updated child fires
-- this again; the depth limit bounds the recursion.
-- +goose StatementBegin
CREATE FUNCTION public.locations_sync_warehouse() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    UPDATE public.locations
       SET warehouse_location_id = NEW.warehouse_location_id
     WHERE tenant_id = NEW.tenant_id AND site_id = NEW.site_id AND parent_location_id = NEW.id
       AND type <> 'GUDANG'
       AND warehouse_location_id IS DISTINCT FROM NEW.warehouse_location_id;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER locations_guard_tree
    BEFORE INSERT OR UPDATE OR DELETE ON public.locations
    FOR EACH ROW EXECUTE FUNCTION public.locations_guard_tree();
-- AFTER triggers run in name order: the cycle check before the cascade.
CREATE TRIGGER locations_1_check_insert
    AFTER INSERT ON public.locations
    FOR EACH ROW EXECUTE FUNCTION public.locations_check_tree();
CREATE TRIGGER locations_1_check_move
    AFTER UPDATE OF parent_location_id ON public.locations
    FOR EACH ROW WHEN (OLD.parent_location_id IS DISTINCT FROM NEW.parent_location_id)
    EXECUTE FUNCTION public.locations_check_tree();
-- A statement that inserts a child before its parent (explicit ids: seeds,
-- bulk loads) leaves the child without the warehouse; the parent passes it on.
CREATE TRIGGER locations_2_sync_insert
    AFTER INSERT ON public.locations
    FOR EACH ROW WHEN (NEW.warehouse_location_id IS NOT NULL)
    EXECUTE FUNCTION public.locations_sync_warehouse();
-- Not "UPDATE OF": the column is usually changed by the BEFORE trigger, not
-- named in the statement.
CREATE TRIGGER locations_2_sync_warehouse
    AFTER UPDATE ON public.locations
    FOR EACH ROW WHEN (OLD.warehouse_location_id IS DISTINCT FROM NEW.warehouse_location_id)
    EXECUTE FUNCTION public.locations_sync_warehouse();

-- +goose Down

DROP TABLE public.locations;
DROP FUNCTION public.locations_sync_warehouse();
DROP FUNCTION public.locations_check_tree();
DROP FUNCTION public.locations_guard_tree();
DROP FUNCTION public.locations_lock_for_change(uuid);
