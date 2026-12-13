package workrequests

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
)

// Urgency is the severity level of a damage report.
type Urgency string

const (
	UrgencyLow      Urgency = "LOW"
	UrgencyMedium   Urgency = "MEDIUM"
	UrgencyHigh     Urgency = "HIGH"
	UrgencyCritical Urgency = "CRITICAL"
)

// Valid reports whether u is a known urgency value.
func (u Urgency) Valid() bool {
	switch u {
	case UrgencyLow, UrgencyMedium, UrgencyHigh, UrgencyCritical:
		return true
	default:
		return false
	}
}

// Status is the review lifecycle state of a work request.
type Status string

const (
	StatusOpen     Status = "OPEN"
	StatusVerified Status = "VERIFIED"
	StatusRejected Status = "REJECTED"
)

// Valid reports whether s is a known work request status.
func (s Status) Valid() bool {
	switch s {
	case StatusOpen, StatusVerified, StatusRejected:
		return true
	default:
		return false
	}
}

// PhotoStatus tracks whether a work request photo upload has been verified in storage.
type PhotoStatus string

const (
	PhotoStatusPending PhotoStatus = "PENDING"
	PhotoStatusReady   PhotoStatus = "READY"
)

// Limits and defaults.
const (
	MaxPhotosPerRequest = 5
	MaxPhotoBytes       = 10 << 20
	DefaultListLimit    = 50
	MaxListLimit        = 200

	maxTitleRunes       = 200
	maxDescriptionRunes = 4000
	maxNoteRunes        = 1000
	maxFileNameRunes    = 100

	EventDamageReported = "DAMAGE_REPORTED"
)

var allowedPhotoContentTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
}

// WorkRequest is a damage report submitted against an asset.
type WorkRequest struct {
	ID               uuid.UUID
	RequestNo        string
	AssetID          uuid.UUID
	AssetCode        string
	AssetName        string
	CompanyID        uuid.UUID
	SiteID           uuid.UUID
	SiteName         string
	DepartmentID     *uuid.UUID
	Title            string
	Description      string
	Urgency          Urgency
	ReportedBy       uuid.UUID
	ReporterName     string
	ReportedAt       time.Time
	Status           Status
	VerifiedBy       *uuid.UUID
	VerifierName     string
	VerifiedAt       *time.Time
	VerificationNote string
	RejectionReason  string
	WorkOrderID      *uuid.UUID
	Version          int32
	CreatedAt        time.Time
	UpdatedAt        time.Time
	Photos           []Photo
}

// Photo is an evidence image attached to a work request.
type Photo struct {
	ID            uuid.UUID
	WorkRequestID uuid.UUID
	FileName      string
	ContentType   string
	SizeBytes     int64
	Status        PhotoStatus
	UploadedBy    uuid.UUID
	CreatedAt     time.Time
}

// CreateInput holds fields for creating a new work request.
type CreateInput struct {
	AssetID     uuid.UUID
	Title       string
	Description string
	Urgency     Urgency
}

// ListFilter narrows WorkRequest listing queries.
type ListFilter struct {
	Status  Status
	Urgency Urgency
	AssetID uuid.UUID
	Query   string
	Limit   int
}

// Data names the scope columns on work_requests for authz.Filter.
func Data(alias string) authz.DataType {
	return authz.DataType{
		Companies:  []string{alias + ".company_id"},
		Sites:      []string{alias + ".site_id"},
		Department: alias + ".department_id",
	}
}

// Validate normalizes and validates CreateInput.
func (in *CreateInput) Validate() error {
	fields := map[string]string{}

	if in.AssetID == uuid.Nil {
		fields["asset_id"] = "required"
	}

	in.Title = strings.TrimSpace(in.Title)
	switch {
	case in.Title == "":
		fields["title"] = "required"
	case !isValidText(in.Title, false):
		fields["title"] = "invalid_characters"
	case utf8.RuneCountInString(in.Title) > maxTitleRunes:
		fields["title"] = "too_long"
	}

	in.Description = strings.TrimSpace(in.Description)
	if in.Description != "" {
		switch {
		case !isValidText(in.Description, true):
			fields["description"] = "invalid_characters"
		case utf8.RuneCountInString(in.Description) > maxDescriptionRunes:
			fields["description"] = "too_long"
		}
	}

	if in.Urgency == "" {
		in.Urgency = UrgencyMedium
	} else if !in.Urgency.Valid() {
		fields["urgency"] = "invalid"
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// ValidateNote validates an optional verification note.
func ValidateNote(note string) (string, error) {
	trimmed := strings.TrimSpace(note)
	if trimmed == "" {
		return "", nil
	}
	if !isValidText(trimmed, true) {
		return "", fieldErr("note", "invalid_characters")
	}
	if utf8.RuneCountInString(trimmed) > maxNoteRunes {
		return "", fieldErr("note", "too_long")
	}
	return trimmed, nil
}

// ValidateRejectionReason validates a required rejection reason.
func ValidateRejectionReason(reason string) (string, error) {
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return "", ErrReasonRequired
	}
	if !isValidText(trimmed, true) {
		return "", fieldErr("reason", "invalid_characters")
	}
	if utf8.RuneCountInString(trimmed) > maxNoteRunes {
		return "", fieldErr("reason", "too_long")
	}
	return trimmed, nil
}

// ValidatePhotoInput validates metadata for a pending work request photo.
func ValidatePhotoInput(fileName, contentType string, size int64) (string, error) {
	fields := map[string]string{}

	cleanName := strings.TrimSpace(fileName)
	switch {
	case cleanName == "":
		fields["file_name"] = "required"
	case !isValidText(cleanName, false):
		fields["file_name"] = "invalid_characters"
	case utf8.RuneCountInString(cleanName) > maxFileNameRunes:
		fields["file_name"] = "too_long"
	}

	if !allowedPhotoContentTypes[contentType] {
		fields["content_type"] = "not_allowed"
	}

	switch {
	case size <= 0:
		fields["size"] = "invalid"
	case size > MaxPhotoBytes:
		fields["size"] = "too_large"
	}

	if len(fields) > 0 {
		return "", &ValidationError{Fields: fields}
	}
	return cleanName, nil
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
