-- Tenant onboarding invitations (issue #4, spec 4.1, ADR-0006, ADR-0015).
-- Rules: docs/onboarding.md.
--
-- Stores invitations sent by a tenant administrator so new users can be
-- provisioned in Keycloak with their tenant_id attribute, linked to a
-- public.users row, and assigned an initial role + scope in one transaction.

-- +goose Up

CREATE TABLE public.onboarding_invitations (
    id                  uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id           uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    email               text        NOT NULL,
    display_name        text        NOT NULL DEFAULT '',
    role_id             uuid        NOT NULL,
    scope_type          text        NOT NULL,
    company_id          uuid,
    site_id             uuid,
    include_descendants boolean     NOT NULL DEFAULT false,
    department_mode     text        NOT NULL DEFAULT 'FOLLOW_EMPLOYEE',
    department_id       uuid,
    invited_user_id     uuid,
    idp_subject         text,
    status              text        NOT NULL DEFAULT 'pending',
    invited_by          uuid        NOT NULL,
    revoked_by          uuid,
    expires_at          timestamptz NOT NULL,
    accepted_at         timestamptz,
    revoked_at          timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT onboarding_invitations_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT onboarding_invitations_role_fk FOREIGN KEY (tenant_id, role_id)
        REFERENCES public.roles (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT onboarding_invitations_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT onboarding_invitations_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT onboarding_invitations_department_fk FOREIGN KEY (tenant_id, company_id, department_id)
        REFERENCES public.departments (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT onboarding_invitations_invited_user_fk FOREIGN KEY (tenant_id, invited_user_id)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT onboarding_invitations_invited_by_fk FOREIGN KEY (tenant_id, invited_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT onboarding_invitations_revoked_by_fk FOREIGN KEY (tenant_id, revoked_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT onboarding_invitations_email_check CHECK (
        length(email) BETWEEN 3 AND 320 AND email = lower(btrim(email)) AND position('@' IN email) > 1),
    CONSTRAINT onboarding_invitations_display_name_check CHECK (length(display_name) <= 200),
    CONSTRAINT onboarding_invitations_idp_subject_check CHECK (
        idp_subject IS NULL OR length(btrim(idp_subject)) BETWEEN 1 AND 255),
    CONSTRAINT onboarding_invitations_scope_check CHECK (
        (scope_type = 'TENANT' AND company_id IS NULL AND site_id IS NULL AND NOT include_descendants)
        OR (scope_type = 'COMPANY' AND company_id IS NOT NULL AND site_id IS NULL AND NOT include_descendants)
        OR (scope_type = 'SITE' AND company_id IS NOT NULL AND site_id IS NOT NULL)),
    CONSTRAINT onboarding_invitations_department_check CHECK (
        (department_mode = 'ALL' AND department_id IS NULL)
        OR (department_mode = 'FOLLOW_EMPLOYEE' AND department_id IS NULL)
        OR (department_mode = 'FIXED' AND department_id IS NOT NULL AND company_id IS NOT NULL)),
    CONSTRAINT onboarding_invitations_status_check CHECK (
        status IN ('pending', 'accepted', 'revoked', 'expired')),
    CONSTRAINT onboarding_invitations_revoked_check CHECK (
        (status = 'revoked') = (revoked_at IS NOT NULL))
);

COMMENT ON TABLE public.onboarding_invitations IS
    'User invitations sent during tenant onboarding and user management (issue #4).';

-- Only one pending invitation per email address per tenant.
CREATE UNIQUE INDEX onboarding_invitations_pending_email_key
    ON public.onboarding_invitations (tenant_id, email)
    WHERE status = 'pending';

CREATE INDEX onboarding_invitations_created_idx
    ON public.onboarding_invitations (tenant_id, created_at DESC);

CREATE INDEX onboarding_invitations_role_idx
    ON public.onboarding_invitations (tenant_id, role_id);

CREATE INDEX onboarding_invitations_user_idx
    ON public.onboarding_invitations (tenant_id, invited_user_id)
    WHERE invited_user_id IS NOT NULL;

SELECT public.enable_tenant_rls('public.onboarding_invitations');

GRANT SELECT ON public.onboarding_invitations TO app_runtime;
GRANT INSERT (
    email, display_name, role_id, scope_type, company_id, site_id,
    include_descendants, department_mode, department_id,
    invited_user_id, idp_subject, status, invited_by, expires_at
) ON public.onboarding_invitations TO app_runtime;
GRANT UPDATE (status, accepted_at, revoked_at, revoked_by, updated_at)
    ON public.onboarding_invitations TO app_runtime;

-- +goose Down

DROP TABLE public.onboarding_invitations;
