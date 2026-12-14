package stocktakes

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
)

// Status is the lifecycle state of a stocktake session.
type Status string

const (
	StatusDraft            Status = "DRAFT"
	StatusBerjalan         Status = "BERJALAN"
	StatusRekonsiliasi     Status = "REKONSILIASI"
	StatusMenungguApproval Status = "MENUNGGU_APPROVAL"
	StatusSelesai          Status = "SELESAI"
	StatusDibatalkan       Status = "DIBATALKAN"
)

// Valid reports whether s is a known stocktake status.
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusBerjalan, StatusRekonsiliasi, StatusMenungguApproval, StatusSelesai, StatusDibatalkan:
		return true
	default:
		return false
	}
}

// ScanMethod records whether a stocktake count was captured via QR scan or manual code entry.
type ScanMethod string

const (
	ScanMethodQR     ScanMethod = "QR"
	ScanMethodManual ScanMethod = "MANUAL"
)

// Valid reports whether m is a known scan method.
func (m ScanMethod) Valid() bool {
	return m == ScanMethodQR || m == ScanMethodManual
}

// BatchItemOutcome reports whether a submitted offline/online count item was newly inserted or already present.
type BatchItemOutcome string

const (
	OutcomeAccepted  BatchItemOutcome = "ACCEPTED"
	OutcomeDuplicate BatchItemOutcome = "DUPLICATE"
)

// Limits and defaults.
const (
	DefaultListLimit = 50
	MaxListLimit     = 200
	MaxOffset        = 100000
	MaxBatchSize     = 200
	MaxAssignees     = 50

	maxTitleRunes          = 200
	maxNotesRunes          = 2000
	maxCountNotesRunes     = 1000
	maxIdempotencyKeyRunes = 128
	maxScannedCodeRunes    = 256
)

// Data names the scope columns on stocktakes for authz.Filter.
// Per spec 3.9, stocktake sessions are scoped by company and site (no department).
func Data(alias string) authz.DataType {
	return authz.DataType{
		Companies: []string{alias + ".company_id"},
		Sites:     []string{alias + ".site_id"},
	}
}

// Stocktake is an enriched stocktake session summary row.
type Stocktake struct {
	ID                       uuid.UUID
	SessionNo                string
	Title                    string
	CompanyID                uuid.UUID
	SiteID                   uuid.UUID
	SiteCode                 string
	SiteName                 string
	LocationID               *uuid.UUID
	LocationName             string
	CategoryID               *uuid.UUID
	CategoryName             string
	Status                   Status
	PeriodStart              string
	PeriodEnd                string
	Notes                    string
	ExpectedCount            int
	CountedCount             int
	RegisteredCount          int
	UnregisteredCount        int
	AssigneeCount            int
	CurrentApprovalRequestID *uuid.UUID
	CreatedBy                uuid.UUID
	CreatedByName            string
	StartedAt                *time.Time
	ReconciliationStartedAt  *time.Time
	CompletedAt              *time.Time
	Version                  int32
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

// Assignee is one user assigned to count a stocktake session.
type Assignee struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	DisplayName string
	Email       string
	CreatedAt   time.Time
}

// StocktakeDetail is a stocktake session with its assigned counters.
type StocktakeDetail struct {
	Stocktake
	Assignees []Assignee
}

// Summary holds status counts across visible stocktake sessions.
type Summary struct {
	TotalDraft       int
	TotalRunning     int
	TotalReconciling int
	TotalCompleted   int
}

// ListFilter narrows List.
type ListFilter struct {
	Status Status
	SiteID uuid.UUID
	Query  string
	Limit  int
	Offset int
}

// ListResult is a paginated list of stocktake sessions plus status summary counts.
type ListResult struct {
	Items   []Stocktake
	Total   int
	Summary Summary
}

