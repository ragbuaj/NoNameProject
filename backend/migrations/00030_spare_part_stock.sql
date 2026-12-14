-- Spare part stock master, per-warehouse balances, and immutable stock ledger
-- (issue #22, ADR-0010, ADR-0014, ADR-0019):
--   * stock_uoms: tenant-level units of measure (default 8 UoMs backfilled for
--     existing tenants and lazily seeded in stock.Store.ListUoMs).
--   * stock_items: tenant-level spare part catalog (SKU, base UoM, min_stock, default_unit_cost).
--   * stock_balances: current stock quantity per (stock_item, warehouse_location)
--     with non-negative CHECK constraint (qty >= 0).
--   * stock_transactions: immutable ledger of MASUK, KELUAR, TRANSFER, and PENYESUAIAN
--     movements (SELECT + INSERT only for app_runtime).

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE TABLE public.stock_uoms (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id  uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    code       text        NOT NULL,
    name       text        NOT NULL,
    is_active  boolean     NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stock_uoms_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT stock_uoms_code_key UNIQUE (tenant_id, code),
    CONSTRAINT stock_uoms_code_check CHECK (code ~ '^[A-Z][A-Z0-9_]{0,19}$'),
    CONSTRAINT stock_uoms_name_check CHECK (btrim(name) <> '' AND char_length(name) <= 60)
);

COMMENT ON TABLE public.stock_uoms IS
    'Tenant-level units of measure for spare part inventory (issue #22).';

SELECT public.enable_tenant_rls('public.stock_uoms');
GRANT SELECT ON public.stock_uoms TO app_runtime;
GRANT INSERT (code, name, is_active) ON public.stock_uoms TO app_runtime;
GRANT UPDATE (name, is_active, updated_at) ON public.stock_uoms TO app_runtime;

INSERT INTO public.stock_uoms (tenant_id, code, name)
SELECT t.id, u.code, u.name
  FROM public.tenants t
  CROSS JOIN (
      VALUES
          ('PCS',   'Pieces'),
          ('UNIT',  'Unit'),
          ('SET',   'Set'),
          ('LITER', 'Liter'),
          ('METER', 'Meter'),
          ('KG',    'Kilogram'),
          ('BOX',   'Box'),
          ('ROLL',  'Roll')
  ) AS u(code, name)
ON CONFLICT (tenant_id, code) DO NOTHING;

CREATE TABLE public.stock_items (
    id                uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id         uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    sku               text           NOT NULL,
    name              text           NOT NULL,
    base_uom_id       uuid           NOT NULL,
    category          text           NOT NULL DEFAULT '',
    min_stock         numeric(14, 3) NOT NULL DEFAULT 0,
    default_unit_cost numeric(18, 2),
    notes             text           NOT NULL DEFAULT '',
    is_active         boolean        NOT NULL DEFAULT true,
    version           integer        NOT NULL DEFAULT 1,
    created_at        timestamptz    NOT NULL DEFAULT now(),
    updated_at        timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT stock_items_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT stock_items_sku_key UNIQUE (tenant_id, sku),
    CONSTRAINT stock_items_base_uom_fk FOREIGN KEY (tenant_id, base_uom_id)
        REFERENCES public.stock_uoms (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_items_sku_check CHECK (btrim(sku) <> '' AND char_length(sku) <= 64),
    CONSTRAINT stock_items_name_check CHECK (btrim(name) <> '' AND char_length(name) <= 200),
    CONSTRAINT stock_items_category_check CHECK (char_length(category) <= 100),
    CONSTRAINT stock_items_min_stock_check CHECK (min_stock >= 0),
    CONSTRAINT stock_items_default_unit_cost_check CHECK (default_unit_cost IS NULL OR default_unit_cost >= 0),
    CONSTRAINT stock_items_notes_check CHECK (char_length(notes) <= 2000),
    CONSTRAINT stock_items_version_check CHECK (version >= 1)
);

COMMENT ON TABLE public.stock_items IS
    'Tenant-level spare part catalog (issue #22, ADR-0010).';

CREATE INDEX stock_items_base_uom_idx
    ON public.stock_items (tenant_id, base_uom_id);
CREATE INDEX stock_items_active_sku_idx
    ON public.stock_items (tenant_id, is_active, sku);

SELECT public.enable_tenant_rls('public.stock_items');
GRANT SELECT ON public.stock_items TO app_runtime;
GRANT INSERT (
    sku, name, base_uom_id, category, min_stock, default_unit_cost, notes, is_active
) ON public.stock_items TO app_runtime;
GRANT UPDATE (
    sku, name, base_uom_id, category, min_stock, default_unit_cost, notes, is_active, version, updated_at
) ON public.stock_items TO app_runtime;

CREATE TABLE public.stock_balances (
    id                    uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id             uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    stock_item_id         uuid           NOT NULL,
    warehouse_location_id uuid           NOT NULL,
    company_id            uuid           NOT NULL,
    site_id               uuid           NOT NULL,
    qty                   numeric(14, 3) NOT NULL DEFAULT 0,
    updated_at            timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT stock_balances_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT stock_balances_item_warehouse_key UNIQUE (tenant_id, stock_item_id, warehouse_location_id),
    CONSTRAINT stock_balances_item_fk FOREIGN KEY (tenant_id, stock_item_id)
        REFERENCES public.stock_items (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_balances_warehouse_fk FOREIGN KEY (tenant_id, site_id, warehouse_location_id)
        REFERENCES public.locations (tenant_id, site_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_balances_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_balances_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_balances_qty_nonneg CHECK (qty >= 0)
);

COMMENT ON TABLE public.stock_balances IS
    'Current spare part stock quantity per warehouse location (GUDANG), scoped by company and site.';

CREATE INDEX stock_balances_warehouse_idx
    ON public.stock_balances (tenant_id, warehouse_location_id);
CREATE INDEX stock_balances_site_idx
    ON public.stock_balances (tenant_id, site_id, stock_item_id);
CREATE INDEX stock_balances_company_idx
    ON public.stock_balances (tenant_id, company_id);

SELECT public.enable_tenant_rls('public.stock_balances');
GRANT SELECT ON public.stock_balances TO app_runtime;
GRANT INSERT (
    stock_item_id, warehouse_location_id, company_id, site_id, qty
) ON public.stock_balances TO app_runtime;
GRANT UPDATE (
    qty, updated_at
) ON public.stock_balances TO app_runtime;

CREATE TABLE public.stock_transactions (
    id                                uuid           PRIMARY KEY DEFAULT uuidv7(),
    tenant_id                         uuid           NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    tx_no                             text           NOT NULL,
    tx_type                           text           NOT NULL,
    stock_item_id                     uuid           NOT NULL,
    warehouse_location_id             uuid           NOT NULL,
    destination_warehouse_location_id uuid,
    company_id                        uuid           NOT NULL,
    site_id                           uuid           NOT NULL,
    destination_site_id               uuid,
    vendor_id                         uuid,
    work_order_id                     uuid,
    qty_delta                         numeric(14, 3) NOT NULL,
    balance_after                     numeric(14, 3) NOT NULL,
    unit_cost                         numeric(18, 2),
    reference_no                      text           NOT NULL DEFAULT '',
    notes                             text           NOT NULL DEFAULT '',
    created_by                        uuid           NOT NULL,
    created_at                        timestamptz    NOT NULL DEFAULT now(),
    CONSTRAINT stock_transactions_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT stock_transactions_tx_no_key UNIQUE (tenant_id, tx_no),
    CONSTRAINT stock_transactions_item_fk FOREIGN KEY (tenant_id, stock_item_id)
        REFERENCES public.stock_items (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_transactions_warehouse_fk FOREIGN KEY (tenant_id, site_id, warehouse_location_id)
        REFERENCES public.locations (tenant_id, site_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_transactions_dest_warehouse_fk FOREIGN KEY (tenant_id, destination_site_id, destination_warehouse_location_id)
        REFERENCES public.locations (tenant_id, site_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_transactions_company_fk FOREIGN KEY (tenant_id, company_id)
        REFERENCES public.companies (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_transactions_site_fk FOREIGN KEY (tenant_id, company_id, site_id)
        REFERENCES public.sites (tenant_id, company_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_transactions_vendor_fk FOREIGN KEY (tenant_id, vendor_id)
        REFERENCES public.vendors (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_transactions_work_order_fk FOREIGN KEY (tenant_id, work_order_id)
        REFERENCES public.work_orders (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_transactions_created_by_fk FOREIGN KEY (tenant_id, created_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    CONSTRAINT stock_transactions_tx_no_check CHECK (btrim(tx_no) <> '' AND char_length(tx_no) <= 64),
    CONSTRAINT stock_transactions_tx_type_check CHECK (tx_type IN ('MASUK', 'KELUAR', 'TRANSFER', 'PENYESUAIAN')),
    CONSTRAINT stock_transactions_qty_delta_check CHECK (qty_delta <> 0),
    CONSTRAINT stock_transactions_balance_after_check CHECK (balance_after >= 0),
    CONSTRAINT stock_transactions_unit_cost_check CHECK (unit_cost IS NULL OR unit_cost >= 0),
    CONSTRAINT stock_transactions_reference_no_check CHECK (char_length(reference_no) <= 100),
    CONSTRAINT stock_transactions_notes_check CHECK (char_length(notes) <= 2000),
    CONSTRAINT stock_transactions_transfer_dest_check CHECK (
        (tx_type = 'TRANSFER'
            AND destination_warehouse_location_id IS NOT NULL
            AND destination_site_id IS NOT NULL
            AND destination_warehouse_location_id <> warehouse_location_id)
        OR (tx_type <> 'TRANSFER'
            AND destination_warehouse_location_id IS NULL
            AND destination_site_id IS NULL)
    )
);

COMMENT ON TABLE public.stock_transactions IS
    'Immutable stock movement ledger (MASUK, KELUAR, TRANSFER, PENYESUAIAN) with running balance snapshot.';

CREATE INDEX stock_transactions_created_idx
    ON public.stock_transactions (tenant_id, created_at DESC, id DESC);
CREATE INDEX stock_transactions_item_idx
    ON public.stock_transactions (tenant_id, stock_item_id, created_at DESC, id DESC);
CREATE INDEX stock_transactions_warehouse_idx
    ON public.stock_transactions (tenant_id, warehouse_location_id, created_at DESC, id DESC);
CREATE INDEX stock_transactions_site_idx
    ON public.stock_transactions (tenant_id, site_id, created_at DESC, id DESC);
CREATE INDEX stock_transactions_company_idx
    ON public.stock_transactions (tenant_id, company_id);
CREATE INDEX stock_transactions_vendor_idx
    ON public.stock_transactions (tenant_id, vendor_id)
    WHERE vendor_id IS NOT NULL;
CREATE INDEX stock_transactions_wo_idx
    ON public.stock_transactions (tenant_id, work_order_id)
    WHERE work_order_id IS NOT NULL;
CREATE INDEX stock_transactions_created_by_idx
    ON public.stock_transactions (tenant_id, created_by);

SELECT public.enable_tenant_rls('public.stock_transactions');
GRANT SELECT ON public.stock_transactions TO app_runtime;
GRANT INSERT (
    tx_no, tx_type, stock_item_id, warehouse_location_id,
    destination_warehouse_location_id, company_id, site_id, destination_site_id,
    vendor_id, work_order_id, qty_delta, balance_after, unit_cost,
    reference_no, notes, created_by
) ON public.stock_transactions TO app_runtime;

-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP TABLE public.stock_transactions;
DROP TABLE public.stock_balances;
DROP TABLE public.stock_items;
DROP TABLE public.stock_uoms;
