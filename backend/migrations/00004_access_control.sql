-- Roles and permissions (issue #9, spec 3.9 and 8, ADR-0015, ADR-0016,
-- ADR-0017).
--
--   * permissions: the system catalog, the same for every tenant. Read-only
--     for the app; it changes only through migrations, and its Go mirror
--     (internal/authz/catalog.go) is checked against it by a test.
--   * roles: per tenant. The seven built-in roles of spec 3.9 are created
--     for every tenant (trigger on tenants plus a backfill below) and are
--     locked: only the table owner (migrations) may change them.
--   * role_permissions: which permissions a role holds, each with a data
--     scope ALL or OWN ("only my own records").
--   * user_role_assignments: a role given to a user at a scope (whole
--     tenant, one company, or one site with or without its descendants),
--     optionally narrowed to a department.
--
-- Rules that depend on who is acting (no escalation, sensitive permissions
-- only tenant-wide, at least one Admin Tenant) are enforced by
-- internal/db/access under public.lock_tenant_authz(); the database also
-- enforces the structural rules plus "sensitive only tenant-wide" and
-- "at least one active Admin Tenant" with triggers.

-- +goose Up

-- departments and tenants are altered below (ACCESS EXCLUSIVE until
-- commit); give up rather than queue behind long transactions.
SET LOCAL lock_timeout = '10s';

CREATE TABLE public.permissions (
    -- resource.action, e.g. asset.read, wo.execute, stock.adjust.request
    code           text    PRIMARY KEY,
    -- The permission can be limited to the caller's own records (OWN).
    has_data_scope boolean NOT NULL,
    -- Only allowed in assignments that cover the whole tenant.
    is_sensitive   boolean NOT NULL,
    CONSTRAINT permissions_code_check CHECK (code ~ '^[a-z][a-z_]*(\.[a-z][a-z_]*){1,3}$')
);

COMMENT ON TABLE public.permissions IS
    'System permission catalog, shared by all tenants. Changed only by migrations; mirrored in internal/authz/catalog.go.';

INSERT INTO public.permissions (code, has_data_scope, is_sensitive) VALUES
    ('asset.read',             true,  false),
    ('asset.cost.read',        false, false),
    ('asset.manage',           false, false),
    ('asset.transfer.request', true,  false),
    ('asset.disposal.request', true,  false),
    ('damage_report.create',   false, false),
    ('wo.read',                true,  false),
    ('wo.create',              false, false),
    ('wo.execute',             true,  false),
    ('stock.move',             false, false),
    ('stock.adjust',           false, false),
    ('stock.adjust.request',   false, false),
    ('stocktake.manage',       false, false),
    ('stocktake.count',        false, false),
    ('pm.manage',              false, false),
    ('org.read',               false, false),
    ('org.manage',             false, false),
    ('masterdata.manage',      false, false),
    ('location.manage',        false, false),
    ('user.manage',            false, true),
    ('role.manage',            false, true),
    ('approval_rule.manage',   false, true),
    ('tenant.settings.manage', false, true);

-- Not tenant data, so no RLS; allow-listed as a read-only global catalog in
-- TestEveryTableIsTenantIsolated.
GRANT SELECT ON public.permissions TO app_runtime;


-- Every role/assignment change of a tenant runs one at a time, so the rules
-- that read other rows (sensitive permissions vs. assignment scope, at
-- least one Admin Tenant) cannot be raced past by two concurrent requests.
-- internal/db/access takes it as the first statement of each write; the
-- triggers below take it too (advisory locks are re-entrant).
--
-- Lock order: this lock before the site tree lock (lock_site_tree), never
-- the other way round. Like sites_lock_for_change it needs READ COMMITTED,
-- so a check after the lock sees changes committed while waiting.
-- +goose StatementBegin
CREATE FUNCTION public.lock_tenant_authz(t uuid) RETURNS void
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF t IS NULL THEN
        RAISE EXCEPTION 'lock_tenant_authz needs a tenant'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    -- Only the tenant of this transaction (the owner, for platform work,
    -- may name any): the app cannot hold another tenant's lock.
    IF t IS DISTINCT FROM public.current_tenant_id() AND NOT public.caller_owns('public.tenants'::regclass) THEN
        RAISE EXCEPTION 'lock_tenant_authz: not the tenant of this transaction'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF pg_catalog.current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'role and assignment changes must run in READ COMMITTED'
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    PERFORM pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('authz:' || t::text, 0));
END;
$$;
-- +goose StatementEnd


