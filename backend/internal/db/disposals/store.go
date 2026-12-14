// Package disposals stores asset disposal (write-off) requests, approval engine
// integration, and atomic asset/component disposition on approval (issue #34, spec 3.9).
package disposals

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

const lockTimeout = "5s"

// Store manages asset disposal requests and their lifecycle transitions.
type Store struct {
	db        *db.DB
	approvals *approvals.Store
}

// NewStore creates a disposals Store.
func NewStore(d *db.DB, app *approvals.Store) *Store {
	return &Store{
		db:        d,
		approvals: app,
	}
}

// RegisterApprovalHook registers OnApprovalDecision on the approval store for DISPOSAL documents.
func (s *Store) RegisterApprovalHook() {
	if s.approvals == nil {
		return
	}
	s.approvals.RegisterDecisionHook(approvals.DocDisposal, s.OnApprovalDecision)
}

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

const selectDisposal = `
SELECT d.id, d.disposal_no, d.company_id,
       d.site_id, s.code, s.name,
       d.department_id, dept.name,
       d.asset_id, a.asset_code, a.name, a.status,
       a.category_id, c.name,
       l.name, a.acquisition_cost::text,
       (SELECT count(*) FROM public.assets ch WHERE ch.site_id = a.site_id AND ch.parent_asset_id = a.id),
       d.method, d.component_action, d.status, d.reason,
       d.proceeds_amount::text, d.recipient_name, d.disposal_date::text,
       d.current_approval_request_id,
       d.requested_by, COALESCE(ru.display_name, ''),
       d.submitted_at, d.approved_at, d.completed_at,
       d.version, d.created_at, d.updated_at
  FROM public.disposals d
  JOIN public.sites s ON s.id = d.site_id
  JOIN public.departments dept ON dept.id = d.department_id
  JOIN public.assets a ON a.id = d.asset_id
  JOIN public.asset_categories c ON c.id = a.category_id
  JOIN public.locations l ON l.id = a.location_id
  JOIN public.users ru ON ru.id = d.requested_by`

func scanDisposal(row interface{ Scan(...any) error }) (Disposal, error) {
	var (
		disp            Disposal
		method          string
		componentAction string
		status          string
	)
	err := row.Scan(
		&disp.ID, &disp.DisposalNo, &disp.CompanyID,
		&disp.SiteID, &disp.SiteCode, &disp.SiteName,
		&disp.DepartmentID, &disp.DepartmentName,
		&disp.AssetID, &disp.AssetCode, &disp.AssetName, &disp.AssetStatus,
		&disp.CategoryID, &disp.CategoryName,
		&disp.LocationName, &disp.AcquisitionCost,
		&disp.ComponentCount,
		&method, &componentAction, &status, &disp.Reason,
		&disp.ProceedsAmount, &disp.RecipientName, &disp.DisposalDate,
		&disp.CurrentApprovalRequestID,
		&disp.RequestedBy, &disp.RequestedByName,
		&disp.SubmittedAt, &disp.ApprovedAt, &disp.CompletedAt,
		&disp.Version, &disp.CreatedAt, &disp.UpdatedAt,
	)
	if err != nil {
		return Disposal{}, err
	}
	disp.Method = Method(method)
	disp.ComponentAction = ComponentAction(componentAction)
	disp.Status = Status(status)
	return disp, nil
}

func loadDisposalTx(ctx context.Context, tx db.Tx, id uuid.UUID) (Disposal, error) {
	return scanDisposal(tx.QueryRow(ctx, selectDisposal+` WHERE d.id = $1`, id))
}

func generateDisposalNo(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("DSP-%s-%X", now.UTC().Format("20060102"), b), nil
}

var ilikeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Create creates a new asset disposal request in DRAFT status.
func (s *Store) Create(ctx context.Context, assetScope authz.Scoped, actor uuid.UUID, in CreateInput) (Disposal, error) {
	if actor == uuid.Nil {
		return Disposal{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return Disposal{}, err
	}

	disposalNo, err := generateDisposalNo(time.Now())
	if err != nil {
		return Disposal{}, fmt.Errorf("disposals: generate disposal_no: %w", err)
	}

	var out Disposal
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{in.AssetID}
		cond := assetScope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})

		var (
			companyID    uuid.UUID
			siteID       uuid.UUID
			departmentID uuid.UUID
			assetStatus  string
		)
		err := tx.QueryRow(ctx, `
			SELECT a.company_id, a.site_id, a.department_id, a.status
			  FROM public.assets a
			 WHERE a.id = $1 AND (`+cond+`)
			   FOR SHARE OF a`, args...).Scan(&companyID, &siteID, &departmentID, &assetStatus)
		if err != nil {
			return err
		}

		if assetStatus == assets.StatusWrittenOff {
			return ErrAssetAlreadyDisposed
		}
		if assetStatus == assets.StatusLoaned {
			return fieldErr("asset_id", "currently_loaned")
		}

		var inActiveDisposal bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				  FROM public.disposals
				 WHERE asset_id = $1
				   AND status IN ('DRAFT', 'DIAJUKAN')
			)`, in.AssetID).Scan(&inActiveDisposal); err != nil {
			return err
		}
		if inActiveDisposal {
			return ErrAssetInActiveDisposal
		}

		var inActiveTransfer bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				  FROM public.transfer_lines tl
				  JOIN public.transfers t ON t.id = tl.transfer_id
				 WHERE tl.asset_id = $1
				   AND t.status IN ('DRAFT', 'DIAJUKAN', 'DISETUJUI', 'DALAM_PERJALANAN')
			)`, in.AssetID).Scan(&inActiveTransfer); err != nil {
			return err
		}
		if inActiveTransfer {
			return fieldErr("asset_id", "in_active_transfer")
		}

		var disposalID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.disposals (
				disposal_no, company_id, site_id, department_id, asset_id,
				method, component_action, status, reason,
				proceeds_amount, recipient_name, disposal_date, requested_by
			) VALUES (
				$1, $2, $3, $4, $5,
				$6, $7, 'DRAFT', $8,
				$9::text::numeric, $10, $11::text::date, $12
			)
			RETURNING id`,
			disposalNo, companyID, siteID, departmentID, in.AssetID,
			string(in.Method), string(in.ComponentAction), in.Reason,
			in.ProceedsAmount, in.RecipientName, in.DisposalDate, actor,
		).Scan(&disposalID); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "disposal.created",
			EntityType: "disposal",
			EntityID:   disposalID,
			Data: map[string]any{
				"disposal_no":      disposalNo,
				"asset_id":         in.AssetID.String(),
				"method":           string(in.Method),
				"component_action": string(in.ComponentAction),
			},
		}); err != nil {
			return err
		}

		out, err = loadDisposalTx(ctx, tx, disposalID)
		return err
	})
	if err != nil {
		return Disposal{}, mapPGError(err, "create")
	}
	return out, nil
}

// List returns paginated disposals visible within scope, newest first, along with status summary counts.
func (s *Store) List(ctx context.Context, scope authz.Scoped, filter ListFilter) (ListResult, error) {
	if filter.Status != "" && !filter.Status.Valid() {
		return ListResult{}, fieldErr("status", "invalid")
	}
	if filter.Method != "" && !filter.Method.Valid() {
		return ListResult{}, fieldErr("method", "invalid")
	}
	if filter.Offset < 0 || filter.Offset > MaxOffset {
		return ListResult{}, fieldErr("offset", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	res := ListResult{Items: []Disposal{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var baseArgs []any
		baseArg := func(v any) string {
			baseArgs = append(baseArgs, v)
			return fmt.Sprintf("$%d", len(baseArgs))
		}

		baseWhere := []string{"(" + scope.SQL(baseArg) + ")"}
		if filter.SiteID != uuid.Nil {
			baseWhere = append(baseWhere, "d.site_id = "+baseArg(filter.SiteID))
		}
		if filter.AssetID != uuid.Nil {
			baseWhere = append(baseWhere, "d.asset_id = "+baseArg(filter.AssetID))
		}
		if filter.Method != "" {
			baseWhere = append(baseWhere, "d.method = "+baseArg(string(filter.Method)))
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := baseArg(pattern)
			baseWhere = append(baseWhere, fmt.Sprintf(
				`(d.disposal_no ILIKE %s ESCAPE '\' OR d.reason ILIKE %s ESCAPE '\' OR d.recipient_name ILIKE %s ESCAPE '\' OR a.asset_code ILIKE %s ESCAPE '\' OR a.name ILIKE %s ESCAPE '\')`,
				p, p, p, p, p,
			))
		}

		baseWhereSQL := " WHERE " + strings.Join(baseWhere, " AND ")
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE d.status = 'DRAFT'),
			       COUNT(*) FILTER (WHERE d.status = 'DIAJUKAN'),
			       COUNT(*) FILTER (WHERE d.status = 'DISETUJUI'),
			       COUNT(*) FILTER (WHERE d.status = 'DITOLAK')
			  FROM public.disposals d
			  JOIN public.assets a ON a.id = d.asset_id`+baseWhereSQL, baseArgs...).Scan(
			&res.Summary.TotalDraft,
			&res.Summary.TotalPending,
			&res.Summary.TotalApproved,
			&res.Summary.TotalRejected,
		); err != nil {
			return err
		}

		args := make([]any, len(baseArgs))
		copy(args, baseArgs)
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		where := slices.Clone(baseWhere)
		if filter.Status != "" {
			where = append(where, "d.status = "+arg(string(filter.Status)))
		}
		whereSQL := " WHERE " + strings.Join(where, " AND ")

		if err := tx.QueryRow(ctx, `
			SELECT count(*)
			  FROM public.disposals d
			  JOIN public.assets a ON a.id = d.asset_id`+whereSQL, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		listQuery := selectDisposal + whereSQL +
			" ORDER BY d.created_at DESC, d.id DESC" +
			" LIMIT " + arg(limit) +
			" OFFSET " + arg(filter.Offset)

		rows, err := tx.Query(ctx, listQuery, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			disp, err := scanDisposal(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, disp)
		}
		return rows.Err()
	})
	if err != nil {
		return ListResult{}, mapPGError(err, "list")
	}
	return res, nil
}

// Get returns one disposal visible within scope.
func (s *Store) Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (Disposal, error) {
	var out Disposal
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{id}
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})
		var err error
		out, err = scanDisposal(tx.QueryRow(ctx, selectDisposal+` WHERE d.id = $1 AND (`+cond+`)`, args...))
		return err
	})
	if err != nil {
		return Disposal{}, mapPGError(err, "get")
	}
	return out, nil
}

type lockedDisposal struct {
	id             uuid.UUID
	disposalNo     string
	companyID      uuid.UUID
	siteID         uuid.UUID
	departmentID   uuid.UUID
	assetID        uuid.UUID
	status         Status
	proceedsAmount *string
	requestedBy    uuid.UUID
	version        int32
}

func lockDisposalTx(ctx context.Context, tx db.Tx, scope authz.Scoped, id uuid.UUID) (lockedDisposal, error) {
	args := []any{id}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var (
		ld        lockedDisposal
		statusStr string
	)
	err := tx.QueryRow(ctx, `
		SELECT d.id, d.disposal_no, d.company_id, d.site_id, d.department_id,
		       d.asset_id, d.status, d.proceeds_amount::text, d.requested_by, d.version
		  FROM public.disposals d
		 WHERE d.id = $1 AND (`+cond+`)
		   FOR NO KEY UPDATE OF d`, args...).Scan(
		&ld.id, &ld.disposalNo, &ld.companyID, &ld.siteID, &ld.departmentID,
		&ld.assetID, &statusStr, &ld.proceedsAmount, &ld.requestedBy, &ld.version,
	)
	if err != nil {
		return lockedDisposal{}, err
	}
	ld.status = Status(statusStr)
	return ld, nil
}

// Submit submits a DRAFT or DITOLAK disposal into the approval engine.
func (s *Store) Submit(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (Disposal, error) {
	if actor == uuid.Nil {
		return Disposal{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return Disposal{}, fieldErr("version", "invalid")
	}

	var out Disposal
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		d, err := lockDisposalTx(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if d.version != version {
			return ErrVersionConflict
		}
		if d.status != StatusDraft && d.status != StatusDitolak {
			return ErrInvalidStatus
		}
		if s.approvals == nil {
			return ErrNoApprovalRule
		}

		var (
			categoryID      uuid.UUID
			acquisitionCost *string
		)
		if err := tx.QueryRow(ctx, `
			SELECT category_id, acquisition_cost::text
			  FROM public.assets
			 WHERE id = $1`, d.assetID).Scan(&categoryID, &acquisitionCost); err != nil {
			return err
		}

		docAmount := acquisitionCost
		if docAmount == nil {
			docAmount = d.proceedsAmount
		}

		deptID := d.departmentID
		ownerID := d.requestedBy
		req, err := s.approvals.SubmitTx(ctx, tx, approvals.SubmitInput{
			DocumentContext: approvals.DocumentContext{
				DocumentType:    approvals.DocDisposal,
				DocumentID:      d.id,
				DocumentRef:     d.disposalNo,
				CompanyID:       d.companyID,
				SiteID:          d.siteID,
				DepartmentID:    &deptID,
				CategoryID:      &categoryID,
				Cost:            docAmount,
				RequesterUserID: actor,
				DocumentOwnerID: &ownerID,
			},
		})
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.disposals
			   SET status = 'DIAJUKAN',
			       current_approval_request_id = $2,
			       submitted_at = now(),
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, d.id, req.ID); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "disposal.submitted",
			EntityType: "disposal",
			EntityID:   d.id,
			Data: map[string]any{
				"disposal_no":         d.disposalNo,
				"approval_request_id": req.ID.String(),
			},
		}); err != nil {
			return err
		}

		out, err = loadDisposalTx(ctx, tx, d.id)
		return err
	})
	if err != nil {
		return Disposal{}, mapPGError(err, "submit")
	}
	return out, nil
}

// OnApprovalDecision is the transactional hook invoked by the approval engine when
// a DISPOSAL approval request reaches APPROVED, REJECTED, or CANCELLED.
func (s *Store) OnApprovalDecision(ctx context.Context, tx db.Tx, req approvals.Request, actor uuid.UUID, _ string) error {
	var (
		disposalNo      string
		assetID         uuid.UUID
		method          string
		componentAction string
		statusStr       string
		currentReqID    *uuid.UUID
	)
	err := tx.QueryRow(ctx, `
		SELECT disposal_no, asset_id, method, component_action, status, current_approval_request_id
		  FROM public.disposals
		 WHERE id = $1
		   FOR NO KEY UPDATE`, req.DocumentID).Scan(
		&disposalNo, &assetID, &method, &componentAction, &statusStr, &currentReqID,
	)
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	if Status(statusStr) != StatusDiajukan {
		return nil
	}
	if currentReqID == nil || *currentReqID != req.ID {
		return nil
	}

	switch req.Status {
	case approvals.StatusApproved:
		var (
			assetCode  string
			prevStatus string
		)
		if err := tx.QueryRow(ctx, `
			SELECT asset_code, status
			  FROM public.assets
			 WHERE id = $1
			   FOR NO KEY UPDATE`, assetID).Scan(&assetCode, &prevStatus); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.assets
			   SET status = 'DIHAPUSKAN',
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, assetID); err != nil {
			return err
		}

		if err := insertAssetEventTx(ctx, tx, assetID, assets.EventStatusChanged, actor, map[string]any{
			"from":        prevStatus,
			"to":          assets.StatusWrittenOff,
			"disposal_id": req.DocumentID,
			"disposal_no": disposalNo,
			"method":      method,
		}); err != nil {
			return err
		}

		affectedComponents := 0
		switch ComponentAction(componentAction) {
		case ComponentDisposeWithParent:
			type descNode struct {
				id     uuid.UUID
				status string
			}
			rows, err := tx.Query(ctx, `
				WITH RECURSIVE tree AS (
					SELECT a.id, a.status, 1 AS depth
					  FROM public.assets a
					 WHERE a.parent_asset_id = $1
					UNION ALL
					SELECT c.id, c.status, t.depth + 1
					  FROM public.assets c
					  JOIN tree t ON c.parent_asset_id = t.id
					 WHERE t.depth < 8
				)
				SELECT id, status
				  FROM tree
				 WHERE id <> $1
				 ORDER BY depth ASC, id ASC`, assetID)
			if err != nil {
				return err
			}
			var descendants []descNode
			descIDs := make([]uuid.UUID, 0, 4)
			for rows.Next() {
				var n descNode
				if err := rows.Scan(&n.id, &n.status); err != nil {
					rows.Close()
					return err
				}
				descendants = append(descendants, n)
				descIDs = append(descIDs, n.id)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()

			if len(descIDs) > 0 {
				if _, err := tx.Exec(ctx, `
					UPDATE public.assets
					   SET status = 'DIHAPUSKAN',
					       version = version + 1,
					       updated_at = now()
					 WHERE id = ANY($1)`, descIDs); err != nil {
					return err
				}
				for _, n := range descendants {
					affectedComponents++
					if err := insertAssetEventTx(ctx, tx, n.id, assets.EventStatusChanged, actor, map[string]any{
						"from":            n.status,
						"to":              assets.StatusWrittenOff,
						"disposal_id":     req.DocumentID,
						"disposal_no":     disposalNo,
						"method":          method,
						"parent_asset_id": assetID,
					}); err != nil {
						return err
					}
				}
			}

		case ComponentDetachIdle:
			type childNode struct {
				id     uuid.UUID
				status string
			}
			rows, err := tx.Query(ctx, `
				SELECT id, status
				  FROM public.assets
				 WHERE parent_asset_id = $1
				 ORDER BY id ASC
				   FOR NO KEY UPDATE`, assetID)
			if err != nil {
				return err
			}
			var children []childNode
			childIDs := make([]uuid.UUID, 0, 4)
			for rows.Next() {
				var ch childNode
				if err := rows.Scan(&ch.id, &ch.status); err != nil {
					rows.Close()
					return err
				}
				children = append(children, ch)
				childIDs = append(childIDs, ch.id)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()

			if len(childIDs) > 0 {
				if _, err := tx.Exec(ctx, `
					UPDATE public.assets
					   SET parent_asset_id = NULL,
					       status = 'IDLE',
					       version = version + 1,
					       updated_at = now()
					 WHERE id = ANY($1)`, childIDs); err != nil {
					return err
				}
				for _, ch := range children {
					affectedComponents++
					if err := insertAssetEventTx(ctx, tx, ch.id, assets.EventRemoved, actor, map[string]any{
						"role":            "component",
						"parent_asset_id": assetID,
						"parent_code":     assetCode,
						"disposal_id":     req.DocumentID,
						"disposal_no":     disposalNo,
					}); err != nil {
						return err
					}
					if err := insertAssetEventTx(ctx, tx, ch.id, assets.EventStatusChanged, actor, map[string]any{
						"from":        ch.status,
						"to":          assets.StatusIdle,
						"disposal_id": req.DocumentID,
						"disposal_no": disposalNo,
					}); err != nil {
						return err
					}
				}
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.disposals
			   SET status = 'DISETUJUI',
			       approved_at = now(),
			       completed_at = now(),
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}

		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "disposal.approved",
			EntityType: "disposal",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"disposal_no":         disposalNo,
				"asset_id":            assetID.String(),
				"method":              method,
				"component_action":    componentAction,
				"affected_components": affectedComponents,
				"approval_request_id": req.ID.String(),
			},
		})

	case approvals.StatusRejected:
		if _, err := tx.Exec(ctx, `
			UPDATE public.disposals
			   SET status = 'DITOLAK',
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "disposal.rejected",
			EntityType: "disposal",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"disposal_no":         disposalNo,
				"approval_request_id": req.ID.String(),
			},
		})

	case approvals.StatusCancelled:
		if _, err := tx.Exec(ctx, `
			UPDATE public.disposals
			   SET status = 'DRAFT',
			       current_approval_request_id = NULL,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "disposal.approval_cancelled",
			EntityType: "disposal",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"disposal_no":         disposalNo,
				"approval_request_id": req.ID.String(),
			},
		})

	default:
		return nil
	}
}

// Cancel cancels a disposal from DRAFT or DITOLAK.
func (s *Store) Cancel(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (Disposal, error) {
	if actor == uuid.Nil {
		return Disposal{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return Disposal{}, fieldErr("version", "invalid")
	}

	var out Disposal
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		d, err := lockDisposalTx(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if d.version != version {
			return ErrVersionConflict
		}
		if d.status != StatusDraft && d.status != StatusDitolak {
			return ErrInvalidStatus
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.disposals
			   SET status = 'DIBATALKAN',
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, d.id); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "disposal.cancelled",
			EntityType: "disposal",
			EntityID:   d.id,
			Data: map[string]any{
				"disposal_no":     d.disposalNo,
				"previous_status": string(d.status),
			},
		}); err != nil {
			return err
		}

		out, err = loadDisposalTx(ctx, tx, d.id)
		return err
	})
	if err != nil {
		return Disposal{}, mapPGError(err, "cancel")
	}
	return out, nil
}

func insertAssetEventTx(ctx context.Context, tx db.Tx, assetID uuid.UUID, eventType string, actor uuid.UUID, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO public.asset_events (asset_id, type, actor_user_id, data)
		VALUES ($1, $2, $3, $4)`,
		assetID, eventType, actor, raw)
	return err
}