// CountItem is one recorded field scan in a stocktake session.
type CountItem struct {
	ID                    uuid.UUID
	StocktakeID           uuid.UUID
	IdempotencyKey        string
	ScannedCode           string
	AssetID               *uuid.UUID
	AssetCode             string
	AssetName             string
	AssetStatus           string
	AssetSiteID           *uuid.UUID
	AssetLocationID       *uuid.UUID
	AssetLocationName     string
	ObservedLocationID    *uuid.UUID
	ObservedLocationName  string
	ObservedConditionID   *uuid.UUID
	ObservedConditionCode string
	ObservedConditionName string
	ScanMethod            ScanMethod
	ScannedAt             time.Time
	SyncedAt              time.Time
	CountedBy             uuid.UUID
	CountedByName         string
	Notes                 string
}

// CountListFilter narrows ListCounts.
type CountListFilter struct {
	RegisteredOnly *bool
	Query          string
	Limit          int
	Offset         int
}

// CountListResult is a paginated list of count items for one session.
type CountListResult struct {
	Items []CountItem
	Total int
}

// CreateInput creates a new DRAFT stocktake session.
type CreateInput struct {
	Title           string
	SiteID          uuid.UUID
	LocationID      *uuid.UUID
	CategoryID      *uuid.UUID
	PeriodStart     string
	PeriodEnd       string
	Notes           string
	AssigneeUserIDs []uuid.UUID
}

