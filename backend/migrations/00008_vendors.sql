-- Vendor / supplier master data (issue #8, spec 3.8, 3.9 and 8, ADR-0014).
-- Rules: docs/vendor.md.
--
-- Vendors are tenant-level data: one list for every company and site.
-- Contact details and, for a sole trader, the tax id are personal data, so
-- only one contact is kept and no address. A vendor that is referenced is
-- deactivated, not deleted: assets (#12), stock receipts and work orders
-- point here with (tenant_id, vendor_id), which blocks the delete.

-- +goose Up

CREATE TABLE public.vendors (
    id            uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id     uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    name          text        NOT NULL,
    -- The list order and cursor. A column, not an index expression: lower() is
    -- not leakproof, so under RLS it could not be an index condition.
    name_key      text        NOT NULL GENERATED ALWAYS AS (lower(name)) STORED,
    is_supplier   boolean     NOT NULL DEFAULT false,
    is_service    boolean     NOT NULL DEFAULT false,
    tax_id        text        NOT NULL DEFAULT '',
    contact_name  text        NOT NULL DEFAULT '',
    contact_phone text        NOT NULL DEFAULT '',
    contact_email text        NOT NULL DEFAULT '',
    is_active     boolean     NOT NULL DEFAULT true,
    version       integer     NOT NULL DEFAULT 1,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT vendors_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT vendors_name_check CHECK (
        length(name) BETWEEN 1 AND 200 AND name = btrim(name) AND position('  ' IN name) = 0),
    CONSTRAINT vendors_role_check CHECK (is_supplier OR is_service),
    CONSTRAINT vendors_tax_id_check CHECK (tax_id = '' OR tax_id ~ '^[A-Za-z0-9][A-Za-z0-9./ -]{0,39}$'),
    CONSTRAINT vendors_contact_name_check CHECK (length(contact_name) <= 100),
    CONSTRAINT vendors_contact_phone_check CHECK (contact_phone ~ '^[0-9+() .-]{0,30}$'),
    CONSTRAINT vendors_contact_email_check CHECK (length(contact_email) <= 254),
    CONSTRAINT vendors_version_check CHECK (version >= 1)
);

-- One vendor, one name, whatever the capitals: spending per vendor is only
-- countable if "PT Lift Jaya" is not stored twice. Also the list's order.
CREATE UNIQUE INDEX vendors_name_key ON public.vendors (tenant_id, name_key);

SELECT public.enable_tenant_rls('public.vendors');
GRANT SELECT, DELETE ON public.vendors TO app_runtime;
GRANT INSERT (name, is_supplier, is_service, tax_id, contact_name, contact_phone, contact_email, is_active)
    ON public.vendors TO app_runtime;
GRANT UPDATE (name, is_supplier, is_service, tax_id, contact_name, contact_phone, contact_email, is_active, version, updated_at)
    ON public.vendors TO app_runtime;

-- +goose Down

DROP TABLE public.vendors;
