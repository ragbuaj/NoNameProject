-- Organization master data (issue #5, spec 3.1 and 8, ADR-0002, ADR-0017):
-- companies, sites (a tree of any depth inside one company), the site_paths
-- closure table, and departments.
--
-- The site tree rules live here, in the database, so no code path can skip
-- them:
--   * a parent site belongs to the same company (composite foreign key);
--   * a site cannot move under itself or one of its descendants (trigger);
--   * site_paths always matches parent_site_id (triggers, same transaction).
-- Scope "this site and everything under it" (#9, #10) reads site_paths.

-- +goose Up

CREATE TABLE public.companies (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id  uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    code       text        NOT NULL,
    name       text        NOT NULL,
    is_active  boolean     NOT NULL DEFAULT true,
    -- Optimistic locking: an update must name the version it read.
    version    integer     NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT companies_code_key UNIQUE (tenant_id, code),
    CONSTRAINT companies_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT companies_code_check CHECK (code ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$'),
    CONSTRAINT companies_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT companies_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.companies IS
    'Legal entities (PT) of a tenant. A business group has several (ADR-0002).';

SELECT public.enable_tenant_rls('public.companies');
GRANT SELECT, DELETE ON public.companies TO app_runtime;
GRANT INSERT (code, name, is_active) ON public.companies TO app_runtime;
GRANT UPDATE (code, name, is_active, version, updated_at) ON public.companies TO app_runtime;


CREATE TABLE public.sites (
    id             uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id      uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    -- Fixed at creation (no UPDATE grant): moving a site to another company
    -- would break its children's same-company parent key.
    company_id     uuid        NOT NULL,
    parent_site_id uuid,
    code           text        NOT NULL,
    name           text        NOT NULL,
    is_active      boolean     NOT NULL DEFAULT true,
    version        integer     NOT NULL DEFAULT 1,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT sites_code_key UNIQUE (tenant_id, company_id, code),
    CONSTRAINT sites_tenant_id_id_key UNIQUE (tenant_id, id),
    -- Target of the parent key below: a parent is looked up inside the
    -- child's own tenant AND company.
    CONSTRAINT sites_tenant_company_id_key UNIQUE (tenant_id, company_id, id),
    CONSTRAINT sites_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id),
    -- MATCH SIMPLE: a root site (parent_site_id NULL) skips the check.
    CONSTRAINT sites_parent_fk FOREIGN KEY (tenant_id, company_id, parent_site_id)
        REFERENCES public.sites (tenant_id, company_id, id),
    CONSTRAINT sites_not_own_parent CHECK (parent_site_id IS DISTINCT FROM id),
    CONSTRAINT sites_code_check CHECK (code ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$'),
    CONSTRAINT sites_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT sites_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.sites IS
    'Offices of a company, a tree of any depth (head office > region > branch). Parent is in the same company (ADR-0017).';

-- Children of a site (tree listing, the parent key check on delete).
CREATE INDEX sites_parent_idx ON public.sites (tenant_id, company_id, parent_site_id);

SELECT public.enable_tenant_rls('public.sites');
GRANT SELECT, DELETE ON public.sites TO app_runtime;
GRANT INSERT (company_id, parent_site_id, code, name, is_active) ON public.sites TO app_runtime;
GRANT UPDATE (parent_site_id, code, name, is_active, version, updated_at) ON public.sites TO app_runtime;


-- Closure table: one row per (ancestor, descendant) pair, including each
-- site with itself at depth 0. Written only by the triggers below.
CREATE TABLE public.site_paths (
    tenant_id     uuid    NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    ancestor_id   uuid    NOT NULL,
    descendant_id uuid    NOT NULL,
    depth         integer NOT NULL,
    -- INCLUDE depth: "descendants of X" is an index-only scan.
    CONSTRAINT site_paths_pkey PRIMARY KEY (tenant_id, ancestor_id, descendant_id) INCLUDE (depth),
    CONSTRAINT site_paths_ancestor_fk FOREIGN KEY (tenant_id, ancestor_id)
        REFERENCES public.sites (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT site_paths_descendant_fk FOREIGN KEY (tenant_id, descendant_id)
        REFERENCES public.sites (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT site_paths_depth_check CHECK (depth >= 0 AND (depth = 0) = (ancestor_id = descendant_id))
);

COMMENT ON TABLE public.site_paths IS
    'Closure table of sites.parent_site_id, kept by triggers in the same transaction. Read it for "site and its descendants".';

-- Ancestors of a site (cycle check, moves, "parent office N levels up").
CREATE INDEX site_paths_descendant_idx ON public.site_paths (tenant_id, descendant_id, depth);

SELECT public.enable_tenant_rls('public.site_paths');
-- INSERT and DELETE are needed because the triggers run as the caller (no
-- SECURITY DEFINER, docs/multi-tenancy.md). A direct write is still refused
-- by site_paths_written_by_triggers_only below; TestSitePathsMatchParents
-- checks the table stays consistent.
GRANT SELECT, INSERT, DELETE ON public.site_paths TO app_runtime;


-- Structural changes to one company's site tree run one at a time. Without
-- this, two concurrent moves (A under B, B under A) could each pass the
-- cycle check before the other commits. The lock is per company and ends
-- with the transaction; a hash collision only serializes two unrelated
-- companies, it never lets a change skip a check.
-- +goose StatementBegin
CREATE FUNCTION public.lock_site_tree(company uuid) RETURNS void
    LANGUAGE sql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
    SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('sites:' || company::text, 0));
$$;
-- +goose StatementEnd

-- Taken by the triggers below as a safety net. The application takes it
-- itself as the FIRST statement of a tree change (organization.Store),
-- before any row lock: a trigger only runs once its row is locked, so
-- relying on the trigger alone can deadlock two moves (each holds a row the
-- other's foreign key check needs). Advisory locks are re-entrant, so the
-- second call is free.
--
-- The cycle check depends on each statement seeing moves that committed
-- while it waited for the lock, which holds only under READ COMMITTED (a
-- VOLATILE function takes a fresh snapshot per statement). Other isolation
-- levels would read a snapshot from before the lock, so they are refused.
-- +goose StatementBegin
CREATE FUNCTION public.sites_lock_for_change(company uuid) RETURNS void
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

-- BEFORE INSERT/UPDATE/DELETE: take the tree lock, then refuse a parent
-- that is the site itself or one of its descendants.
-- +goose StatementBegin
CREATE FUNCTION public.sites_guard_tree() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        PERFORM public.sites_lock_for_change(OLD.company_id);
        RETURN OLD;
    END IF;

    IF TG_OP = 'UPDATE' AND NEW.company_id IS DISTINCT FROM OLD.company_id THEN
        RAISE EXCEPTION 'a site cannot move to another company'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sites_company_fixed';
    END IF;

    IF TG_OP = 'INSERT' OR NEW.parent_site_id IS DISTINCT FROM OLD.parent_site_id THEN
        PERFORM public.sites_lock_for_change(NEW.company_id);
    END IF;

    IF TG_OP = 'UPDATE' AND NEW.parent_site_id IS DISTINCT FROM OLD.parent_site_id
       AND NEW.parent_site_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM public.site_paths p
                    WHERE p.tenant_id = NEW.tenant_id
                      AND p.ancestor_id = NEW.id
                      AND p.descendant_id = NEW.parent_site_id) THEN
        RAISE EXCEPTION 'site % cannot move under its own descendant %', NEW.id, NEW.parent_site_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sites_no_cycle';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- AFTER INSERT: the site itself (depth 0) plus every ancestor of its parent.
-- +goose StatementBegin
CREATE FUNCTION public.sites_paths_insert() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    INSERT INTO public.site_paths (tenant_id, ancestor_id, descendant_id, depth)
    SELECT NEW.tenant_id, NEW.id, NEW.id, 0
    UNION ALL
    SELECT NEW.tenant_id, p.ancestor_id, NEW.id, p.depth + 1
      FROM public.site_paths p
     WHERE p.tenant_id = NEW.tenant_id AND p.descendant_id = NEW.parent_site_id;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- AFTER UPDATE OF parent_site_id: detach the moved subtree from its old
-- ancestors, then attach it under every ancestor of the new parent.
-- +goose StatementBegin
CREATE FUNCTION public.sites_paths_move() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NEW.parent_site_id IS NOT DISTINCT FROM OLD.parent_site_id THEN
        RETURN NULL;
    END IF;

    -- Checked again here: one UPDATE that moves several rows (A under B and
    -- B under A in the same statement) passes every BEFORE check, because
    -- site_paths only changes in these AFTER triggers. They run one row at
    -- a time and see the previous row's rewrite, so the second move fails.
    IF NEW.parent_site_id IS NOT NULL
       AND EXISTS (SELECT 1 FROM public.site_paths p
                    WHERE p.tenant_id = NEW.tenant_id
                      AND p.ancestor_id = NEW.id
                      AND p.descendant_id = NEW.parent_site_id) THEN
        RAISE EXCEPTION 'site % cannot move under its own descendant %', NEW.id, NEW.parent_site_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sites_no_cycle';
    END IF;

    DELETE FROM public.site_paths p
     USING public.site_paths sub, public.site_paths up
     WHERE sub.tenant_id = NEW.tenant_id AND sub.ancestor_id = NEW.id
       AND up.tenant_id = NEW.tenant_id AND up.descendant_id = NEW.id AND up.ancestor_id <> NEW.id
       AND p.tenant_id = NEW.tenant_id
       AND p.ancestor_id = up.ancestor_id
       AND p.descendant_id = sub.descendant_id;

    IF NEW.parent_site_id IS NOT NULL THEN
        INSERT INTO public.site_paths (tenant_id, ancestor_id, descendant_id, depth)
        SELECT NEW.tenant_id, up.ancestor_id, sub.descendant_id, up.depth + sub.depth + 1
          FROM public.site_paths up, public.site_paths sub
         WHERE up.tenant_id = NEW.tenant_id AND up.descendant_id = NEW.parent_site_id
           AND sub.tenant_id = NEW.tenant_id AND sub.ancestor_id = NEW.id;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- site_paths is the source of "site and its descendants" scope (#9, #10),
-- so the grant above must not let anyone write it directly: only the sites
-- triggers and the foreign key cascade (both run at trigger depth >= 1, so
-- this trigger sees depth >= 2) may change it. A stray INSERT from the app,
-- or SQL injection, is refused.
-- +goose StatementBegin
CREATE FUNCTION public.site_paths_written_by_triggers_only() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF pg_catalog.pg_trigger_depth() < 2 THEN
        RAISE EXCEPTION 'site_paths is maintained by triggers on sites; change sites.parent_site_id instead'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER site_paths_written_by_triggers_only
    BEFORE INSERT OR UPDATE OR DELETE ON public.site_paths
    FOR EACH ROW EXECUTE FUNCTION public.site_paths_written_by_triggers_only();

CREATE TRIGGER sites_guard_tree
    BEFORE INSERT OR UPDATE OR DELETE ON public.sites
    FOR EACH ROW EXECUTE FUNCTION public.sites_guard_tree();
CREATE TRIGGER sites_paths_insert
    AFTER INSERT ON public.sites
    FOR EACH ROW EXECUTE FUNCTION public.sites_paths_insert();
CREATE TRIGGER sites_paths_move
    AFTER UPDATE OF parent_site_id ON public.sites
    FOR EACH ROW EXECUTE FUNCTION public.sites_paths_move();


CREATE TABLE public.departments (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id  uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    -- Fixed at creation, like sites.company_id.
    company_id uuid        NOT NULL,
    code       text        NOT NULL,
    name       text        NOT NULL,
    is_active  boolean     NOT NULL DEFAULT true,
    version    integer     NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT departments_code_key UNIQUE (tenant_id, company_id, code),
    CONSTRAINT departments_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT departments_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id),
    CONSTRAINT departments_code_check CHECK (code ~ '^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$'),
    CONSTRAINT departments_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT departments_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.departments IS
    'Departments / cost centers of a company (spec 3.5, 8).';

SELECT public.enable_tenant_rls('public.departments');
GRANT SELECT, DELETE ON public.departments TO app_runtime;
GRANT INSERT (company_id, code, name, is_active) ON public.departments TO app_runtime;
GRANT UPDATE (code, name, is_active, version, updated_at) ON public.departments TO app_runtime;

-- +goose Down

DROP TABLE public.departments;
DROP TABLE public.site_paths;
DROP TABLE public.sites;
DROP FUNCTION public.site_paths_written_by_triggers_only();
DROP FUNCTION public.sites_paths_move();
DROP FUNCTION public.sites_paths_insert();
DROP FUNCTION public.sites_guard_tree();
DROP FUNCTION public.sites_lock_for_change(uuid);
DROP FUNCTION public.lock_site_tree(uuid);
DROP TABLE public.companies;
