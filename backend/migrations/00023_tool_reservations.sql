-- Tool reservations and loan tracking on work orders (issue #28):
--   * btree_gist extension for non-overlapping reservation exclusion constraint;
--   * wo_tools: lifecycle status (RENCANA -> DIPESAN -> DIPINJAM -> DIKEMBALIKAN / DIBATALKAN),
--               reservation window, borrower, checkout/return audit columns, return condition & notes,
--               and previous_asset_status for restoring asset status on return.

-- +goose Up

SET LOCAL lock_timeout = '10s';

CREATE EXTENSION IF NOT EXISTS btree_gist;

ALTER TABLE public.wo_tools
    ADD COLUMN status                text        NOT NULL DEFAULT 'RENCANA',
    ADD COLUMN reserved_from         timestamptz,
    ADD COLUMN reserved_until        timestamptz,
    ADD COLUMN borrower_employee_id  uuid,
    ADD COLUMN checked_out_at        timestamptz,
    ADD COLUMN checked_out_by        uuid,
    ADD COLUMN returned_at           timestamptz,
    ADD COLUMN returned_by           uuid,
    ADD COLUMN return_condition_id   uuid,
    ADD COLUMN return_notes          text        NOT NULL DEFAULT '',
    ADD COLUMN previous_asset_status text        NOT NULL DEFAULT '',
    ADD CONSTRAINT wo_tools_borrower_employee_fk FOREIGN KEY (tenant_id, borrower_employee_id)
        REFERENCES public.employees (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT wo_tools_checked_out_by_fk FOREIGN KEY (tenant_id, checked_out_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT wo_tools_returned_by_fk FOREIGN KEY (tenant_id, returned_by)
        REFERENCES public.users (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT wo_tools_return_condition_fk FOREIGN KEY (tenant_id, return_condition_id)
        REFERENCES public.asset_conditions (tenant_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT wo_tools_status_check CHECK (
        status IN ('RENCANA', 'DIPESAN', 'DIPINJAM', 'DIKEMBALIKAN', 'DIBATALKAN')),
    ADD CONSTRAINT wo_tools_reserved_range_check CHECK (
        (reserved_from IS NULL AND reserved_until IS NULL)
        OR (reserved_from IS NOT NULL AND reserved_until IS NOT NULL AND reserved_until > reserved_from)),
    ADD CONSTRAINT wo_tools_reserved_shape_check CHECK (
        status NOT IN ('DIPESAN', 'DIPINJAM')
        OR (tool_asset_id IS NOT NULL AND reserved_from IS NOT NULL AND reserved_until IS NOT NULL)),
    ADD CONSTRAINT wo_tools_checkout_shape_check CHECK (
        status NOT IN ('DIPINJAM', 'DIKEMBALIKAN')
        OR (checked_out_at IS NOT NULL AND checked_out_by IS NOT NULL)),
    ADD CONSTRAINT wo_tools_return_shape_check CHECK (
        (status <> 'DIKEMBALIKAN' AND returned_at IS NULL AND returned_by IS NULL)
        OR (status = 'DIKEMBALIKAN' AND returned_at IS NOT NULL AND returned_by IS NOT NULL)),
    ADD CONSTRAINT wo_tools_return_notes_check CHECK (char_length(return_notes) <= 1000),
    ADD CONSTRAINT wo_tools_prev_status_check CHECK (
        previous_asset_status IN ('', 'DIPESAN', 'AKTIF', 'IDLE'));

ALTER TABLE public.wo_tools
    ADD CONSTRAINT wo_tools_no_overlap_excl
    EXCLUDE USING gist (
        tenant_id WITH =,
        tool_asset_id WITH =,
        tstzrange(reserved_from, reserved_until, '[)') WITH &&
    )
    WHERE (
        tool_asset_id IS NOT NULL
        AND reserved_from IS NOT NULL
        AND reserved_until IS NOT NULL
        AND status IN ('DIPESAN', 'DIPINJAM')
    );

CREATE UNIQUE INDEX wo_tools_active_loan_uniq
    ON public.wo_tools (tenant_id, tool_asset_id)
    WHERE tool_asset_id IS NOT NULL AND status = 'DIPINJAM';

CREATE INDEX wo_tools_unreturned_idx
    ON public.wo_tools (tenant_id, reserved_until ASC, id ASC)
    WHERE status = 'DIPINJAM';

CREATE INDEX wo_tools_asset_schedule_idx
    ON public.wo_tools (tenant_id, tool_asset_id, reserved_from ASC)
    WHERE tool_asset_id IS NOT NULL AND status IN ('DIPESAN', 'DIPINJAM');

CREATE INDEX wo_tools_borrower_idx
    ON public.wo_tools (tenant_id, borrower_employee_id)
    WHERE borrower_employee_id IS NOT NULL;

GRANT INSERT (
    status, reserved_from, reserved_until, borrower_employee_id,
    checked_out_at, checked_out_by, returned_at, returned_by,
    return_condition_id, return_notes, previous_asset_status
) ON public.wo_tools TO app_runtime;

GRANT UPDATE (
    status, reserved_from, reserved_until, borrower_employee_id,
    checked_out_at, checked_out_by, returned_at, returned_by,
    return_condition_id, return_notes, previous_asset_status
) ON public.wo_tools TO app_runtime;


-- +goose Down

SET LOCAL lock_timeout = '10s';

DROP INDEX public.wo_tools_borrower_idx;
DROP INDEX public.wo_tools_asset_schedule_idx;
DROP INDEX public.wo_tools_unreturned_idx;
DROP INDEX public.wo_tools_active_loan_uniq;

ALTER TABLE public.wo_tools
    DROP CONSTRAINT wo_tools_no_overlap_excl,
    DROP CONSTRAINT wo_tools_prev_status_check,
    DROP CONSTRAINT wo_tools_return_notes_check,
    DROP CONSTRAINT wo_tools_return_shape_check,
    DROP CONSTRAINT wo_tools_checkout_shape_check,
    DROP CONSTRAINT wo_tools_reserved_shape_check,
    DROP CONSTRAINT wo_tools_reserved_range_check,
    DROP CONSTRAINT wo_tools_status_check,
    DROP CONSTRAINT wo_tools_return_condition_fk,
    DROP CONSTRAINT wo_tools_returned_by_fk,
    DROP CONSTRAINT wo_tools_checked_out_by_fk,
    DROP CONSTRAINT wo_tools_borrower_employee_fk,
    DROP COLUMN previous_asset_status,
    DROP COLUMN return_notes,
    DROP COLUMN return_condition_id,
    DROP COLUMN returned_by,
    DROP COLUMN returned_at,
    DROP COLUMN checked_out_by,
    DROP COLUMN checked_out_at,
    DROP COLUMN borrower_employee_id,
    DROP COLUMN reserved_until,
    DROP COLUMN reserved_from,
    DROP COLUMN status;
