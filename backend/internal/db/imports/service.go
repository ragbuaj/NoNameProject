package imports

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/importfile"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

// Enqueuer adds a job in the caller's transaction (*db.Jobs).
type Enqueuer interface {
	Enqueue(ctx context.Context, tx db.Tx, args river.JobArgs, opts *river.InsertOpts) error
}

// Service is what the HTTP handlers use. It checks the user may import the
// kind, keeps the state machine, and hands the heavy work to the jobs.
type Service struct {
	store *Store
	db    *db.DB
	files storage.FileStorage
	queue Enqueuer
}

// NewService returns a Service.
func NewService(database *db.DB, store *Store, files storage.FileStorage, queue Enqueuer) *Service {
	return &Service{store: store, db: database, files: files, queue: queue}
}

// Upload is a new import and where to send its file.
type Upload struct {
	Job       Job
	URL       string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

// Begin registers an import and returns a presigned URL for the file. The
// URL is bound to the format's content type and the exact size.
func (s *Service) Begin(ctx context.Context, g authz.Grants, actor uuid.UUID, kind Kind, fileName, contentType string, size int64) (Upload, error) {
	if _, ok := specs[kind]; !ok {
		return Upload{}, ErrInvalid
	}
	if !Allowed(kind, g) {
		return Upload{}, ErrForbidden
	}
	format, ok := importfile.FormatOfContentType(contentType)
	name := attachments.SanitizeFileName(fileName)
	ext := map[importfile.Format]string{importfile.FormatCSV: ".csv", importfile.FormatXLSX: ".xlsx"}[format]
	if !ok || size < 1 || size > importfile.MaxFileBytes || name == "" || !strings.HasSuffix(strings.ToLower(name), ext) {
		return Upload{}, ErrInvalid
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Upload{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Upload{}, err
	}
	key := storage.ImportObjectKey(uuid.MustParse(tid.String()), id)
	job, err := s.store.create(ctx, id, key, actor, kind, name, format, size)
	if err != nil {
		return Upload{}, err
	}
	signed, err := s.files.PresignUpload(ctx, key, storage.UploadOptions{ContentType: format.ContentType(), Size: size})
	if err != nil {
		return Upload{}, err
	}
	return Upload{Job: job, URL: signed.URL, Method: signed.Method, Headers: signed.Headers, ExpiresAt: signed.ExpiresAt}, nil
}

// StartValidation checks that the file is in storage as declared, and queues
// the validate job.
func (s *Service) StartValidation(ctx context.Context, g authz.Grants, actor, id uuid.UUID) (Job, error) {
	job, err := s.store.ImportOf(ctx, actor, id)
	if err != nil {
		return Job{}, err
	}
	if job.Status != StatusUploading {
		return Job{}, ErrWrongState
	}
	if !Allowed(job.Kind, g) {
		return Job{}, ErrForbidden
	}
	if err := s.verifyObject(ctx, job, s.store.fail); err != nil {
		return Job{}, err
	}
	return s.transition(ctx, job, StatusUploading, StatusValidating, ValidateArgs{ImportID: job.ID}, false)
}

func (s *Service) verifyObject(ctx context.Context, job Job, fail func(context.Context, uuid.UUID, string) error) error {
	code, err := s.checkObject(ctx, job)
	if err != nil {
		return err
	}
	if code == "" {
		return nil
	}
	// The object is not what was announced: discard it, end the import.
	_ = s.files.Delete(ctx, job.ObjectKey)
	if err := fail(ctx, job.ID, code); err != nil {
		return err
	}
	return &FileError{Code: code}
}

// checkObject returns a failure code when the stored object is not the file
// that was announced (missing, other size or type, not that format).
// Transient storage errors are returned as err without failing the import.
func (s *Service) checkObject(ctx context.Context, job Job) (string, error) {
	info, err := s.files.Stat(ctx, job.ObjectKey)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return "file_missing", nil
	case err != nil:
		return "", err
	case info.Size != job.SizeBytes || info.ContentType != job.Format.ContentType():
		return "file_mismatch", nil
	}
	head, err := s.files.Head(ctx, job.ObjectKey, 512, "")
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return "file_missing", nil
	case err != nil:
		return "", err
	case !importfile.Sniff(job.Format, head):
		return "file_mismatch", nil
	}
	return "", nil
}

