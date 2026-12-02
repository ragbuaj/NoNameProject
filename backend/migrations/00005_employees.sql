-- Employee master data and its link to login accounts (issue #7, spec 3.7
-- and 8, ADR-0014).
--
-- An employee is a person of the customer's company (asset custodian,
-- technician); a user is a login account. Not every employee has one.
--
-- Personal data is kept to the minimum of spec 3.7: employee number, name,
-- position, and where they work. No national ID, birth date, or home
-- address; add a column only with a purpose written in the spec.
--
-- The one-to-one link lives in users.employee_id only (unique since 00002),
-- not also in employees.user_id as the spec 8 outline sketches, so the two
-- sides cannot disagree.

-- +goose Up

-- users is altered below; give up rather than queue behind long transactions.
SET LOCAL lock_timeout = '10s';

CREATE TABLE public.employees (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    -- Fixed at creation (no UPDATE grant), like sites and departments.
    company_id    uuid        NOT NULL,
    site_id       uuid        NOT NULL,
    department_id uuid        NOT NULL,
    employee_no   text        NOT NULL,
    name          text        NOT NULL,
    position      text        NOT NULL DEFAULT '',
    -- Employees are deactivated, never deleted (no DELETE grant), so asset
    -- history keeps pointing at them.
    is_active     boolean     NOT NULL DEFAULT true,
    version       integer     NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT employees_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT employees_no_key UNIQUE (tenant_id, company_id, employee_no),
    CONSTRAINT employees_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id),
    -- Site and department are looked up inside the employee's own company.
    CONSTRAINT employees_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id),
    CONSTRAINT employees_department_fk FOREIGN KEY (tenant_id, company_id, department_id)
        REFERENCES public.departments (tenant_id, company_id, id),
    CONSTRAINT employees_no_check CHECK (employee_no ~ '^[A-Za-z0-9][A-Za-z0-9._/-]{0,49}$'),
    CONSTRAINT employees_name_check CHECK (length(btrim(name)) BETWEEN 1 AND 200),
    CONSTRAINT employees_position_check CHECK (length(position) <= 100),
    CONSTRAINT employees_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.employees IS
    'People of the customer''s companies (spec 3.7). Personal data: keep minimal, do not log, deactivate instead of delete.';

-- List order and its keyset cursor.
CREATE INDEX employees_name_idx ON public.employees (tenant_id, name, id);
-- Foreign key checks when a site or department is deleted, and filters.
CREATE INDEX employees_site_idx ON public.employees (tenant_id, company_id, site_id);
CREATE INDEX employees_department_idx ON public.employees (tenant_id, company_id, department_id);

SELECT public.enable_tenant_rls('public.employees');
GRANT SELECT ON public.employees TO app_runtime;
GRANT INSERT (company_id, site_id, department_id, employee_no, name, position, is_active)
    ON public.employees TO app_runtime;
GRANT UPDATE (site_id, department_id, employee_no, name, position, is_active, version, updated_at)
    ON public.employees TO app_runtime;

-- The foreign key 00002 left open. users_employee_key already makes it
-- one-to-one.
ALTER TABLE public.users
    ADD CONSTRAINT users_employee_fk FOREIGN KEY (tenant_id, employee_id)
        REFERENCES public.employees (tenant_id, id);

GRANT UPDATE (employee_id) ON public.users TO app_runtime;

-- Changing the link, or a linked employee's department or active state,
-- changes what role assignments reach, so any writer takes the same tenant
-- lock as role changes (as users_lock_on_status does).
CREATE TRIGGER users_lock_on_employee
    BEFORE UPDATE OF employee_id ON public.users
    FOR EACH ROW WHEN (OLD.employee_id IS DISTINCT FROM NEW.employee_id)
    EXECUTE FUNCTION public.lock_tenant_authz_trigger();
CREATE TRIGGER employees_lock_on_access
    BEFORE UPDATE OF department_id, is_active ON public.employees
    FOR EACH ROW WHEN (OLD.department_id IS DISTINCT FROM NEW.department_id
                       OR OLD.is_active IS DISTINCT FROM NEW.is_active)
    EXECUTE FUNCTION public.lock_tenant_authz_trigger();

-- +goose Down

SET LOCAL lock_timeout = '10s';
DROP TRIGGER users_lock_on_employee ON public.users;
REVOKE UPDATE (employee_id) ON public.users FROM app_runtime;
ALTER TABLE public.users DROP CONSTRAINT users_employee_fk;
-- A non-superuser owner is bound by FORCE RLS and would clear nothing.
ALTER TABLE public.users NO FORCE ROW LEVEL SECURITY;
UPDATE public.users SET employee_id = NULL WHERE employee_id IS NOT NULL;
ALTER TABLE public.users FORCE ROW LEVEL SECURITY;
DROP TABLE public.employees;
