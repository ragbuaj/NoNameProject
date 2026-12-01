-- Tenant isolation foundation (ADR-0001, docs/multi-tenancy.md).
--
-- Creates:
--   * app_runtime: the group role the application logs in through. It is not
--     a superuser, cannot bypass RLS, and owns nothing, so every row it sees
--     passes a policy.
--   * current_tenant_id(): reads the tenant the transaction helper set with
--     set_config('app.tenant_id', ..., true). NULL when unset, so policies
--     match no rows instead of raising.
--   * enable_tenant_rls(table): the standard policy every business table uses.
--   * tenants: the tenant registry itself, also under RLS.

-- +goose Up

-- Roles are cluster-wide, so another database on the same server (or ops,
-- in production) may have created it already. Reuse it only if it is still
-- the harmless group role this design relies on.
-- +goose StatementBegin
DO $$
DECLARE
    r pg_catalog.pg_roles%ROWTYPE;
BEGIN
    SELECT * INTO r FROM pg_catalog.pg_roles WHERE rolname = 'app_runtime';
    IF NOT FOUND THEN
        CREATE ROLE app_runtime NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION;
    ELSIF r.rolsuper OR r.rolbypassrls OR r.rolcanlogin OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication THEN
        RAISE EXCEPTION 'role app_runtime exists but is not a plain NOLOGIN group role; fix it before migrating';
    END IF;
END
$$;
-- +goose StatementEnd

-- Only roles granted CONNECT (app_runtime members, plus the owner and
-- superusers) can open a session on this database.
-- +goose StatementBegin
DO $$
BEGIN
    EXECUTE format('REVOKE CONNECT ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO app_runtime', current_database());
END
$$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA public TO app_runtime;

-- Every name is schema-qualified so nothing planted on the search_path
-- (including pg_temp) can change the result. No SET search_path clause, so
-- the planner can still inline it into policies.
CREATE FUNCTION public.current_tenant_id() RETURNS pg_catalog.uuid
    LANGUAGE sql
    STABLE
    PARALLEL SAFE
AS $$
    SELECT NULLIF(pg_catalog.current_setting('app.tenant_id', true), '')::pg_catalog.uuid
$$;

COMMENT ON FUNCTION public.current_tenant_id() IS
    'Tenant set by the transaction helper (SET LOCAL app.tenant_id). NULL when unset, so tenant policies match nothing.';

-- Standard tenant policy. Every table that holds tenant data has a NOT NULL
-- tenant_id column and calls this right after CREATE TABLE:
--
--     SELECT public.enable_tenant_rls('public.assets');
--
-- FORCE makes the policy apply to the table owner too (superusers still
-- bypass RLS, which is why the application never connects as one).
-- +goose StatementBegin
CREATE FUNCTION public.enable_tenant_rls(tbl regclass) RETURNS void
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_catalog.pg_attribute
        WHERE attrelid = tbl
          AND attname = 'tenant_id'
          AND atttypid = 'uuid'::regtype
          AND attnotnull
          AND NOT attisdropped
    ) THEN
        RAISE EXCEPTION 'table % needs a "tenant_id uuid NOT NULL" column before enabling tenant RLS', tbl;
    END IF;

    -- regclass prints as a correctly quoted, schema-qualified name.
    EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', tbl);
    EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', tbl);
    -- RESTRICTIVE: ANDed with every other policy, so no policy added later
    -- can widen access past the tenant. RLS needs at least one permissive
    -- policy to let any row through, hence tenant_rows (USING true).
    -- Because permissive policies are ORed with tenant_rows, a later policy
    -- that must NARROW access (site or department scope) has to be
    -- AS RESTRICTIVE too; a permissive one would change nothing.
    EXECUTE format(
        'CREATE POLICY tenant_isolation ON %s AS RESTRICTIVE
             USING (tenant_id = public.current_tenant_id())
             WITH CHECK (tenant_id = public.current_tenant_id())',
        tbl);
    EXECUTE format('CREATE POLICY tenant_rows ON %s USING (true) WITH CHECK (true)', tbl);
END
$$;
-- +goose StatementEnd

-- Only migrations (running as the owner) call this.
REVOKE ALL ON FUNCTION public.enable_tenant_rls(regclass) FROM PUBLIC;

CREATE TABLE public.tenants (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    slug       text        NOT NULL,
    name       text        NOT NULL,
    status     text        NOT NULL DEFAULT 'active',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tenants_slug_key UNIQUE (slug),
    CONSTRAINT tenants_slug_format CHECK (slug ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
    CONSTRAINT tenants_name_not_blank CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT tenants_status_check CHECK (status IN ('active', 'suspended'))
);

COMMENT ON TABLE public.tenants IS
    'Tenant registry. Under RLS a session sees only the tenant in app.tenant_id.';

-- tenants has no tenant_id column (its id is the tenant), so it gets its own
-- policy instead of enable_tenant_rls().
ALTER TABLE public.tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE public.tenants FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON public.tenants AS RESTRICTIVE
    USING (id = public.current_tenant_id())
    WITH CHECK (id = public.current_tenant_id());
CREATE POLICY tenant_rows ON public.tenants USING (true) WITH CHECK (true);

-- The application reads its own tenant. Creating, suspending, and deleting
-- tenants is a platform operation, not something a tenant request may do.
GRANT SELECT ON public.tenants TO app_runtime;

-- +goose Down

DROP TABLE public.tenants;
DROP FUNCTION public.enable_tenant_rls(regclass);
DROP FUNCTION public.current_tenant_id();
REVOKE USAGE ON SCHEMA public FROM app_runtime;
-- +goose StatementBegin
DO $$
BEGIN
    EXECUTE format('REVOKE CONNECT ON DATABASE %I FROM app_runtime', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO PUBLIC', current_database());
END
$$;
-- +goose StatementEnd
-- app_runtime is kept: roles are cluster-wide and other databases on the same
-- server, or login roles granted into it, may still depend on it.
