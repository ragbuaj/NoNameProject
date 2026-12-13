// Package attachments keeps the records of the photos and documents of
// assets (table attachments, migration 00012, docs/lampiran-label.md). The
// bytes themselves are in object storage (internal/storage).
//
// An attachment follows the data scope of its asset: it is visible to whoever
// may read the asset and changeable by whoever may manage it, and never
// reachable through another tenant, organization, department or custodian
// scope than the asset's own. Every method checks that against the asset row
// first, in the same transaction.
package attachments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	// ErrNotFound: no such asset or attachment in this tenant, or outside the
	// caller's scope. The two cases look the same on purpose.
	ErrNotFound = errors.New("attachments: not found")
	// ErrTooMany: the asset already has MaxPerAsset attachments.
	ErrTooMany = errors.New("attachments: too many attachments on this asset")
	// ErrBusy: waited too long for a lock or lost a deadlock. Safe to retry.
	ErrBusy = errors.New("attachments: busy")
)

const lockTimeout = "5s"

// Statuses.
const (
	StatusPending = "PENDING"
	StatusReady   = "READY"
)

// Event types written to the asset history.
const (
	EventAdded   = "ATTACHMENT_ADDED"
	EventRemoved = "ATTACHMENT_REMOVED"
)

// Attachment is one file of an asset.
type Attachment struct {
	ID          uuid.UUID
	AssetID     uuid.UUID
	Kind        string
	Key         string
	FileName    string
	ContentType string
	Size        int64
	Status      string
	UploadedBy  uuid.UUID
	CreatedAt   time.Time
	ReadyAt     *time.Time
}

// Store reads and writes attachments, always through db.InTx.
type Store struct {
	db *db.DB
}

// NewStore returns a Store.
func NewStore(database *db.DB) *Store { return &Store{db: database} }

func (s *Store) inWriteTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

const selectAttachment = `
SELECT id, asset_id, kind, object_key, file_name, content_type, size_bytes, status, uploaded_by, created_at, ready_at
  FROM public.attachments`

func scan(row interface{ Scan(...any) error }) (Attachment, error) {
	var a Attachment
	err := row.Scan(&a.ID, &a.AssetID, &a.Kind, &a.Key, &a.FileName, &a.ContentType, &a.Size, &a.Status,
		&a.UploadedBy, &a.CreatedAt, &a.ReadyAt)
	return a, err
}

// assetInScope fails with ErrNotFound unless the scope reaches the asset.
func assetInScope(ctx context.Context, tx db.Tx, scope authz.Scoped, assetID uuid.UUID) error {
	args := []any{assetID}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM public.assets a WHERE a.id = $1 AND `+cond, args...).Scan(&one)
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// List returns the finished attachments of an asset the scope reaches,
// oldest first. Pending uploads are not listed.
func (s *Store) List(ctx context.Context, scope authz.Scoped, assetID uuid.UUID) ([]Attachment, error) {
	out := []Attachment{}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := assetInScope(ctx, tx, scope, assetID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, selectAttachment+` WHERE asset_id = $1 AND status = 'READY' ORDER BY created_at, id`, assetID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			a, err := scan(rows)
			if err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, wrap(err)
	}
	return out, nil
}

// Get returns one attachment (pending or ready) of an asset the scope
// reaches, else ErrNotFound. The caller decides what a pending one may do.
func (s *Store) Get(ctx context.Context, scope authz.Scoped, assetID, id uuid.UUID) (Attachment, error) {
	var a Attachment
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := assetInScope(ctx, tx, scope, assetID); err != nil {
			return err
		}
		var err error
		a, err = scan(tx.QueryRow(ctx, selectAttachment+` WHERE id = $1 AND asset_id = $2`, id, assetID))
		return err
	})
	if err != nil {
		return Attachment{}, wrap(err)
	}
	return a, nil
}

// manageScope is where the caller may change assets.
func manageScope(ctx context.Context) authz.Scoped {
	return authz.Filter(ctx, authz.AssetManage, assets.Data("a"))
}

// Create records a pending upload. The caller needs asset.manage on the
// asset. The object key is built here from ids; nothing from the client goes
// into it. Errors: ErrNotFound, ErrTooMany.
func (s *Store) Create(ctx context.Context, actor, assetID uuid.UUID, up Upload) (Attachment, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Attachment{}, fmt.Errorf("attachments: %w", err)
	}
	tenantID, err := uuid.Parse(tid.String())
	if err != nil {
		return Attachment{}, fmt.Errorf("attachments: tenant id: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Attachment{}, fmt.Errorf("attachments: new id: %w", err)
	}
	key := storage.AssetObjectKey(tenantID, assetID, id)

	var a Attachment
	err = s.inWriteTx(ctx, func(ctx context.Context, tx db.Tx) error {
		// Lock the asset row so two uploads cannot both slip under the cap.
		if err := lockAsset(ctx, tx, manageScope(ctx), assetID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.attachments WHERE asset_id = $1`, assetID).Scan(&n); err != nil {
			return err
		}
		if n >= MaxPerAsset {
			return ErrTooMany
		}
		a, err = scan(tx.QueryRow(ctx, `
			INSERT INTO public.attachments (id, asset_id, kind, object_key, file_name, content_type, size_bytes, uploaded_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING id, asset_id, kind, object_key, file_name, content_type, size_bytes, status, uploaded_by, created_at, ready_at`,
			id, assetID, up.Kind, key, up.FileName, up.ContentType, up.Size, actor))
		return err
	})
	if err != nil {
		return Attachment{}, wrap(err)
	}
	return a, nil
}

