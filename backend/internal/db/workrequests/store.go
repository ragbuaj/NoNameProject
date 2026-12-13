// Package workrequests stores damage reports (work requests) and their
// evidence photos, along with supervisor verification and rejection decisions.
package workrequests

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

const lockTimeout = "5s"

// Store reads and writes work requests and photos through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store backed by database.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

const selectWorkRequest = `
SELECT r.id, r.request_no,
       r.asset_id, a.asset_code, a.name,
       r.company_id, r.site_id, s.name, r.department_id,
       r.title, r.description, r.urgency,
       r.reported_by, COALESCE(rep.display_name, ''), r.reported_at,
       r.status, r.verified_by, COALESCE(ver.display_name, ''), r.verified_at,
       r.verification_note, r.rejection_reason, r.work_order_id,
       r.version, r.created_at, r.updated_at
  FROM public.work_requests r
  JOIN public.assets a ON a.id = r.asset_id
  JOIN public.sites s ON s.id = r.site_id
  JOIN public.users rep ON rep.id = r.reported_by
  LEFT JOIN public.users ver ON ver.id = r.verified_by`

const selectPhoto = `
SELECT id, work_request_id, file_name, content_type, size_bytes, status, uploaded_by, created_at
  FROM public.work_request_photos`

func scanWorkRequest(row interface{ Scan(...any) error }) (WorkRequest, error) {
	var wr WorkRequest
	var urgency, status string
	err := row.Scan(
		&wr.ID, &wr.RequestNo,
		&wr.AssetID, &wr.AssetCode, &wr.AssetName,
		&wr.CompanyID, &wr.SiteID, &wr.SiteName, &wr.DepartmentID,
		&wr.Title, &wr.Description, &urgency,
		&wr.ReportedBy, &wr.ReporterName, &wr.ReportedAt,
		&status, &wr.VerifiedBy, &wr.VerifierName, &wr.VerifiedAt,
		&wr.VerificationNote, &wr.RejectionReason, &wr.WorkOrderID,
		&wr.Version, &wr.CreatedAt, &wr.UpdatedAt,
	)
	if err != nil {
		return WorkRequest{}, err
	}
	wr.Urgency = Urgency(urgency)
	wr.Status = Status(status)
	wr.Photos = []Photo{}
	return wr, nil
}

func scanPhoto(row interface{ Scan(...any) error }) (Photo, error) {
	var p Photo
	var status string
	err := row.Scan(
		&p.ID, &p.WorkRequestID, &p.FileName, &p.ContentType,
		&p.SizeBytes, &status, &p.UploadedBy, &p.CreatedAt,
	)
	if err != nil {
		return Photo{}, err
	}
	p.Status = PhotoStatus(status)
	return p, nil
}

func generateRequestNo(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("WR-%s-%X", now.UTC().Format("20060102"), b), nil
}

func visibilitySQL(scope authz.Scoped, includeOwn bool, actor uuid.UUID, arg func(any) string) string {
	cond := scope.SQL(arg)
	if includeOwn && actor != uuid.Nil {
		return "(" + cond + " OR r.reported_by = " + arg(actor) + ")"
	}
	return "(" + cond + ")"
}

var ilikeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Create files a new damage report against an asset within scope.
// It records a DAMAGE_REPORTED asset event and an audit log entry in the same transaction.
func (s *Store) Create(ctx context.Context, actor uuid.UUID, scope authz.Scoped, in CreateInput) (WorkRequest, error) {
	if actor == uuid.Nil {
		return WorkRequest{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return WorkRequest{}, err
	}

	requestNo, err := generateRequestNo(time.Now())
	if err != nil {
		return WorkRequest{}, fmt.Errorf("workrequests: generate request_no: %w", err)
	}

	var out WorkRequest
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{in.AssetID}
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})
		var companyID, siteID uuid.UUID
		var departmentID *uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT a.company_id, a.site_id, a.department_id
			  FROM public.assets a
			 WHERE a.id = $1 AND `+cond+`
			   FOR SHARE OF a`, args...).Scan(&companyID, &siteID, &departmentID); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		var id uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.work_requests (
				request_no, asset_id, company_id, site_id, department_id,
				title, description, urgency, reported_by
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id`,
			requestNo, in.AssetID, companyID, siteID, departmentID,
			in.Title, in.Description, string(in.Urgency), actor,
		).Scan(&id); err != nil {
			return err
		}

		eventPayload, err := json.Marshal(map[string]any{
			"work_request_id": id.String(),
			"request_no":      requestNo,
			"urgency":         string(in.Urgency),
		})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.asset_events (asset_id, type, actor_user_id, data)
			VALUES ($1, $2, $3, $4)`,
			in.AssetID, EventDamageReported, actor, string(eventPayload),
		); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_request.created",
			EntityType: "work_request",
			EntityID:   id,
			Data: map[string]any{
				"request_no": requestNo,
				"asset_id":   in.AssetID.String(),
				"urgency":    string(in.Urgency),
			},
		}); err != nil {
			return err
		}

		out, err = getByIDTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return WorkRequest{}, mapPGError(err, "create")
	}
	return out, nil
}

// List returns work requests visible to the caller, newest first, with READY photos batch-loaded.
func (s *Store) List(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, filter ListFilter) ([]WorkRequest, error) {
	if filter.Status != "" && !filter.Status.Valid() {
		return nil, fieldErr("status", "invalid")
	}
	if filter.Urgency != "" && !filter.Urgency.Valid() {
		return nil, fieldErr("urgency", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	out := []WorkRequest{}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var args []any
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}

		where := []string{visibilitySQL(scope, includeOwn, actor, arg)}
		if filter.Status != "" {
			where = append(where, "r.status = "+arg(string(filter.Status)))
		}
		if filter.Urgency != "" {
			where = append(where, "r.urgency = "+arg(string(filter.Urgency)))
		}
		if filter.AssetID != uuid.Nil {
			where = append(where, "r.asset_id = "+arg(filter.AssetID))
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := arg(pattern)
			where = append(where, fmt.Sprintf(
				`(r.request_no ILIKE %s ESCAPE '\' OR r.title ILIKE %s ESCAPE '\' OR a.asset_code ILIKE %s ESCAPE '\' OR a.name ILIKE %s ESCAPE '\')`,
				p, p, p, p,
			))
		}

		query := selectWorkRequest +
			" WHERE " + strings.Join(where, " AND ") +
			" ORDER BY r.reported_at DESC, r.id DESC" +
			" LIMIT " + arg(limit)

		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		ids := make([]uuid.UUID, 0)
		for rows.Next() {
			wr, err := scanWorkRequest(rows)
			if err != nil {
				return err
			}
			out = append(out, wr)
			ids = append(ids, wr.ID)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}

		photosByReq, err := loadReadyPhotosTx(ctx, tx, ids)
		if err != nil {
			return err
		}
		for i := range out {
			if list, ok := photosByReq[out[i].ID]; ok {
				out[i].Photos = list
			}
		}
		return nil
	})
	if err != nil {
		return nil, mapPGError(err, "list")
	}
	return out, nil
}

// Get returns a single work request visible to the caller, with READY photos loaded.
func (s *Store) Get(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, id uuid.UUID) (WorkRequest, error) {
	var out WorkRequest
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{id}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		cond := visibilitySQL(scope, includeOwn, actor, arg)

		var err error
		out, err = scanWorkRequest(tx.QueryRow(ctx, selectWorkRequest+` WHERE r.id = $1 AND `+cond, args...))
		if err != nil {
			return err
		}
		photosByReq, err := loadReadyPhotosTx(ctx, tx, []uuid.UUID{out.ID})
		if err != nil {
			return err
		}
		if list, ok := photosByReq[out.ID]; ok {
			out.Photos = list
		}
		return nil
	})
	if err != nil {
		return WorkRequest{}, mapPGError(err, "get")
	}
	return out, nil
}

