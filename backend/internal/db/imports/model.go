// Package imports is the bulk import of master data from CSV/XLSX
// (issue #16, docs/import.md): vendors, locations, employees, and assets.
//
// The flow has two background steps, each a River job that carries its
// tenant (ADR-0007):
//
//  1. Validate: read the uploaded file, then run every row through the same
//     create function the API uses (assets.CreateIn, vendors.CreateIn, ...)
//     inside ONE transaction that is rolled back at the end, each row behind
//     a savepoint. So "valid" means "would have been created just now", under
//     the rules of the domain and the scope of the uploader, and not one
//     rule is written twice. The verdict per row is stored.
//  2. Apply (after the user looked at the preview): create the valid rows,
//     each in its own transaction together with the mark "this row made that
//     record" (import_rows.entity_id). A job that runs again skips rows that
//     carry the mark, so it never creates a record twice.
//
// Rows of the file are personal data at worst (employee names, vendor
// contacts), so nothing of them is stored or logged: a result row is a row
// number, a status, and error codes with the column they are about.
package imports

import (
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/importfile"
)

// Kind is what an import creates.
type Kind string

// The kinds that can be imported. Stock (spec 4.1) waits for the stock
// module (spec 4.2, not built yet): the table has no kind for it.
const (
	KindAsset    Kind = "ASSET"
	KindLocation Kind = "LOCATION"
	KindEmployee Kind = "EMPLOYEE"
	KindVendor   Kind = "VENDOR"
)

// Kinds lists the importable kinds in display order.
var Kinds = []Kind{KindAsset, KindLocation, KindEmployee, KindVendor}

// ParseKind returns the kind named by s ("ASSET", "asset", ...).
func ParseKind(s string) (Kind, bool) {
	for _, k := range Kinds {
		if string(k) == s || string(k) == upper(s) {
			return k, true
		}
	}
	return "", false
}

// Status is where an import is in its life.
type Status string

const (
	StatusUploading  Status = "UPLOADING"
	StatusValidating Status = "VALIDATING"
	StatusValidated  Status = "VALIDATED"
	StatusApplying   Status = "APPLYING"
	StatusApplied    Status = "APPLIED"
	StatusFailed     Status = "FAILED"
)

// Row statuses.
const (
	RowValid   = "VALID"
	RowError   = "ERROR"
	RowApplied = "APPLIED"
)

// Job is one import.
type Job struct {
	ID          uuid.UUID
	Kind        Kind
	Status      Status
	FileName    string
	Format      importfile.Format
	SizeBytes   int64
	ObjectKey   string
	SHA256      string
	TotalRows   int
	ValidRows   int
	ErrorRows   int
	AppliedRows int
	SkipErrors  bool
	FailureCode string
	CreatedBy   uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ValidatedAt *time.Time
	AppliedAt   *time.Time
}

// RowProblem says what is wrong in one column. Code is a short code
// ("required", "not_found", ...); the values of the row are never in it.
type RowProblem struct {
	Column string `json:"column"`
	Code   string `json:"code"`
}

// Row is the result of one row of the file.
type Row struct {
	No     int
	Status string
	Errors []RowProblem
}

var (
	// ErrNotFound: no such import of this user.
	ErrNotFound = errors.New("imports: not found")
	// ErrWrongState: the import is not in a state that allows this.
	ErrWrongState = errors.New("imports: wrong state for this action")
	// ErrHasErrors: some rows have errors and the caller did not say to skip them.
	ErrHasErrors = errors.New("imports: rows with errors")
	// ErrNothingToApply: no valid row.
	ErrNothingToApply = errors.New("imports: no valid rows")
	// ErrForbidden: the user may not import this kind.
	ErrForbidden = errors.New("imports: forbidden")
	// ErrInvalid: the request is malformed (kind, size, type, name).
	ErrInvalid = errors.New("imports: invalid request")
	// ErrBusy: lost a lock or deadlock. Safe to retry.
	ErrBusy = errors.New("imports: busy, try again")
)

// FileError is a file the server cannot accept; Code says why.
type FileError struct{ Code string }

func (e *FileError) Error() string { return "imports: file refused: " + e.Code }
