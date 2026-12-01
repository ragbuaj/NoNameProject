-- Application user accounts (issue #3, spec 3.7).
--
-- A user is a login account in Keycloak (ADR-0006), linked here by the
-- token's issuer and subject. Roles and permissions are attached in later
-- migrations (#9, #10); the link to an employee (employee_id) gets its
-- foreign key when the employees table exists (#7).

-- +goose Up

CREATE TABLE public.users (
    -- Time-ordered UUIDs (PostgreSQL 18) keep index inserts local.
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    -- Keycloak realm ("iss") and user id ("sub"). Unique across ALL tenants:
    -- one login belongs to exactly one tenant, so a token whose tenant claim
    -- was changed cannot quietly open a second account in another tenant.
    idp_issuer    text        NOT NULL,
    idp_subject   text        NOT NULL,
    -- Copied from the token for display only. Not verified: never use it to
    -- match or link accounts.
    email         text,
    display_name  text,
    -- Nullable: not every user is an employee record yet (FK added in #7).
    employee_id   uuid,
    -- Users are disabled, never deleted, so history keeps pointing at them.
    status        text        NOT NULL DEFAULT 'active',
    last_login_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_idp_key UNIQUE (idp_issuer, idp_subject),
    -- Target for composite foreign keys from tenant tables (docs/multi-tenancy.md).
    CONSTRAINT users_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT users_idp_issuer_check CHECK (length(btrim(idp_issuer)) BETWEEN 1 AND 500),
    CONSTRAINT users_idp_subject_check CHECK (length(btrim(idp_subject)) BETWEEN 1 AND 255),
    CONSTRAINT users_email_check CHECK (email IS NULL OR length(email) <= 320),
    CONSTRAINT users_display_name_check CHECK (display_name IS NULL OR length(display_name) <= 200),
    CONSTRAINT users_status_check CHECK (status IN ('active', 'disabled'))
);

COMMENT ON TABLE public.users IS
    'Login accounts (Keycloak). One row per (idp_issuer, idp_subject); employee_id links to an employee once #7 lands.';

-- One employee has at most one account (spec 3.7).
CREATE UNIQUE INDEX users_employee_key ON public.users (tenant_id, employee_id) WHERE employee_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.users');
-- Only the two tenant policies, never a site/department scope policy: the
-- login lookup runs before any user context exists, so a narrowing policy
-- would hide a user's own row and lock them out (guarded by
-- TestUsersHasOnlyTenantPolicies).

-- No DELETE: users are disabled. INSERT and UPDATE only on the columns the
-- app maintains, so it can never pick a row's id or tenant, rewrite which
-- login a row belongs to, or link an employee before #7 adds that foreign key.
GRANT SELECT ON public.users TO app_runtime;
GRANT INSERT (idp_issuer, idp_subject, email, display_name, last_login_at) ON public.users TO app_runtime;
GRANT UPDATE (email, display_name, status, last_login_at, updated_at) ON public.users TO app_runtime;

-- +goose Down

DROP TABLE public.users;
