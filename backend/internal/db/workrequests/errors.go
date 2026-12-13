package workrequests

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

var (
	// ErrNotFound: no such work request, asset, or photo in this tenant, or outside scope.
	ErrNotFound = errors.New("workrequests: not found")
	// ErrValidation: request payload failed domain validation.
	ErrValidation = errors.New("workrequests: validation failed")
	// ErrVersionConflict: work request changed since it was read.
	ErrVersionConflict = errors.New("workrequests: version conflict")
	// ErrAlreadyDecided: work request is no longer open.
	ErrAlreadyDecided = errors.New("workrequests: request already decided")
	// ErrReasonRequired: rejecting a work request requires a non-empty reason.
	ErrReasonRequired = errors.New("workrequests: rejection reason is required")
	// ErrTooManyPhotos: work request already has MaxPhotosPerRequest photos.
	ErrTooManyPhotos = errors.New("workrequests: too many photos on this work request")
	// ErrForbidden: caller is not allowed to perform this operation.
	ErrForbidden = errors.New("workrequests: forbidden")
	// ErrBusy: lock timeout or deadlock; caller may retry.
	ErrBusy = errors.New("workrequests: busy, try again")
)

// ValidationError carries field-level validation codes and wraps ErrValidation.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for field, code := range e.Fields {
		parts = append(parts, field+"="+code)
	}
	slices.Sort(parts)
	return "workrequests: validation failed: " + strings.Join(parts, ", ")
}

func (e *ValidationError) Unwrap() error { return ErrValidation }

func fieldErr(field, code string) error {
	return &ValidationError{Fields: map[string]string{field: code}}
}

var fkConstraintFields = map[string]string{
	"work_requests_asset_fk":             "asset_id",
	"work_requests_company_fk":           "company_id",
	"work_requests_site_fk":              "site_id",
	"work_requests_department_fk":        "department_id",
	"work_requests_reported_by_fk":       "reported_by",
	"work_requests_verified_by_fk":       "verified_by",
	"work_request_photos_request_fk":     "work_request_id",
	"work_request_photos_uploaded_by_fk": "uploaded_by",
}

func mapPGError(err error, op string) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, db.ErrNoRows):
		return ErrNotFound
	case errors.Is(err, ErrNotFound),
		errors.Is(err, ErrValidation),
		errors.Is(err, ErrVersionConflict),
		errors.Is(err, ErrAlreadyDecided),
		errors.Is(err, ErrReasonRequired),
		errors.Is(err, ErrTooManyPhotos),
		errors.Is(err, ErrForbidden),
		errors.Is(err, ErrBusy):
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "55P03", "40P01":
			return fmt.Errorf("%w: %w", ErrBusy, err)
		case "23505":
			return fmt.Errorf("%w: duplicate %s", ErrValidation, pgErr.ConstraintName)
		case "23503":
			if field, ok := fkConstraintFields[pgErr.ConstraintName]; ok {
				return fieldErr(field, "not_found")
			}
			return fmt.Errorf("%w: invalid reference %s", ErrValidation, pgErr.ConstraintName)
		case "23514":
			if pgErr.ConstraintName == "work_requests_rejection_reason_check" {
				return ErrReasonRequired
			}
			return fmt.Errorf("%w: constraint %s", ErrValidation, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("workrequests: %s: %w", op, err)
}
