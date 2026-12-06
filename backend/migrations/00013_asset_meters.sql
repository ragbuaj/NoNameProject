-- Meters of assets: operating hours, kilometres, ... (issue #15, docs/meter.md).
--
-- asset_meters is the meter itself (name and unit, fixed once made).
-- meter_readings is its log. The log is append-only, and its rules are in the
-- table so that no code path can break them:
--
--   * Each reading points at the one before it (prev_seq, prev_value,
--     prev_read_at) through a composite foreign key, and at most one reading
--     can follow a given reading (unique on prev_seq). Two writers who both saw
--     the same last reading therefore cannot both insert: the second one fails
--     with a unique violation instead of producing a branch.
--   * A READING may not be lower than the one before it (CHECK against the
--     copied prev_value, which the foreign key proves is the real previous
--     value). The only way down is a RESET, which needs a reason of its own.
--   * delta is the usage this reading adds: value - prev_value for a READING,
--     0 for the first reading and for a RESET. Usage over a period is the sum
--     of deltas, so a reset never makes it negative or double counts.
--   * Numbers are numeric(14,2), never float. The tenant is a foreign key part
--     everywhere, RLS is FORCE, and rows cannot be changed or deleted.

-- +goose Up

CREATE TABLE public.asset_meters (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    tenant_id  uuid        NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    asset_id   uuid        NOT NULL,
    -- 'Jam operasi', 'Odometer'. Free text for people, unique per asset.
    name       text        NOT NULL,
    -- 'jam', 'km'. What the number counts; never changed, because every
    -- reading of the meter is in this unit.
    unit       text        NOT NULL,
    created_by uuid        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT asset_meters_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT asset_meters_asset_fk FOREIGN KEY (tenant_id, asset_id)
        REFERENCES public.assets (tenant_id, id),
    CONSTRAINT asset_meters_creator_fk FOREIGN KEY (tenant_id, created_by)
        REFERENCES public.users (tenant_id, id),
    CONSTRAINT asset_meters_name_check CHECK (name = btrim(name) AND length(name) BETWEEN 1 AND 60),
    CONSTRAINT asset_meters_unit_check CHECK (unit = btrim(unit) AND length(unit) BETWEEN 1 AND 12)
);

COMMENT ON TABLE public.asset_meters IS
    'Meters of an asset (operating hours, km). One asset may have several, each with its own unit.';

CREATE UNIQUE INDEX asset_meters_name_key ON public.asset_meters (tenant_id, asset_id, lower(name));

SELECT public.enable_tenant_rls('public.asset_meters');
GRANT SELECT ON public.asset_meters TO app_runtime;
GRANT INSERT (id, asset_id, name, unit, created_by) ON public.asset_meters TO app_runtime;

CREATE TABLE public.meter_readings (
    id           uuid          PRIMARY KEY DEFAULT uuidv7(),
    tenant_id    uuid          NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    meter_id     uuid          NOT NULL,
    -- 1, 2, 3 ... per meter, without gaps (see the chain check).
    seq          integer       NOT NULL,
    kind         text          NOT NULL,
    value        numeric(14,2) NOT NULL,
    -- Usage this reading adds to the meter (see the header).
    delta        numeric(14,2) NOT NULL,
    -- When the meter showed this value. Supplied by the caller or now().
    read_at      timestamptz   NOT NULL,
    -- Why the meter went back; required for RESET, absent for READING.
    reason       text,
    prev_seq     integer,
    prev_value   numeric(14,2),
    prev_read_at timestamptz,
    recorded_by  uuid          NOT NULL,
    recorded_at  timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT meter_readings_tenant_id_id_key UNIQUE (tenant_id, id),
    CONSTRAINT meter_readings_seq_key UNIQUE (tenant_id, meter_id, seq),
    -- The target of the chain foreign key below.
    CONSTRAINT meter_readings_chain_key UNIQUE (tenant_id, meter_id, seq, value, read_at),
    -- At most one successor per reading: concurrent writers cannot both win.
    CONSTRAINT meter_readings_one_successor UNIQUE (tenant_id, meter_id, prev_seq),
    CONSTRAINT meter_readings_meter_fk FOREIGN KEY (tenant_id, meter_id)
        REFERENCES public.asset_meters (tenant_id, id),
    CONSTRAINT meter_readings_prev_fk FOREIGN KEY (tenant_id, meter_id, prev_seq, prev_value, prev_read_at)
        REFERENCES public.meter_readings (tenant_id, meter_id, seq, value, read_at),
    CONSTRAINT meter_readings_recorder_fk FOREIGN KEY (tenant_id, recorded_by)
        REFERENCES public.users (tenant_id, id),
    CONSTRAINT meter_readings_kind_check CHECK (kind IN ('READING', 'RESET')),
    CONSTRAINT meter_readings_value_check CHECK (value >= 0),
    CONSTRAINT meter_readings_delta_check CHECK (delta >= 0),
    -- The first reading has no predecessor; every later one has exactly the
    -- one with seq - 1 (the foreign key makes the copied values true).
    CONSTRAINT meter_readings_chain_check CHECK (
        (seq = 1 AND prev_seq IS NULL AND prev_value IS NULL AND prev_read_at IS NULL)
        OR (seq > 1 AND prev_seq = seq - 1 AND prev_value IS NOT NULL AND prev_read_at IS NOT NULL)),
    -- A reset needs something to reset from.
    CONSTRAINT meter_readings_reset_check CHECK (kind = 'READING' OR seq > 1),
    -- Time does not run backwards in the log.
    CONSTRAINT meter_readings_time_check CHECK (prev_read_at IS NULL OR read_at >= prev_read_at),
    -- The value does not run backwards, except by a recorded reset.
    CONSTRAINT meter_readings_monotonic_check CHECK (kind = 'RESET' OR prev_value IS NULL OR value >= prev_value),
    CONSTRAINT meter_readings_delta_rule_check CHECK (
        (prev_value IS NULL AND delta = 0)
        OR (kind = 'RESET' AND delta = 0)
        OR (kind = 'READING' AND prev_value IS NOT NULL AND delta = value - prev_value)),
    CONSTRAINT meter_readings_reason_check CHECK (
        (kind = 'RESET' AND reason IS NOT NULL AND reason = btrim(reason) AND length(reason) BETWEEN 3 AND 200)
        OR (kind = 'READING' AND reason IS NULL))
);

COMMENT ON TABLE public.meter_readings IS
    'Append-only log of meter values. A READING never goes below the one before; only a RESET with a reason does.';

CREATE INDEX meter_readings_time_idx ON public.meter_readings (tenant_id, meter_id, read_at, seq);

SELECT public.enable_tenant_rls('public.meter_readings');
GRANT SELECT ON public.meter_readings TO app_runtime;
GRANT INSERT (id, meter_id, seq, kind, value, delta, read_at, reason, prev_seq, prev_value, prev_read_at, recorded_by)
    ON public.meter_readings TO app_runtime;

-- +goose StatementBegin
CREATE FUNCTION public.meter_readings_append_only() RETURNS trigger
    LANGUAGE plpgsql VOLATILE
    SET search_path = pg_catalog, pg_temp
AS $$
BEGIN
    RAISE EXCEPTION 'meter_readings is append-only'
        USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER meter_readings_append_only
    BEFORE UPDATE OR DELETE ON public.meter_readings
    FOR EACH ROW EXECUTE FUNCTION public.meter_readings_append_only();
CREATE TRIGGER meter_readings_no_truncate
    BEFORE TRUNCATE ON public.meter_readings
    FOR EACH STATEMENT EXECUTE FUNCTION public.meter_readings_append_only();

-- Adding a meter and resetting one are part of the asset's history; ordinary
-- readings are not (they would drown the timeline; the log has them).
ALTER TABLE public.asset_events DROP CONSTRAINT asset_events_type_check;
ALTER TABLE public.asset_events ADD CONSTRAINT asset_events_type_check CHECK (
    type IN ('CREATED', 'UPDATED', 'MOVED', 'INSTALLED', 'REMOVED', 'CONDITION_CHANGED',
             'STATUS_CHANGED', 'CUSTODIAN_CHANGED', 'ATTACHMENT_ADDED', 'ATTACHMENT_REMOVED',
             'METER_ADDED', 'METER_RESET'));

-- +goose Down

DROP TABLE public.meter_readings;
DROP FUNCTION public.meter_readings_append_only();
DROP TABLE public.asset_meters;
ALTER TABLE public.asset_events DROP CONSTRAINT asset_events_type_check;
ALTER TABLE public.asset_events ADD CONSTRAINT asset_events_type_check CHECK (
    type IN ('CREATED', 'UPDATED', 'MOVED', 'INSTALLED', 'REMOVED', 'CONDITION_CHANGED',
             'STATUS_CHANGED', 'CUSTODIAN_CHANGED', 'ATTACHMENT_ADDED', 'ATTACHMENT_REMOVED'));