// Verify marks an OPEN work request within scope as VERIFIED.
func (s *Store) Verify(ctx context.Context, actor uuid.UUID, scope authz.Scoped, id uuid.UUID, version int32, note string) (WorkRequest, error) {
	if actor == uuid.Nil {
		return WorkRequest{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return WorkRequest{}, fieldErr("version", "invalid")
	}
	cleanNote, err := ValidateNote(note)
	if err != nil {
		return WorkRequest{}, err
	}

	var out WorkRequest
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkRequestForUpdateTx(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if locked.version != version {
			return ErrVersionConflict
		}
		if locked.status != StatusOpen {
			return ErrAlreadyDecided
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.work_requests
			   SET status = 'VERIFIED',
			       verified_by = $2,
			       verified_at = now(),
			       verification_note = $3,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`,
			id, actor, cleanNote,
		); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_request.verified",
			EntityType: "work_request",
			EntityID:   id,
			Data: map[string]any{
				"request_no": locked.requestNo,
				"asset_id":   locked.assetID.String(),
			},
		}); err != nil {
			return err
		}

		out, err = getByIDWithPhotosTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return WorkRequest{}, mapPGError(err, "verify")
	}
	return out, nil
}

// Reject marks an OPEN work request within scope as REJECTED with a required reason.
func (s *Store) Reject(ctx context.Context, actor uuid.UUID, scope authz.Scoped, id uuid.UUID, version int32, reason string) (WorkRequest, error) {
	if actor == uuid.Nil {
		return WorkRequest{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return WorkRequest{}, fieldErr("version", "invalid")
	}
	cleanReason, err := ValidateRejectionReason(reason)
	if err != nil {
		return WorkRequest{}, err
	}

	var out WorkRequest
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		locked, err := lockWorkRequestForUpdateTx(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if locked.version != version {
			return ErrVersionConflict
		}
		if locked.status != StatusOpen {
			return ErrAlreadyDecided
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.work_requests
			   SET status = 'REJECTED',
			       verified_by = $2,
			       verified_at = now(),
			       rejection_reason = $3,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`,
			id, actor, cleanReason,
		); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_request.rejected",
			EntityType: "work_request",
			EntityID:   id,
			Data: map[string]any{
				"request_no": locked.requestNo,
				"asset_id":   locked.assetID.String(),
			},
		}); err != nil {
			return err
		}

		out, err = getByIDWithPhotosTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return WorkRequest{}, mapPGError(err, "reject")
	}
	return out, nil
}