func lockAsset(ctx context.Context, tx db.Tx, scope authz.Scoped, assetID uuid.UUID) error {
	args := []any{assetID}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM public.assets a WHERE a.id = $1 AND `+cond+` FOR NO KEY UPDATE OF a`, args...).Scan(&one)
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// MarkReady turns a pending upload into a finished attachment, after the
// caller has checked the stored object. It writes the asset event and the
// audit row in the same transaction. Marking a ready attachment again is not
// an error and writes nothing. Errors: ErrNotFound.
func (s *Store) MarkReady(ctx context.Context, actor, assetID, id uuid.UUID) (Attachment, error) {
	var a Attachment
	err := s.inWriteTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := assetInScope(ctx, tx, manageScope(ctx), assetID); err != nil {
			return err
		}
		var err error
		a, err = scan(tx.QueryRow(ctx, `
			UPDATE public.attachments SET status = 'READY', ready_at = now()
			 WHERE id = $1 AND asset_id = $2 AND status = 'PENDING'
			RETURNING id, asset_id, kind, object_key, file_name, content_type, size_bytes, status, uploaded_by, created_at, ready_at`,
			id, assetID))
		if errors.Is(err, db.ErrNoRows) {
			// Already ready (a repeated call), or not there at all.
			a, err = scan(tx.QueryRow(ctx, selectAttachment+` WHERE id = $1 AND asset_id = $2 AND status = 'READY'`, id, assetID))
			return err
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, actor, a, EventAdded, "attachment.added")
	})
	if err != nil {
		return Attachment{}, wrap(err)
	}
	return a, nil
}

// DeletePending removes a pending attachment record, never touching a READY
// attachment. It returns true if a pending row was deleted.
// Errors: ErrNotFound (when the asset is outside scope).
func (s *Store) DeletePending(ctx context.Context, _, assetID, id uuid.UUID) (bool, error) {
	var deleted bool
	err := s.inWriteTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := assetInScope(ctx, tx, manageScope(ctx), assetID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM public.attachments WHERE id = $1 AND asset_id = $2 AND status = 'PENDING'`, id, assetID)
		if err != nil {
			return err
		}
		deleted = tag.RowsAffected() == 1
		return nil
	})
	if err != nil {
		return false, wrap(err)
	}
	return deleted, nil
}

// Delete removes an attachment record and returns it, so the caller can
// delete the object. A finished attachment leaves an asset event and an
// audit row; a pending one (an abandoned or refused upload) leaves none.
// Errors: ErrNotFound.
func (s *Store) Delete(ctx context.Context, actor, assetID, id uuid.UUID) (Attachment, error) {
	var a Attachment
	err := s.inWriteTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := assetInScope(ctx, tx, manageScope(ctx), assetID); err != nil {
			return err
		}
		var err error
		a, err = scan(tx.QueryRow(ctx, `
			DELETE FROM public.attachments WHERE id = $1 AND asset_id = $2
			RETURNING id, asset_id, kind, object_key, file_name, content_type, size_bytes, status, uploaded_by, created_at, ready_at`,
			id, assetID))
		if err != nil {
			return err
		}
		if a.Status != StatusReady {
			return nil
		}
		return record(ctx, tx, actor, a, EventRemoved, "attachment.removed")
	})
	if err != nil {
		return Attachment{}, wrap(err)
	}
	return a, nil
}

// record writes the asset history entry and the audit row of an attachment
// change. Neither holds the file name: it can carry personal data.
func record(ctx context.Context, tx db.Tx, actor uuid.UUID, a Attachment, event, action string) error {
	b, err := json.Marshal(map[string]any{"attachment_id": a.ID, "kind": a.Kind})
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO public.asset_events (asset_id, type, actor_user_id, data) VALUES ($1, $2, $3, $4)`,
		a.AssetID, event, actor, string(b)); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{
		Actor: actor, Action: action, EntityType: "attachment", EntityID: a.ID,
		Data: map[string]any{
			"asset_id": a.AssetID.String(), "kind": a.Kind,
			"content_type": a.ContentType, "size_bytes": a.Size,
		},
	})
}

func wrap(err error) error {
	switch {
	case errors.Is(err, db.ErrNoRows):
		return ErrNotFound
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrTooMany), errors.Is(err, ErrBusy):
		return err
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "55P03" || pg.Code == "40P01") {
		return fmt.Errorf("%w: %w", ErrBusy, err)
	}
	return fmt.Errorf("attachments: %w", err)
}