CREATE TABLE public.roles (
    id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id   uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    -- NULL for custom roles. Set only by public.create_builtin_roles (the
    -- app has no grant on this column).
    builtin_key text,
    version     integer     NOT NULL DEFAULT 1,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT roles_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT roles_builtin_key_key UNIQUE (tenant_id, builtin_key),
    CONSTRAINT roles_builtin_key_check CHECK (builtin_key IS NULL OR builtin_key IN (
        'tenant_admin', 'site_manager', 'supervisor', 'technician',
        'warehouse_clerk', 'stocktake_clerk', 'viewer')),
    CONSTRAINT roles_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    CONSTRAINT roles_description_check CHECK (length(description) <= 500),
    CONSTRAINT roles_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.roles IS
    'Roles of a tenant: the seven locked built-in roles (builtin_key) plus custom roles (ADR-0015).';

-- Names are unique per tenant regardless of case ("Teknisi" vs "teknisi").
CREATE UNIQUE INDEX roles_name_key ON public.roles (tenant_id, lower(name));

SELECT public.enable_tenant_rls('public.roles');
GRANT SELECT, DELETE ON public.roles TO app_runtime;
GRANT INSERT (name, description) ON public.roles TO app_runtime;
GRANT UPDATE (name, description, version, updated_at) ON public.roles TO app_runtime;


CREATE TABLE public.role_permissions (
    tenant_id       uuid NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    role_id         uuid NOT NULL,
    permission_code text NOT NULL REFERENCES public.permissions (code),
    -- ALL = every record in the assignment's scope; OWN = only records that
    -- belong to the user (assigned WO, own report, custody asset).
    data_scope      text NOT NULL DEFAULT 'ALL',
    CONSTRAINT role_permissions_pkey PRIMARY KEY (tenant_id, role_id, permission_code),
    CONSTRAINT role_permissions_role_fk FOREIGN KEY (tenant_id, role_id)
        REFERENCES public.roles (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT role_permissions_data_scope_check CHECK (data_scope IN ('ALL', 'OWN'))
);

COMMENT ON TABLE public.role_permissions IS
    'Permissions of a role, each with a data scope ALL or OWN (OWN only for permissions with has_data_scope).';

-- Serves the key from permissions(code) when a later migration renames or
-- removes a catalog entry.
CREATE INDEX role_permissions_code_idx ON public.role_permissions (permission_code);

SELECT public.enable_tenant_rls('public.role_permissions');
GRANT SELECT, DELETE ON public.role_permissions TO app_runtime;
GRANT INSERT (role_id, permission_code, data_scope) ON public.role_permissions TO app_runtime;
GRANT UPDATE (data_scope) ON public.role_permissions TO app_runtime;


-- True when the caller is (a member of) the owner of tbl: migrations and
-- platform operations. app_runtime never is (db.Ping refuses such a login),
-- so this is what keeps built-in roles locked for the application.
-- +goose StatementBegin
CREATE FUNCTION public.caller_owns(tbl regclass) RETURNS boolean
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
AS $$
    SELECT pg_catalog.pg_has_role(current_user, c.relowner, 'MEMBER')
      FROM pg_catalog.pg_class c
     WHERE c.oid = tbl
$$;
-- +goose StatementEnd

-- Built-in roles cannot be renamed or deleted by the application.
-- +goose StatementBegin
CREATE FUNCTION public.roles_guard_builtin() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF OLD.builtin_key IS NOT NULL AND NOT public.caller_owns(TG_RELID::regclass) THEN
        RAISE EXCEPTION 'built-in role % is locked; duplicate it to customize', OLD.builtin_key
            USING ERRCODE = 'insufficient_privilege', CONSTRAINT = 'roles_builtin_locked';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER roles_guard_builtin
    BEFORE UPDATE OR DELETE ON public.roles
    FOR EACH ROW EXECUTE FUNCTION public.roles_guard_builtin();

-- The permissions of a built-in role are locked too, and OWN is accepted
-- only for permissions that have a data scope.
-- +goose StatementBegin
CREATE FUNCTION public.role_permissions_guard() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NOT public.caller_owns(TG_RELID::regclass) THEN
        IF TG_OP <> 'INSERT' AND EXISTS (
               SELECT 1 FROM public.roles r
                WHERE r.tenant_id = OLD.tenant_id AND r.id = OLD.role_id
                  AND r.builtin_key IS NOT NULL) THEN
            RAISE EXCEPTION 'permissions of a built-in role are locked'
                USING ERRCODE = 'insufficient_privilege', CONSTRAINT = 'roles_builtin_locked';
        END IF;
        IF TG_OP <> 'DELETE' AND EXISTS (
               SELECT 1 FROM public.roles r
                WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.role_id
                  AND r.builtin_key IS NOT NULL) THEN
            RAISE EXCEPTION 'permissions of a built-in role are locked'
                USING ERRCODE = 'insufficient_privilege', CONSTRAINT = 'roles_builtin_locked';
        END IF;
    END IF;

    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    IF NEW.data_scope = 'OWN'
       AND NOT EXISTS (SELECT 1 FROM public.permissions p
                        WHERE p.code = NEW.permission_code AND p.has_data_scope) THEN
        RAISE EXCEPTION 'permission % has no data scope; only ALL is allowed', NEW.permission_code
            USING ERRCODE = 'check_violation', CONSTRAINT = 'role_permissions_own_needs_data_scope';
    END IF;
    -- A sensitive permission cannot join a role that is assigned narrower
    -- than the whole tenant (spec 3.9).
    IF EXISTS (SELECT 1 FROM public.permissions p WHERE p.code = NEW.permission_code AND p.is_sensitive) THEN
        PERFORM public.lock_tenant_authz(NEW.tenant_id);
        IF EXISTS (SELECT 1 FROM public.user_role_assignments a
                    WHERE a.tenant_id = NEW.tenant_id AND a.role_id = NEW.role_id
                      AND NOT (a.scope_type = 'TENANT' AND a.department_mode = 'ALL')) THEN
            RAISE EXCEPTION 'sensitive permission % needs every assignment of the role to cover the whole tenant', NEW.permission_code
                USING ERRCODE = 'check_violation', CONSTRAINT = 'sensitive_needs_tenant_scope';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER role_permissions_guard
    BEFORE INSERT OR UPDATE OR DELETE ON public.role_permissions
    FOR EACH ROW EXECUTE FUNCTION public.role_permissions_guard();


-- The built-in roles of spec 3.9. Called for every new tenant (trigger
-- below) and once per existing tenant by this migration. Idempotent.
-- Runs as the caller, so the caller must have app.tenant_id = t (the
-- tenants policy already requires that for inserting the tenant).
-- +goose StatementBegin
CREATE FUNCTION public.create_builtin_roles(t uuid) RETURNS void
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF t IS DISTINCT FROM public.current_tenant_id() THEN
        RAISE EXCEPTION 'create_builtin_roles(%) must run with app.tenant_id = %', t, t
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    INSERT INTO public.roles (tenant_id, builtin_key, name, description)
    VALUES
        (t, 'tenant_admin',    'Admin Tenant',   'Mengelola seluruh tenant: pengguna, role, aturan approval, dan pengaturan.'),
        (t, 'site_manager',    'Manajer Site',   'Mengelola aset, WO, stok, dan opname di site-nya.'),
        (t, 'supervisor',      'Supervisor',     'Merencanakan dan mengerjakan WO, mengelola aset dan opname.'),
        (t, 'technician',      'Teknisi',        'Mengerjakan WO yang ditugaskan kepadanya.'),
        (t, 'warehouse_clerk', 'Petugas Gudang', 'Mencatat stok masuk, keluar, dan transfer.'),
        (t, 'stocktake_clerk', 'Petugas Opname', 'Melakukan scan stock opname.'),
        (t, 'viewer',          'Viewer',         'Melihat aset dan melaporkan kerusakan.')
    ON CONFLICT (tenant_id, builtin_key) DO NOTHING;

    INSERT INTO public.role_permissions (tenant_id, role_id, permission_code, data_scope)
    SELECT t, r.id, m.code, m.data_scope
      FROM (VALUES
        -- Admin Tenant: everything except doing WO work itself (spec 3.9).
        ('tenant_admin', 'asset.read', 'ALL'), ('tenant_admin', 'asset.cost.read', 'ALL'),
        ('tenant_admin', 'asset.manage', 'ALL'), ('tenant_admin', 'asset.transfer.request', 'ALL'),
        ('tenant_admin', 'asset.disposal.request', 'ALL'), ('tenant_admin', 'damage_report.create', 'ALL'),
        ('tenant_admin', 'wo.read', 'ALL'), ('tenant_admin', 'wo.create', 'ALL'),
        ('tenant_admin', 'stock.move', 'ALL'), ('tenant_admin', 'stock.adjust', 'ALL'),
        ('tenant_admin', 'stocktake.manage', 'ALL'), ('tenant_admin', 'stocktake.count', 'ALL'),
        ('tenant_admin', 'pm.manage', 'ALL'), ('tenant_admin', 'org.read', 'ALL'),
        ('tenant_admin', 'org.manage', 'ALL'), ('tenant_admin', 'masterdata.manage', 'ALL'),
        ('tenant_admin', 'location.manage', 'ALL'), ('tenant_admin', 'user.manage', 'ALL'),
        ('tenant_admin', 'role.manage', 'ALL'), ('tenant_admin', 'approval_rule.manage', 'ALL'),
        ('tenant_admin', 'tenant.settings.manage', 'ALL'),
        -- Manajer Site: master data only for locations of its site.
        ('site_manager', 'asset.read', 'ALL'), ('site_manager', 'asset.cost.read', 'ALL'),
        ('site_manager', 'asset.manage', 'ALL'), ('site_manager', 'asset.transfer.request', 'ALL'),
        ('site_manager', 'asset.disposal.request', 'ALL'), ('site_manager', 'damage_report.create', 'ALL'),
        ('site_manager', 'wo.read', 'ALL'), ('site_manager', 'wo.create', 'ALL'),
        ('site_manager', 'stock.move', 'ALL'), ('site_manager', 'stock.adjust', 'ALL'),
        ('site_manager', 'stocktake.manage', 'ALL'), ('site_manager', 'stocktake.count', 'ALL'),
        ('site_manager', 'pm.manage', 'ALL'), ('site_manager', 'org.read', 'ALL'),
        ('site_manager', 'location.manage', 'ALL'),
        -- Supervisor
        ('supervisor', 'asset.read', 'ALL'), ('supervisor', 'asset.cost.read', 'ALL'),
        ('supervisor', 'asset.manage', 'ALL'), ('supervisor', 'asset.transfer.request', 'ALL'),
        ('supervisor', 'asset.disposal.request', 'ALL'), ('supervisor', 'damage_report.create', 'ALL'),
        ('supervisor', 'wo.read', 'ALL'), ('supervisor', 'wo.create', 'ALL'),
        ('supervisor', 'wo.execute', 'ALL'), ('supervisor', 'stocktake.manage', 'ALL'),
        ('supervisor', 'stocktake.count', 'ALL'), ('supervisor', 'pm.manage', 'ALL'),
        ('supervisor', 'org.read', 'ALL'),
        -- Teknisi: only the WOs assigned to them.
        ('technician', 'asset.read', 'ALL'), ('technician', 'damage_report.create', 'ALL'),
        ('technician', 'wo.read', 'OWN'), ('technician', 'wo.execute', 'OWN'),
        ('technician', 'org.read', 'ALL'),
        -- Petugas Gudang: stock adjustments only as a request.
        ('warehouse_clerk', 'asset.read', 'ALL'), ('warehouse_clerk', 'damage_report.create', 'ALL'),
        ('warehouse_clerk', 'stock.move', 'ALL'), ('warehouse_clerk', 'stock.adjust.request', 'ALL'),
        ('warehouse_clerk', 'stocktake.count', 'ALL'), ('warehouse_clerk', 'org.read', 'ALL'),
        -- Petugas Opname
        ('stocktake_clerk', 'asset.read', 'ALL'), ('stocktake_clerk', 'damage_report.create', 'ALL'),
        ('stocktake_clerk', 'stocktake.count', 'ALL'), ('stocktake_clerk', 'org.read', 'ALL'),
        -- Viewer
        ('viewer', 'asset.read', 'ALL'), ('viewer', 'damage_report.create', 'ALL'),
        ('viewer', 'org.read', 'ALL')
      ) AS m (builtin_key, code, data_scope)
      JOIN public.roles r ON r.tenant_id = t AND r.builtin_key = m.builtin_key
    ON CONFLICT (tenant_id, role_id, permission_code) DO NOTHING;
END;
$$;
-- +goose StatementEnd

-- Only migrations and platform operations create built-in roles.
REVOKE ALL ON FUNCTION public.create_builtin_roles(uuid) FROM PUBLIC;

-- +goose StatementBegin
CREATE FUNCTION public.tenants_create_builtin_roles() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    PERFORM public.create_builtin_roles(NEW.id);
    RETURN NULL;
END;
$$;
-- +goose StatementEnd



-- Target of the FIXED department key below: a department is looked up in
-- the assignment's own company.
ALTER TABLE public.departments
    ADD CONSTRAINT departments_tenant_company_id_key UNIQUE (tenant_id, company_id, id);

CREATE TABLE public.user_role_assignments (
    id                  uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    user_id             uuid        NOT NULL,
    role_id             uuid        NOT NULL,
    -- Organization scope (spec 8 calls it scope_type + scope_id). Kept as
    -- two typed columns so foreign keys can check them: SITE also stores
    -- the site's company, which pins a FIXED department to that company.
    scope_type          text        NOT NULL,
    company_id          uuid,
    site_id             uuid,
    -- SITE only: also every site below it (site_paths), including sites
    -- added later.
    include_descendants boolean     NOT NULL DEFAULT false,
    -- ALL: every department. FIXED: department_id only. FOLLOW_EMPLOYEE:
    -- the department of the employee linked to the user (applied in #10,
    -- once employees exist, #7).
    department_mode     text        NOT NULL DEFAULT 'FOLLOW_EMPLOYEE',
    department_id       uuid,
    created_by          uuid,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ura_user_fk FOREIGN KEY (tenant_id, user_id)
        REFERENCES public.users (tenant_id, id),
    CONSTRAINT ura_created_by_fk FOREIGN KEY (tenant_id, created_by)
        REFERENCES public.users (tenant_id, id),
    -- RESTRICT: a role, company, site, or department that is still
    -- assigned cannot be deleted (409 in_use).
    CONSTRAINT ura_role_fk FOREIGN KEY (tenant_id, role_id)
        REFERENCES public.roles (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT ura_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT ura_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT ura_department_fk FOREIGN KEY (tenant_id, company_id, department_id)
        REFERENCES public.departments (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT ura_scope_type_check CHECK (scope_type IN ('TENANT', 'COMPANY', 'SITE')),
    CONSTRAINT ura_scope_shape_check CHECK (
        (scope_type = 'TENANT'  AND company_id IS NULL     AND site_id IS NULL     AND NOT include_descendants) OR
        (scope_type = 'COMPANY' AND company_id IS NOT NULL AND site_id IS NULL     AND NOT include_descendants) OR
        (scope_type = 'SITE'    AND company_id IS NOT NULL AND site_id IS NOT NULL)),
    CONSTRAINT ura_department_mode_check CHECK (department_mode IN ('ALL', 'FIXED', 'FOLLOW_EMPLOYEE')),
    -- A department belongs to one company, so a fixed department needs a
    -- company or site scope (ADR-0016). Without this check the department
    -- key above would be skipped (MATCH SIMPLE, company_id NULL).
    CONSTRAINT ura_department_shape_check CHECK (
        (department_mode = 'FIXED') = (department_id IS NOT NULL)
        AND (department_mode <> 'FIXED' OR scope_type <> 'TENANT'))
);

COMMENT ON TABLE public.user_role_assignments IS
    'A role given to a user at a scope: tenant, company, or site (with descendants), optionally narrowed to a department (ADR-0016, ADR-0017).';

-- One assignment per (user, role, scope, department); also the index the
-- resolver reads ("assignments of this user").
CREATE UNIQUE INDEX ura_assignment_key ON public.user_role_assignments
    (tenant_id, user_id, role_id, scope_type, company_id, site_id, department_mode, department_id)
    NULLS NOT DISTINCT;
-- "Who has this role" (in-use check, user counts) and the RESTRICT checks
-- when a company, site, or department is deleted.
-- INCLUDE user_id: the per-role user count is an index-only scan.
CREATE INDEX ura_role_idx ON public.user_role_assignments (tenant_id, role_id) INCLUDE (user_id);
CREATE INDEX ura_created_by_idx ON public.user_role_assignments (tenant_id, created_by) WHERE created_by IS NOT NULL;
CREATE INDEX ura_company_idx ON public.user_role_assignments (tenant_id, company_id) WHERE company_id IS NOT NULL;
CREATE INDEX ura_site_idx ON public.user_role_assignments (tenant_id, site_id) WHERE site_id IS NOT NULL;
CREATE INDEX ura_department_idx ON public.user_role_assignments (tenant_id, department_id) WHERE department_id IS NOT NULL;

-- Rules 1 and 3 of spec 3.9 are enforced here as well as in
-- internal/db/access, because other writers exist (users.status changes,
-- future user sync, a bug that skips the store).

-- Rule 1: a role holding a sensitive permission is only assigned over the
-- whole tenant (scope TENANT, every department).
-- +goose StatementBegin
CREATE FUNCTION public.ura_guard_insert() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    PERFORM public.lock_tenant_authz(NEW.tenant_id);
    IF NOT (NEW.scope_type = 'TENANT' AND NEW.department_mode = 'ALL')
       AND EXISTS (SELECT 1
                     FROM public.role_permissions rp
                     JOIN public.permissions p ON p.code = rp.permission_code
                    WHERE rp.tenant_id = NEW.tenant_id AND rp.role_id = NEW.role_id
                      AND p.is_sensitive) THEN
        RAISE EXCEPTION 'role % holds a sensitive permission and can only be assigned over the whole tenant', NEW.role_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sensitive_needs_tenant_scope';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER ura_guard_insert
    BEFORE INSERT ON public.user_role_assignments
    FOR EACH ROW EXECUTE FUNCTION public.ura_guard_insert();

-- Rule 3: at least one active user keeps the built-in Admin Tenant role over
-- the whole tenant. Checked at commit (deferred), so a transaction may add
-- the new admin after removing the old one. The BEFORE triggers take the
-- tenant lock, so two transactions removing two different admins run one
-- after the other and the second sees the first one's change.
-- +goose StatementBegin
CREATE FUNCTION public.tenant_has_active_admin(t uuid) RETURNS boolean
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
AS $$
    SELECT EXISTS (
        SELECT 1
          FROM public.user_role_assignments a
          JOIN public.roles r ON r.tenant_id = a.tenant_id AND r.id = a.role_id
          JOIN public.users u ON u.tenant_id = a.tenant_id AND u.id = a.user_id
         WHERE a.tenant_id = t
           AND r.builtin_key = 'tenant_admin'
           AND a.scope_type = 'TENANT' AND a.department_mode = 'ALL'
           AND u.status = 'active')
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION public.lock_tenant_authz_trigger() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    PERFORM public.lock_tenant_authz(OLD.tenant_id);
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION public.ura_check_admin_left() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    -- Platform operations (tenant offboarding, run as the owner) may remove
    -- everything.
    IF public.caller_owns(TG_RELID::regclass) THEN
        RETURN NULL;
    END IF;
    -- Only a change that took away an admin can leave the tenant without
    -- one; a new tenant that never had an admin is not blocked.
    IF OLD.scope_type = 'TENANT' AND OLD.department_mode = 'ALL'
       AND EXISTS (SELECT 1 FROM public.roles r
                    WHERE r.tenant_id = OLD.tenant_id AND r.id = OLD.role_id
                      AND r.builtin_key = 'tenant_admin')
       AND NOT public.tenant_has_active_admin(OLD.tenant_id) THEN
        RAISE EXCEPTION 'the tenant needs at least one active Admin Tenant'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'tenant_needs_admin';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION public.users_check_admin_left() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF public.caller_owns(TG_RELID::regclass) THEN
        RETURN NULL;
    END IF;
    IF OLD.status = 'active' AND NEW.status IS DISTINCT FROM 'active'
       AND EXISTS (SELECT 1
                     FROM public.user_role_assignments a
                     JOIN public.roles r ON r.tenant_id = a.tenant_id AND r.id = a.role_id
                    WHERE a.tenant_id = OLD.tenant_id AND a.user_id = OLD.id
                      AND r.builtin_key = 'tenant_admin'
                      AND a.scope_type = 'TENANT' AND a.department_mode = 'ALL')
       AND NOT public.tenant_has_active_admin(OLD.tenant_id) THEN
        RAISE EXCEPTION 'the tenant needs at least one active Admin Tenant'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'tenant_needs_admin';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER ura_lock_on_delete
    BEFORE DELETE ON public.user_role_assignments
    FOR EACH ROW EXECUTE FUNCTION public.lock_tenant_authz_trigger();
CREATE CONSTRAINT TRIGGER ura_check_admin_left
    AFTER DELETE ON public.user_role_assignments
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION public.ura_check_admin_left();
CREATE TRIGGER users_lock_on_status
    BEFORE UPDATE OF status ON public.users
    FOR EACH ROW WHEN (OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION public.lock_tenant_authz_trigger();
CREATE CONSTRAINT TRIGGER users_check_admin_left
    AFTER UPDATE OF status ON public.users
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION public.users_check_admin_left();

SELECT public.enable_tenant_rls('public.user_role_assignments');
-- No UPDATE: changing an assignment is delete + create, so every change is
-- checked by the same create rules.
GRANT SELECT, DELETE ON public.user_role_assignments TO app_runtime;
GRANT INSERT (user_id, role_id, scope_type, company_id, site_id, include_descendants,
              department_mode, department_id, created_by)
    ON public.user_role_assignments TO app_runtime;

CREATE TRIGGER tenants_create_builtin_roles
    AFTER INSERT ON public.tenants
    FOR EACH ROW EXECUTE FUNCTION public.tenants_create_builtin_roles();

-- Backfill tenants that exist already. The owner may be bound by FORCE RLS
-- (non-superuser owner in production), so lift it on tenants for this
-- transaction only and act as each tenant in turn.
-- +goose StatementBegin
DO $$
DECLARE
    t uuid;
BEGIN
    ALTER TABLE public.tenants NO FORCE ROW LEVEL SECURITY;
    FOR t IN SELECT id FROM public.tenants LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', t::text, true);
        PERFORM public.create_builtin_roles(t);
        -- Fail the migration rather than leave a tenant without its roles
        -- (for example if roles were still hidden by RLS).
        IF (SELECT count(*) FROM public.roles r WHERE r.tenant_id = t AND r.builtin_key IS NOT NULL) <> 7 THEN
            RAISE EXCEPTION 'tenant % did not get its 7 built-in roles', t;
        END IF;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', '', true);
    ALTER TABLE public.tenants FORCE ROW LEVEL SECURITY;
END
$$;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER users_check_admin_left ON public.users;
DROP TRIGGER users_lock_on_status ON public.users;
DROP TABLE public.user_role_assignments;
DROP FUNCTION public.users_check_admin_left();
DROP FUNCTION public.ura_check_admin_left();
DROP FUNCTION public.lock_tenant_authz_trigger();
DROP FUNCTION public.tenant_has_active_admin(uuid);
DROP FUNCTION public.ura_guard_insert();
ALTER TABLE public.departments DROP CONSTRAINT departments_tenant_company_id_key;
DROP TRIGGER tenants_create_builtin_roles ON public.tenants;
DROP FUNCTION public.tenants_create_builtin_roles();
DROP FUNCTION public.create_builtin_roles(uuid);
DROP TABLE public.role_permissions;
DROP TABLE public.roles;
DROP FUNCTION public.role_permissions_guard();
DROP FUNCTION public.roles_guard_builtin();
DROP FUNCTION public.caller_owns(regclass);
DROP FUNCTION public.lock_tenant_authz(uuid);
DROP TABLE public.permissions;