// CreatePhoto reserves a PENDING photo slot on an OPEN work request.
// The caller must either hold scope covering the request or, when includeOwn
// is true, be the reporter.
func (s *Store) CreatePhoto(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, requestID uuid.UUID, fileName, contentType string, size int64) (Photo, error) {
	if actor == uuid.Nil {
		return Photo{}, fieldErr("actor", "required")
	}
	cleanName, err := ValidatePhotoInput(fileName, contentType, size)
	if err != nil {
		return Photo{}, err
	}

	var out Photo
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{requestID}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		cond := visibilitySQL(scope, includeOwn, actor, arg)

		var status string
		if err := tx.QueryRow(ctx, `
			SELECT r.status
			  FROM public.work_requests r
			 WHERE r.id = $1 AND `+cond+`
			   FOR NO KEY UPDATE OF r`, args...).Scan(&status); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if Status(status) != StatusOpen {
			return ErrAlreadyDecided
		}

		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.work_request_photos WHERE work_request_id = $1`, requestID).Scan(&count); err != nil {
			return err
		}
		if count >= MaxPhotosPerRequest {
			return ErrTooManyPhotos
		}

		var err error
		out, err = scanPhoto(tx.QueryRow(ctx, `
			INSERT INTO public.work_request_photos (
				work_request_id, file_name, content_type, size_bytes, status, uploaded_by
			)
			VALUES ($1, $2, $3, $4, 'PENDING', $5)
			RETURNING id, work_request_id, file_name, content_type, size_bytes, status, uploaded_by, created_at`,
			requestID, cleanName, contentType, size, actor))
		return err
	})
	if err != nil {
		return Photo{}, mapPGError(err, "create_photo")
	}
	return out, nil
}

// GetPhoto returns one photo (PENDING or READY) of a work request visible to the caller.
func (s *Store) GetPhoto(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, requestID, photoID uuid.UUID) (Photo, error) {
	var out Photo
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{requestID}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		cond := visibilitySQL(scope, includeOwn, actor, arg)

		var one int
		if err := tx.QueryRow(ctx, `SELECT 1 FROM public.work_requests r WHERE r.id = $1 AND `+cond, args...).Scan(&one); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		var err error
		out, err = scanPhoto(tx.QueryRow(ctx, selectPhoto+` WHERE id = $1 AND work_request_id = $2`, photoID, requestID))
		return err
	})
	if err != nil {
		return Photo{}, mapPGError(err, "get_photo")
	}
	return out, nil
}

// MarkPhotoReady marks a PENDING photo as READY after object storage verification.
// Calling it on an already READY photo is idempotent and writes no extra audit row.
// Promoting a PENDING photo requires the parent work request to be visible and OPEN.
func (s *Store) MarkPhotoReady(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, requestID, photoID uuid.UUID) (Photo, error) {
	if actor == uuid.Nil {
		return Photo{}, fieldErr("actor", "required")
	}
	var out Photo
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{requestID}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		cond := visibilitySQL(scope, includeOwn, actor, arg)

		var reqStatus string
		if err := tx.QueryRow(ctx, `
			SELECT r.status
			  FROM public.work_requests r
			 WHERE r.id = $1 AND `+cond+`
			   FOR SHARE OF r`, args...).Scan(&reqStatus); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		cur, err := scanPhoto(tx.QueryRow(ctx, selectPhoto+` WHERE id = $1 AND work_request_id = $2 FOR UPDATE`, photoID, requestID))
		if err != nil {
			return err
		}
		if cur.Status == PhotoStatusReady {
			out = cur
			return nil
		}
		if Status(reqStatus) != StatusOpen {
			return ErrAlreadyDecided
		}

		out, err = scanPhoto(tx.QueryRow(ctx, `
			UPDATE public.work_request_photos
			   SET status = 'READY'
			 WHERE id = $1 AND work_request_id = $2 AND status = 'PENDING'
			RETURNING id, work_request_id, file_name, content_type, size_bytes, status, uploaded_by, created_at`,
			photoID, requestID))
		if err != nil {
			return err
		}

		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "work_request_photo.uploaded",
			EntityType: "work_request_photo",
			EntityID:   out.ID,
			Data: map[string]any{
				"work_request_id": out.WorkRequestID.String(),
				"content_type":    out.ContentType,
				"size_bytes":      out.SizeBytes,
			},
		})
	})
	if err != nil {
		return Photo{}, mapPGError(err, "mark_photo_ready")
	}
	return out, nil
}

// DeletePendingPhoto deletes a PENDING photo record of a visible work request,
// leaving READY photos untouched.
func (s *Store) DeletePendingPhoto(ctx context.Context, actor uuid.UUID, scope authz.Scoped, includeOwn bool, requestID, photoID uuid.UUID) (bool, error) {
	var deleted bool
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{photoID, requestID}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		cond := visibilitySQL(scope, includeOwn, actor, arg)

		tag, err := tx.Exec(ctx, `
			DELETE FROM public.work_request_photos
			 WHERE id = $1
			   AND work_request_id = $2
			   AND status = 'PENDING'
			   AND EXISTS (SELECT 1 FROM public.work_requests r WHERE r.id = $2 AND `+cond+`)`,
			args...)
		if err != nil {
			return err
		}
		deleted = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, mapPGError(err, "delete_pending_photo")
	}
	return deleted, nil
}

type lockedRequest struct {
	requestNo string
	assetID   uuid.UUID
	status    Status
	version   int32
}

func lockWorkRequestForUpdateTx(ctx context.Context, tx db.Tx, scope authz.Scoped, id uuid.UUID) (lockedRequest, error) {
	args := []any{id}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var locked lockedRequest
	var status string
	if err := tx.QueryRow(ctx, `
		SELECT r.request_no, r.asset_id, r.status, r.version
		  FROM public.work_requests r
		 WHERE r.id = $1 AND `+cond+`
		   FOR UPDATE OF r`, args...).Scan(&locked.requestNo, &locked.assetID, &status, &locked.version); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return lockedRequest{}, ErrNotFound
		}
		return lockedRequest{}, err
	}
	locked.status = Status(status)
	return locked, nil
}

func getByIDTx(ctx context.Context, tx db.Tx, id uuid.UUID) (WorkRequest, error) {
	return scanWorkRequest(tx.QueryRow(ctx, selectWorkRequest+` WHERE r.id = $1`, id))
}

func getByIDWithPhotosTx(ctx context.Context, tx db.Tx, id uuid.UUID) (WorkRequest, error) {
	wr, err := getByIDTx(ctx, tx, id)
	if err != nil {
		return WorkRequest{}, err
	}
	photosByReq, err := loadReadyPhotosTx(ctx, tx, []uuid.UUID{wr.ID})
	if err != nil {
		return WorkRequest{}, err
	}
	if list, ok := photosByReq[wr.ID]; ok {
		wr.Photos = list
	}
	return wr, nil
}

func loadReadyPhotosTx(ctx context.Context, tx db.Tx, requestIDs []uuid.UUID) (map[uuid.UUID][]Photo, error) {
	rows, err := tx.Query(ctx, selectPhoto+`
		WHERE work_request_id = ANY($1) AND status = 'READY'
		ORDER BY created_at ASC, id ASC`, requestIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	grouped := make(map[uuid.UUID][]Photo, len(requestIDs))
	for rows.Next() {
		p, err := scanPhoto(rows)
		if err != nil {
			return nil, err
		}
		grouped[p.WorkRequestID] = append(grouped[p.WorkRequestID], p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return grouped, nil
}
