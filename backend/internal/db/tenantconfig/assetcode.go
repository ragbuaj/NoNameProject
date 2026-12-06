package tenantconfig

import (
	"context"
	"errors"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

// FormatConfig is the asset code format of the tenant. Version is 0 and
// Configured false while the tenant still uses the default.
type FormatConfig struct {
	Format     Format
	Version    int32
	Configured bool
}

// readFormat loads the tenant's format inside tx, or the default.
func readFormat(ctx context.Context, tx db.Tx) (FormatConfig, error) {
	var c FormatConfig
	var width int16
	err := tx.QueryRow(ctx, `SELECT format, no_width, version FROM public.asset_code_formats`).Scan(&c.Format.Pattern, &width, &c.Version)
	if errors.Is(err, db.ErrNoRows) {
		return FormatConfig{Format: DefaultAssetFormat()}, nil
	}
	if err != nil {
		return FormatConfig{}, err
	}
	c.Format.NoWidth = int(width)
	c.Configured = true
	return c, nil
}

// GetAssetCodeFormat returns the tenant's asset code format.
func (s *Store) GetAssetCodeFormat(ctx context.Context) (FormatConfig, error) {
	var c FormatConfig
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		c, err = readFormat(ctx, tx)
		return err
	})
	if err != nil {
		return FormatConfig{}, wrap(err, "get format")
	}
	return c, nil
}

// PutAssetCodeFormat sets the format if the tenant is still at version
// (0 while on the default). It changes codes of assets created from now on
// only; existing codes are not rewritten. f must be valid. Errors:
// ErrVersionConflict, ErrBusy.
func (s *Store) PutAssetCodeFormat(ctx context.Context, version int32, f Format) (FormatConfig, error) {
	var c FormatConfig
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var tag int64
		if version == 0 {
			t, err := tx.Exec(ctx, `
				INSERT INTO public.asset_code_formats (format, no_width) VALUES ($1, $2)
				ON CONFLICT (tenant_id) DO NOTHING`, f.Pattern, f.NoWidth)
			if err != nil {
				return err
			}
			tag = t.RowsAffected()
		} else {
			t, err := tx.Exec(ctx, `
				UPDATE public.asset_code_formats
				   SET format = $1, no_width = $2, version = version + 1, updated_at = now()
				 WHERE version = $3`, f.Pattern, f.NoWidth, version)
			if err != nil {
				return err
			}
			tag = t.RowsAffected()
		}
		if tag == 0 {
			return ErrVersionConflict
		}
		var err error
		c, err = readFormat(ctx, tx)
		return err
	})
	if err != nil {
		return FormatConfig{}, wrap(err, "put format")
	}
	return c, nil
}

// NextAssetCode is the one way to get a new asset code (used by asset
// creation, #12). Call it inside the transaction that inserts the asset,
// with the site code and the category code of that asset: the number is
// taken from a per-prefix counter whose row stays locked until tx ends, so
// two concurrent creations never get the same code, and a rolled back
// asset does not burn a number. The tenant comes from tx (RLS). Codes
// start at 1 and are never reused. The asset table's UNIQUE (tenant_id,
// asset_code) stays the last line of defence, for example against a code
// typed by hand or imported. Errors: ErrBadCodePart, ErrCodeTooLong,
// ErrBusy (the caller sets lock_timeout; it is not set here).
func NextAssetCode(ctx context.Context, tx db.Tx, siteCode, categoryCode string) (string, error) {
	if !ValidPart(siteCode) || !ValidPart(categoryCode) {
		return "", ErrBadCodePart
	}
	cfg, err := readFormat(ctx, tx)
	if err != nil {
		return "", wrap(err, "next code: format")
	}
	f := cfg.Format
	prefix := f.Prefix(siteCode, categoryCode)
	if len(prefix) > MaxCodeLen-f.NoWidth {
		return "", ErrCodeTooLong
	}
	var no int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO public.asset_code_counters (prefix, last_no) VALUES ($1, 1)
		ON CONFLICT (tenant_id, prefix) DO UPDATE SET last_no = asset_code_counters.last_no + 1
		RETURNING last_no`, prefix).Scan(&no); err != nil {
		return "", wrap(err, "next code: counter")
	}
	code := f.Render(siteCode, categoryCode, no)
	if len(code) > MaxCodeLen {
		return "", ErrCodeTooLong
	}
	return code, nil
}
