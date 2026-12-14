// Package storage is the application's only way to reach object storage
// (ADR-0005). Business code depends on FileStorage, never on an SDK, so the
// S3-compatible service behind it (MinIO now; SeaweedFS, S3, R2 later) is a
// configuration choice.
//
// Rules this package enforces for every caller (docs/lampiran-label.md):
//   - object keys are built here from ids and start with "tenants/{tenant}/";
//     a key that comes from anywhere else must pass CheckKey first;
//   - uploads and downloads are presigned URLs with a short life, so file
//     bytes never pass through the API;
//   - an upload URL is bound to one content type and one exact size.
package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrNotFound: no object under that key.
	ErrNotFound = errors.New("storage: object not found")
	// ErrInvalidKey: the key is not one this application builds for the tenant.
	ErrInvalidKey = errors.New("storage: invalid object key")
	// ErrTooLarge: the object is bigger than the caller allows.
	ErrTooLarge = errors.New("storage: object too large")
	// ErrPreconditionFailed: a conditional operation's precondition (such as If-Match ETag) failed.
	ErrPreconditionFailed = errors.New("storage: precondition failed")
)

// Lifetimes of presigned URLs. Short on purpose: a leaked URL stops working
// within minutes, and every use is preceded by an authorization check.
const (
	UploadTTL   = 5 * time.Minute
	DownloadTTL = 60 * time.Second
)

// FileStorage is what the application needs from object storage.
type FileStorage interface {
	// PresignUpload returns a URL for one PUT of exactly o.Size bytes of
	// o.ContentType to key. Both are signed: storage refuses a request that
	// differs.
	PresignUpload(ctx context.Context, key string, o UploadOptions) (Presigned, error)
	// PresignDownload returns a short-lived GET URL.
	PresignDownload(ctx context.Context, key string, o DownloadOptions) (Presigned, error)
	// Stat reports what is really stored. ErrNotFound if nothing is.
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	// Head returns the first n bytes of the object, to check its real type.
	// When ifMatchETag is non-empty, the read succeeds only if the object's
	// current ETag matches ifMatchETag; otherwise it returns ErrPreconditionFailed.
	Head(ctx context.Context, key string, n int, ifMatchETag string) ([]byte, error)
	// Read returns the whole object for processing on the server (imports).
	// ErrTooLarge if it is bigger than max bytes; nothing past max is read.
	Read(ctx context.Context, key string, max int64) ([]byte, error)
	// Copy duplicates srcKey to dstKey server-side within the same bucket.
	// When ifMatchETag is non-empty, the copy succeeds only if srcKey's
	// current ETag matches ifMatchETag; otherwise it returns ErrPreconditionFailed.
	// Returns ErrNotFound if srcKey does not exist.
	Copy(ctx context.Context, srcKey, dstKey, ifMatchETag string) error
	// Delete removes the object. Deleting a missing object is not an error.
	Delete(ctx context.Context, key string) error
}

// UploadOptions bind an upload URL to one file.
type UploadOptions struct {
	ContentType string
	Size        int64
}

// DownloadOptions shape the response of a download URL.
type DownloadOptions struct {
	// ContentType and Disposition ("inline" or "attachment") are forced on
	// the response, whatever the stored metadata says.
	ContentType string
	Disposition string
	// FileName is the sanitized name shown to the user; it is never part of the key.
	FileName string
}

// Presigned is a URL plus what the client must send with it.
type Presigned struct {
	URL       string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

// ObjectInfo is the stored object as storage sees it.
type ObjectInfo struct {
	Size        int64
	ContentType string
	ETag        string
}

// AssetObjectKey builds the key of one asset attachment. It is made only of
// ids, so the user's file name can never reach it.
func AssetObjectKey(tenantID, assetID, attachmentID uuid.UUID) string {
	return fmt.Sprintf("tenants/%s/assets/%s/attachments/%s", tenantID, assetID, attachmentID)
}

// AssetStagingKey builds the temporary upload key of one asset attachment.
// Uploads land here first; once verified, the object is copied to
// AssetObjectKey and this key is removed so the presigned PUT URL cannot
// overwrite the verified object.
func AssetStagingKey(tenantID, assetID, attachmentID uuid.UUID) string {
	return fmt.Sprintf("tenants/%s/assets/%s/attachments/%s.pending", tenantID, assetID, attachmentID)
}

// CheckKey refuses a key that is not inside the tenant's prefix, or that
// could climb out of it. Call it on every key read from outside the process
// (a database row counts as outside: it is checked again before use).
func CheckKey(tenantID uuid.UUID, key string) error {
	prefix := "tenants/" + tenantID.String() + "/"
	rest, ok := strings.CutPrefix(key, prefix)
	if !ok || rest == "" || len(key) > 512 {
		return ErrInvalidKey
	}
	for _, seg := range strings.Split(rest, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return ErrInvalidKey
		}
	}
	for _, r := range key {
		if r < 0x21 || r > 0x7e || r == '\\' {
			return ErrInvalidKey
		}
	}
	return nil
}

// ImportObjectKey builds the key of the file of one import. Ids only, so the
// user's file name never reaches it.
func ImportObjectKey(tenantID, importID uuid.UUID) string {
	return fmt.Sprintf("tenants/%s/imports/%s/source", tenantID, importID)
}

// WorkRequestPhotoKey builds the object key for one verified work request photo.
func WorkRequestPhotoKey(tenantID, requestID, photoID uuid.UUID) string {
	return fmt.Sprintf("tenants/%s/work-requests/%s/photos/%s", tenantID, requestID, photoID)
}

// WorkRequestPhotoStagingKey builds the temporary upload key for one work request photo.
func WorkRequestPhotoStagingKey(tenantID, requestID, photoID uuid.UUID) string {
	return fmt.Sprintf("tenants/%s/work-requests/%s/photos/%s.pending", tenantID, requestID, photoID)
}

// WorkOrderPhotoKey builds the object key for one verified work order photo.
func WorkOrderPhotoKey(tenantID, workOrderID, photoID uuid.UUID) string {
	return fmt.Sprintf("tenants/%s/work-orders/%s/photos/%s", tenantID, workOrderID, photoID)
}

// WorkOrderPhotoStagingKey builds the temporary upload key for one work order photo.
func WorkOrderPhotoStagingKey(tenantID, workOrderID, photoID uuid.UUID) string {
	return fmt.Sprintf("tenants/%s/work-orders/%s/photos/%s.pending", tenantID, workOrderID, photoID)
}