// StartApply queues the apply job for an import whose preview the user saw.
// Rows with errors are skipped only if skipErrors says so.
func (s *Service) StartApply(ctx context.Context, g authz.Grants, actor, id uuid.UUID, skipErrors bool) (Job, error) {
	job, err := s.store.ImportOf(ctx, actor, id)
	if err != nil {
		return Job{}, err
	}
	switch {
	case job.Status != StatusValidated:
		return Job{}, ErrWrongState
	case !Allowed(job.Kind, g):
		return Job{}, ErrForbidden
	case job.ValidRows == 0:
		return Job{}, ErrNothingToApply
	case job.ErrorRows > 0 && !skipErrors:
		return Job{}, ErrHasErrors
	}
	return s.transition(ctx, job, StatusValidated, StatusApplying, ApplyArgs{ImportID: job.ID}, skipErrors)
}

// transition moves an import from one state to the next and queues its job in
// the same transaction, so neither happens without the other.
func (s *Service) transition(ctx context.Context, job Job, from, to Status, args river.JobArgs, skip bool) (Job, error) {
	tj, err := tenant.JobFor(ctx)
	if err != nil {
		return Job{}, err
	}
	switch a := args.(type) {
	case ValidateArgs:
		a.Job = tj
		args = a
	case ApplyArgs:
		a.Job = tj
		args = a
	}
	var out Job
	err = s.store.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE public.import_jobs SET status = $3, skip_error_rows = skip_error_rows OR $4, updated_at = now()
			 WHERE id = $1 AND status = $2 AND created_by = $5`, job.ID, string(from), string(to), skip, job.CreatedBy)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrWrongState
		}
		if err := s.queue.Enqueue(ctx, tx, args, nil); err != nil {
			return err
		}
		out, err = scanJob(tx.QueryRow(ctx, `SELECT `+jobColumns+` FROM public.import_jobs WHERE id = $1`, job.ID))
		return err
	})
	return out, err
}

// ImportOf returns an import of the user.
func (s *Service) ImportOf(ctx context.Context, actor, id uuid.UUID) (Job, error) {
	return s.store.ImportOf(ctx, actor, id)
}

// RecentOf returns the newest imports of the user.
func (s *Service) RecentOf(ctx context.Context, actor uuid.UUID) ([]Job, error) {
	return s.store.RecentOf(ctx, actor, 20)
}

// ResultRowsOf returns a page of result rows of an import of the user.
func (s *Service) ResultRowsOf(ctx context.Context, actor, id uuid.UUID, f RowFilter) (RowPage, error) {
	if _, err := s.store.ImportOf(ctx, actor, id); err != nil {
		return RowPage{}, err
	}
	return s.store.ResultRowsOf(ctx, actor, id, f)
}

// WriteResult writes the result file of an import: one line per problem and
// one per row that has none. Row numbers, statuses, codes, and messages:
// never the values of the row. Every cell is neutralized for Excel.
func (s *Service) WriteResult(ctx context.Context, actor, id uuid.UUID, w io.Writer) error {
	job, err := s.store.ImportOf(ctx, actor, id)
	if err != nil {
		return err
	}
	rows, err := s.store.allRows(ctx, actor, id)
	if err != nil {
		return err
	}
	records := [][]string{{"nomor_baris", "status", "kolom", "kode", "pesan"}}
	if job.Status == StatusFailed {
		records = append(records, []string{"", "GAGAL", "", job.FailureCode, FailureMessage(job.FailureCode)})
	}
	label := map[string]string{RowValid: "VALID", RowApplied: "BERHASIL", RowError: "GAGAL"}
	for _, row := range rows {
		no := strconv.Itoa(row.No)
		if len(row.Errors) == 0 {
			records = append(records, []string{no, label[row.Status], "", "", ""})
		}
		for _, p := range row.Errors {
			records = append(records, []string{no, label[row.Status], p.Column, p.Code, Message(p.Code)})
		}
	}
	return importfile.WriteCSV(w, records)
}

// recordCreated writes the audit row of a new import.
func recordCreated(ctx context.Context, tx db.Tx, job Job) error {
	return audit.Record(ctx, tx, audit.Entry{
		Actor: job.CreatedBy, Action: "import.created", EntityType: "import", EntityID: job.ID,
		Data: map[string]any{"kind": string(job.Kind)},
	})
}