// Validate normalizes and validates CreateInput.
func (in *CreateInput) Validate() error {
	fields := map[string]string{}

	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		fields["title"] = "required"
	} else if utf8.RuneCountInString(in.Title) > maxTitleRunes {
		fields["title"] = "too_long"
	} else if !isValidText(in.Title, false) {
		fields["title"] = "invalid_characters"
	}

	if in.SiteID == uuid.Nil {
		fields["site_id"] = "required"
	}

	if in.LocationID != nil && *in.LocationID == uuid.Nil {
		in.LocationID = nil
	}
	if in.CategoryID != nil && *in.CategoryID == uuid.Nil {
		in.CategoryID = nil
	}

	in.PeriodStart = strings.TrimSpace(in.PeriodStart)
	var startDate time.Time
	startValid := false
	if in.PeriodStart == "" {
		fields["period_start"] = "required"
	} else if parsed, err := time.Parse(time.DateOnly, in.PeriodStart); err != nil || parsed.Format(time.DateOnly) != in.PeriodStart {
		fields["period_start"] = "invalid_format"
	} else {
		startDate = parsed
		startValid = true
	}

	in.PeriodEnd = strings.TrimSpace(in.PeriodEnd)
	if in.PeriodEnd == "" {
		fields["period_end"] = "required"
	} else if parsed, err := time.Parse(time.DateOnly, in.PeriodEnd); err != nil || parsed.Format(time.DateOnly) != in.PeriodEnd {
		fields["period_end"] = "invalid_format"
	} else if startValid && parsed.Before(startDate) {
		fields["period_end"] = "before_period_start"
	}

	in.Notes = strings.TrimSpace(in.Notes)
	if utf8.RuneCountInString(in.Notes) > maxNotesRunes {
		fields["notes"] = "too_long"
	} else if !isValidText(in.Notes, true) {
		fields["notes"] = "invalid_characters"
	}

	if len(in.AssigneeUserIDs) > 0 {
		seen := make(map[uuid.UUID]struct{}, len(in.AssigneeUserIDs))
		dedup := make([]uuid.UUID, 0, len(in.AssigneeUserIDs))
		hasNil := false
		for _, id := range in.AssigneeUserIDs {
			if id == uuid.Nil {
				hasNil = true
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			dedup = append(dedup, id)
		}
		if hasNil {
			fields["assignee_user_ids"] = "invalid"
		} else if len(dedup) > MaxAssignees {
			fields["assignee_user_ids"] = "too_many"
		} else {
			in.AssigneeUserIDs = dedup
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// BatchCountItemInput is one count item inside a batch sync request.
type BatchCountItemInput struct {
	IdempotencyKey      string
	ScannedCode         string
	ObservedLocationID  *uuid.UUID
	ObservedConditionID *uuid.UUID
	ScanMethod          ScanMethod
	ScannedAt           time.Time
	Notes               string
}

// BatchCountsInput submits one or more field counts (online or from offline queue).
type BatchCountsInput struct {
	Items []BatchCountItemInput
}

// Validate normalizes and validates BatchCountsInput.
func (in *BatchCountsInput) Validate() error {
	fields := map[string]string{}

	if len(in.Items) == 0 {
		fields["items"] = "required"
	} else if len(in.Items) > MaxBatchSize {
		fields["items"] = "too_many"
	}

	for i := range in.Items {
		item := &in.Items[i]
		prefix := fmt.Sprintf("items[%d].", i)

		item.IdempotencyKey = strings.TrimSpace(item.IdempotencyKey)
		if item.IdempotencyKey == "" {
			fields[prefix+"idempotency_key"] = "required"
		} else if utf8.RuneCountInString(item.IdempotencyKey) > maxIdempotencyKeyRunes {
			fields[prefix+"idempotency_key"] = "too_long"
		} else if !isValidText(item.IdempotencyKey, false) {
			fields[prefix+"idempotency_key"] = "invalid_characters"
		}

		item.ScannedCode = strings.TrimSpace(item.ScannedCode)
		if item.ScannedCode == "" {
			fields[prefix+"scanned_code"] = "required"
		} else if utf8.RuneCountInString(item.ScannedCode) > maxScannedCodeRunes {
			fields[prefix+"scanned_code"] = "too_long"
		} else if !isValidText(item.ScannedCode, false) {
			fields[prefix+"scanned_code"] = "invalid_characters"
		}

		if item.ObservedLocationID != nil && *item.ObservedLocationID == uuid.Nil {
			item.ObservedLocationID = nil
		}
		if item.ObservedConditionID != nil && *item.ObservedConditionID == uuid.Nil {
			item.ObservedConditionID = nil
		}

		if item.ScanMethod == "" {
			item.ScanMethod = ScanMethodQR
		} else if !item.ScanMethod.Valid() {
			fields[prefix+"scan_method"] = "invalid"
		}

		if item.ScannedAt.IsZero() {
			fields[prefix+"scanned_at"] = "required"
		}

		item.Notes = strings.TrimSpace(item.Notes)
		if utf8.RuneCountInString(item.Notes) > maxCountNotesRunes {
			fields[prefix+"notes"] = "too_long"
		} else if !isValidText(item.Notes, true) {
			fields[prefix+"notes"] = "invalid_characters"
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// BatchItemResult describes the per-item outcome of RecordCountsBatch.
type BatchItemResult struct {
	IdempotencyKey string
	CountID        uuid.UUID
	Outcome        BatchItemOutcome
	AssetID        *uuid.UUID
	AssetCode      string
	AssetName      string
	Registered     bool
}

// BatchCountsResult summarizes RecordCountsBatch.
type BatchCountsResult struct {
	Items          []BatchItemResult
	AcceptedCount  int
	DuplicateCount int
}

// ExtractAssetLookup parses a scanned QR payload or manual asset code into either
// an asset UUID or a trimmed manual asset code.
//
// Supported UUID forms:
//   - QR label URL: "{base}/assets/{uuid}" (from qrlabel.AssetURL)
//   - Indonesian route URL: "{base}/aset/{uuid}"
//   - Relative path: "/assets/{uuid}" or "/aset/{uuid}"
//   - Raw UUID string: "{uuid}"
//
// Any other non-empty string is returned as a trimmed manual asset code.
func ExtractAssetLookup(raw string) (assetID *uuid.UUID, code string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, ""
	}
	if id, err := uuid.Parse(trimmed); err == nil {
		return &id, ""
	}

	path := trimmed
	if u, err := url.Parse(trimmed); err == nil && u.Path != "" {
		path = u.Path
	}

	segments := strings.Split(strings.Trim(path, "/"), "/")
	for i := 0; i+1 < len(segments); i++ {
		seg := segments[i]
		if strings.EqualFold(seg, "assets") || strings.EqualFold(seg, "aset") {
			if id, err := uuid.Parse(segments[i+1]); err == nil {
				return &id, ""
			}
		}
	}

	return nil, trimmed
}

func isValidText(s string, allowMultiline bool) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == 0 {
			return false
		}
		if allowMultiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
