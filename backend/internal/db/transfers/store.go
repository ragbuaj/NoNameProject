// Package transfers stores cross-site asset transfer requests, approval integration,
// shipping, and atomic subtree handover on receipt (issue #33, spec 3.9).
package transfers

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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

const lockTimeout = "5s"

// Store manages cross-site asset transfers and their lifecycle transitions.
type Store struct {
	db        *db.DB
	approvals *approvals.Store
}

// NewStore creates a transfers Store.
func NewStore(d *db.DB, app *approvals.Store) *Store {
	return &Store{
		db:        d,
		approvals: app,
	}
}

// RegisterApprovalHook registers OnApprovalDecision on the approval store for TRANSFER documents.
func (s *Store) RegisterApprovalHook() {
	if s.approvals == nil {
		return
	}
	s.approvals.RegisterDecisionHook(approvals.DocTransfer, s.OnApprovalDecision)
}

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

const selectTransfer = `
SELECT t.id, t.transfer_no, t.company_id,
       t.from_site_id, fs.code, fs.name,
       t.to_site_id, ts.code, ts.name,
       t.to_location_id, tl.name,
       t.to_department_id, COALESCE(td.name, ''),
       t.to_custodian_employee_id, COALESCE(te.name, ''),
       t.department_id, COALESCE(d.name, ''),
       t.status, t.reason, t.shipping_ref, t.handover_notes,
       t.current_approval_request_id,
       t.requested_by, COALESCE(ru.display_name, ''),
       t.submitted_at, t.approved_at,
       t.shipped_at, t.shipped_by, COALESCE(su.display_name, ''),
       t.received_at, t.received_by, COALESCE(rcu.display_name, ''),
       (SELECT count(*) FROM public.transfer_lines ln WHERE ln.transfer_id = t.id),
       t.version, t.created_at, t.updated_at
  FROM public.transfers t
  JOIN public.sites fs ON fs.id = t.from_site_id
  JOIN public.sites ts ON ts.id = t.to_site_id
  JOIN public.locations tl ON tl.id = t.to_location_id
  JOIN public.users ru ON ru.id = t.requested_by
  LEFT JOIN public.departments td ON td.id = t.to_department_id
  LEFT JOIN public.employees te ON te.id = t.to_custodian_employee_id
  LEFT JOIN public.departments d ON d.id = t.department_id
  LEFT JOIN public.users su ON su.id = t.shipped_by
  LEFT JOIN public.users rcu ON rcu.id = t.received_by`

func scanTransfer(row interface{ Scan(...any) error }) (Transfer, error) {
	var (
		tr     Transfer
		status string
	)
	err := row.Scan(
		&tr.ID, &tr.TransferNo, &tr.CompanyID,
		&tr.FromSiteID, &tr.FromSiteCode, &tr.FromSiteName,
		&tr.ToSiteID, &tr.ToSiteCode, &tr.ToSiteName,
		&tr.ToLocationID, &tr.ToLocationName,
		&tr.ToDepartmentID, &tr.ToDepartmentName,
		&tr.ToCustodianEmployeeID, &tr.ToCustodianName,
		&tr.DepartmentID, &tr.DepartmentName,
		&status, &tr.Reason, &tr.ShippingRef, &tr.HandoverNotes,
		&tr.CurrentApprovalRequestID,
		&tr.RequestedBy, &tr.RequestedByName,
		&tr.SubmittedAt, &tr.ApprovedAt,
		&tr.ShippedAt, &tr.ShippedBy, &tr.ShippedByName,
		&tr.ReceivedAt, &tr.ReceivedBy, &tr.ReceivedByName,
		&tr.LineCount,
		&tr.Version, &tr.CreatedAt, &tr.UpdatedAt,
	)
	if err != nil {
		return Transfer{}, err
	}
	tr.Status = Status(status)
	return tr, nil
}

const selectTransferLines = `
SELECT ln.id, ln.transfer_id, ln.asset_id,
       a.asset_code, a.name, a.status,
       (SELECT count(*) FROM public.assets ch WHERE ch.site_id = a.site_id AND ch.parent_asset_id = a.id),
       ln.from_location_id, fl.name,
       ln.from_department_id, fd.name,
       ln.from_custodian_employee_id, COALESCE(fe.name, ''),
       ln.shipped_condition_id, COALESCE(sc.name, ''),
       ln.received_condition_id, COALESCE(rc.name, ''),
       ln.notes, ln.created_at
  FROM public.transfer_lines ln
  JOIN public.assets a ON a.id = ln.asset_id
  JOIN public.locations fl ON fl.id = ln.from_location_id
  JOIN public.departments fd ON fd.id = ln.from_department_id
  LEFT JOIN public.employees fe ON fe.id = ln.from_custodian_employee_id
  LEFT JOIN public.asset_conditions sc ON sc.id = ln.shipped_condition_id
  LEFT JOIN public.asset_conditions rc ON rc.id = ln.received_condition_id
 WHERE ln.transfer_id = $1
 ORDER BY ln.created_at ASC, ln.id ASC`

func loadLinesTx(ctx context.Context, tx db.Tx, transferID uuid.UUID) ([]TransferLine, error) {
	rows, err := tx.Query(ctx, selectTransferLines, transferID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	lines := []TransferLine{}
	for rows.Next() {
		var ln TransferLine
		if err := rows.Scan(
			&ln.ID, &ln.TransferID, &ln.AssetID,
			&ln.AssetCode, &ln.AssetName, &ln.AssetStatus,
			&ln.ComponentCount,
			&ln.FromLocationID, &ln.FromLocationName,
			&ln.FromDepartmentID, &ln.FromDepartmentName,
			&ln.FromCustodianEmployeeID, &ln.FromCustodianName,
			&ln.ShippedConditionID, &ln.ShippedConditionName,
			&ln.ReceivedConditionID, &ln.ReceivedConditionName,
			&ln.Notes, &ln.CreatedAt,
		); err != nil {
			return nil, err
		}
		lines = append(lines, ln)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}

func loadDetailTx(ctx context.Context, tx db.Tx, id uuid.UUID) (TransferDetail, error) {
	tr, err := scanTransfer(tx.QueryRow(ctx, selectTransfer+` WHERE t.id = $1`, id))
	if err != nil {
		return TransferDetail{}, err
	}
	lines, err := loadLinesTx(ctx, tx, id)
	if err != nil {
		return TransferDetail{}, err
	}
	return TransferDetail{Transfer: tr, Lines: lines}, nil
}

func generateTransferNo(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("MUT-%s-%X", now.UTC().Format("20060102"), b), nil
}

var ilikeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Create creates a new cross-site transfer in DRAFT status.
func (s *Store) Create(ctx context.Context, assetScope authz.Scoped, actor uuid.UUID, in CreateInput) (TransferDetail, error) {
	if actor == uuid.Nil {
		return TransferDetail{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return TransferDetail{}, err
	}

	transferNo, err := generateTransferNo(time.Now())
	if err != nil {
		return TransferDetail{}, fmt.Errorf("transfers: generate transfer_no: %w", err)
	}

	assetIDs := make([]uuid.UUID, len(in.Lines))
	for i, ln := range in.Lines {
		assetIDs[i] = ln.AssetID
	}
	sortedIDs := slices.Clone(assetIDs)
	slices.SortFunc(sortedIDs, func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	})

	var out TransferDetail
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		type assetRow struct {
			id           uuid.UUID
			companyID    uuid.UUID
			siteID       uuid.UUID
			locationID   uuid.UUID
			departmentID uuid.UUID
			custodianID  *uuid.UUID
			parentID     *uuid.UUID
			status       string
		}

		args := []any{sortedIDs}
		cond := assetScope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})

		rows, err := tx.Query(ctx, `
			SELECT a.id, a.company_id, a.site_id, a.location_id, a.department_id,
			       a.custodian_employee_id, a.parent_asset_id, a.status
			  FROM public.assets a
			 WHERE a.id = ANY($1) AND (`+cond+`)
			 ORDER BY a.id ASC
			   FOR SHARE OF a`, args...)
		if err != nil {
			return err
		}
		byID := make(map[uuid.UUID]assetRow, len(sortedIDs))
		for rows.Next() {
			var r assetRow
			if err := rows.Scan(
				&r.id, &r.companyID, &r.siteID, &r.locationID, &r.departmentID,
				&r.custodianID, &r.parentID, &r.status,
			); err != nil {
				rows.Close()
				return err
			}
			byID[r.id] = r
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		if len(byID) != len(sortedIDs) {
			return ErrNotFound
		}

		var (
			companyID  uuid.UUID
			fromSiteID uuid.UUID
		)
		for i, ln := range in.Lines {
			a := byID[ln.AssetID]
			if a.parentID != nil {
				return fieldErr("lines.asset_id", "is_component")
			}
			switch a.status {
			case "HILANG", "DIHAPUSKAN", "DIPINJAM":
				return fieldErr("lines.asset_id", "invalid_status")
			}
			if i == 0 {
				companyID = a.companyID
				fromSiteID = a.siteID
			} else if a.companyID != companyID || a.siteID != fromSiteID {
				return fieldErr("lines.asset_id", "different_site")
			}
		}

		if fromSiteID == in.ToSiteID {
			return ErrSameSite
		}

		var (
			toSiteCompanyID uuid.UUID
			toSiteActive    bool
		)
		if err := tx.QueryRow(ctx, `
			SELECT company_id, is_active
			  FROM public.sites
			 WHERE id = $1`, in.ToSiteID).Scan(&toSiteCompanyID, &toSiteActive); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return fieldErr("to_site_id", "not_found")
			}
			return err
		}
		if !toSiteActive {
			return fieldErr("to_site_id", "inactive")
		}
		if toSiteCompanyID != companyID {
			return fieldErr("to_site_id", "different_company")
		}

		var (
			toLocSiteID uuid.UUID
			toLocActive bool
		)
		if err := tx.QueryRow(ctx, `
			SELECT site_id, is_active
			  FROM public.locations
			 WHERE id = $1`, in.ToLocationID).Scan(&toLocSiteID, &toLocActive); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return fieldErr("to_location_id", "not_found")
			}
			return err
		}
		if !toLocActive {
			return fieldErr("to_location_id", "inactive")
		}
		if toLocSiteID != in.ToSiteID {
			return fieldErr("to_location_id", "different_site")
		}

		if in.ToDepartmentID != nil {
			var (
				deptCompanyID uuid.UUID
				deptActive    bool
			)
			if err := tx.QueryRow(ctx, `
				SELECT company_id, is_active
				  FROM public.departments
				 WHERE id = $1`, *in.ToDepartmentID).Scan(&deptCompanyID, &deptActive); err != nil {
				if errors.Is(err, db.ErrNoRows) {
					return fieldErr("to_department_id", "not_found")
				}
				return err
			}
			if !deptActive {
				return fieldErr("to_department_id", "inactive")
			}
			if deptCompanyID != companyID {
				return fieldErr("to_department_id", "different_company")
			}
		}

		if in.ToCustodianEmployeeID != nil {
			var (
				empCompanyID uuid.UUID
				empActive    bool
			)
			if err := tx.QueryRow(ctx, `
				SELECT company_id, is_active
				  FROM public.employees
				 WHERE id = $1`, *in.ToCustodianEmployeeID).Scan(&empCompanyID, &empActive); err != nil {
				if errors.Is(err, db.ErrNoRows) {
					return fieldErr("to_custodian_employee_id", "not_found")
				}
				return err
			}
			if !empActive {
				return fieldErr("to_custodian_employee_id", "inactive")
			}
			if empCompanyID != companyID {
				return fieldErr("to_custodian_employee_id", "different_company")
			}
		}

		var inActiveTransfer bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1
				  FROM public.transfer_lines tl
				  JOIN public.transfers t ON t.id = tl.transfer_id
				 WHERE tl.asset_id = ANY($1)
				   AND t.status IN ('DRAFT', 'DIAJUKAN', 'DISETUJUI', 'DALAM_PERJALANAN')
			)`, sortedIDs).Scan(&inActiveTransfer); err != nil {
			return err
		}
		if inActiveTransfer {
			return ErrAssetInActiveTransfer
		}

		firstDeptID := byID[in.Lines[0].AssetID].departmentID
		var transferID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.transfers (
				transfer_no, company_id, from_site_id, to_site_id, to_location_id,
				to_department_id, to_custodian_employee_id, department_id,
				status, reason, requested_by
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'DRAFT', $9, $10)
			RETURNING id`,
			transferNo, companyID, fromSiteID, in.ToSiteID, in.ToLocationID,
			in.ToDepartmentID, in.ToCustodianEmployeeID, firstDeptID,
			in.Reason, actor,
		).Scan(&transferID); err != nil {
			return err
		}

		for _, ln := range in.Lines {
			a := byID[ln.AssetID]
			if _, err := tx.Exec(ctx, `
				INSERT INTO public.transfer_lines (
					transfer_id, asset_id, from_location_id, from_department_id,
					from_custodian_employee_id, notes
				) VALUES ($1, $2, $3, $4, $5, $6)`,
				transferID, a.id, a.locationID, a.departmentID, a.custodianID, ln.Notes,
			); err != nil {
				return err
			}
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "transfer.created",
			EntityType: "transfer",
			EntityID:   transferID,
			Data: map[string]any{
				"transfer_no":  transferNo,
				"from_site_id": fromSiteID.String(),
				"to_site_id":   in.ToSiteID.String(),
				"line_count":   len(in.Lines),
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, transferID)
		return err
	})
	if err != nil {
		return TransferDetail{}, mapPGError(err, "create")
	}
	return out, nil
}

// List returns paginated transfers visible within scope, newest first, along with status summary counts.
func (s *Store) List(ctx context.Context, scope authz.Scoped, filter ListFilter) (ListResult, error) {
	if filter.Status != "" && !filter.Status.Valid() {
		return ListResult{}, fieldErr("status", "invalid")
	}
	if filter.Direction != "" {
		if !filter.Direction.Valid() {
			return ListResult{}, fieldErr("direction", "invalid")
		}
		if filter.SiteID == uuid.Nil {
			return ListResult{}, fieldErr("site_id", "required")
		}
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

	res := ListResult{Items: []Transfer{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var baseArgs []any
		baseArg := func(v any) string {
			baseArgs = append(baseArgs, v)
			return fmt.Sprintf("$%d", len(baseArgs))
		}

		baseWhere := []string{"(" + scope.SQL(baseArg) + ")"}
		if filter.FromSiteID != uuid.Nil {
			baseWhere = append(baseWhere, "t.from_site_id = "+baseArg(filter.FromSiteID))
		}
		if filter.ToSiteID != uuid.Nil {
			baseWhere = append(baseWhere, "t.to_site_id = "+baseArg(filter.ToSiteID))
		}
		if filter.SiteID != uuid.Nil {
			switch filter.Direction {
			case DirectionIncoming:
				baseWhere = append(baseWhere, "t.to_site_id = "+baseArg(filter.SiteID))
			case DirectionOutgoing:
				baseWhere = append(baseWhere, "t.from_site_id = "+baseArg(filter.SiteID))
			default:
				p := baseArg(filter.SiteID)
				baseWhere = append(baseWhere, fmt.Sprintf("(t.from_site_id = %s OR t.to_site_id = %s)", p, p))
			}
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := baseArg(pattern)
			baseWhere = append(baseWhere, fmt.Sprintf(
				`(t.transfer_no ILIKE %s ESCAPE '\' OR t.reason ILIKE %s ESCAPE '\' OR t.shipping_ref ILIKE %s ESCAPE '\' OR EXISTS (SELECT 1 FROM public.transfer_lines tl JOIN public.assets a ON a.id = tl.asset_id WHERE tl.transfer_id = t.id AND (a.asset_code ILIKE %s ESCAPE '\' OR a.name ILIKE %s ESCAPE '\')))`,
				p, p, p, p, p,
			))
		}

		baseWhereSQL := " WHERE " + strings.Join(baseWhere, " AND ")
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE t.status = 'DRAFT'),
			       COUNT(*) FILTER (WHERE t.status = 'DIAJUKAN'),
			       COUNT(*) FILTER (WHERE t.status = 'DISETUJUI'),
			       COUNT(*) FILTER (WHERE t.status = 'DALAM_PERJALANAN'),
			       COUNT(*) FILTER (WHERE t.status = 'DITERIMA')
			  FROM public.transfers t`+baseWhereSQL, baseArgs...).Scan(
			&res.Summary.TotalDraft,
			&res.Summary.TotalPending,
			&res.Summary.TotalApproved,
			&res.Summary.TotalInTransit,
			&res.Summary.TotalReceived,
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
			where = append(where, "t.status = "+arg(string(filter.Status)))
		}
		whereSQL := " WHERE " + strings.Join(where, " AND ")

		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.transfers t`+whereSQL, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		listQuery := selectTransfer + whereSQL +
			" ORDER BY t.created_at DESC, t.id DESC" +
			" LIMIT " + arg(limit) +
			" OFFSET " + arg(filter.Offset)

		rows, err := tx.Query(ctx, listQuery, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			tr, err := scanTransfer(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, tr)
		}
		return rows.Err()
	})
	if err != nil {
		return ListResult{}, mapPGError(err, "list")
	}
	return res, nil
}

// Get returns one transfer detail visible within scope.
func (s *Store) Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (TransferDetail, error) {
	var out TransferDetail
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{id}
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})
		tr, err := scanTransfer(tx.QueryRow(ctx, selectTransfer+` WHERE t.id = $1 AND (`+cond+`)`, args...))
		if err != nil {
			return err
		}
		lines, err := loadLinesTx(ctx, tx, tr.ID)
		if err != nil {
			return err
		}
		out = TransferDetail{Transfer: tr, Lines: lines}
		return nil
	})
	if err != nil {
		return TransferDetail{}, mapPGError(err, "get")
	}
	return out, nil
}

type lockedTransfer struct {
	id                    uuid.UUID
	transferNo            string
	companyID             uuid.UUID
	fromSiteID            uuid.UUID
	toSiteID              uuid.UUID
	toLocationID          uuid.UUID
	toDepartmentID        *uuid.UUID
	toCustodianEmployeeID *uuid.UUID
	departmentID          *uuid.UUID
	status                Status
	requestedBy           uuid.UUID
	version               int32
}

func lockTransferTx(ctx context.Context, tx db.Tx, scope authz.Scoped, id uuid.UUID) (lockedTransfer, error) {
	args := []any{id}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var (
		lt        lockedTransfer
		statusStr string
	)
	err := tx.QueryRow(ctx, `
		SELECT t.id, t.transfer_no, t.company_id, t.from_site_id, t.to_site_id,
		       t.to_location_id, t.to_department_id, t.to_custodian_employee_id,
		       t.department_id, t.status, t.requested_by, t.version
		  FROM public.transfers t
		 WHERE t.id = $1 AND (`+cond+`)
		   FOR NO KEY UPDATE OF t`, args...).Scan(
		&lt.id, &lt.transferNo, &lt.companyID, &lt.fromSiteID, &lt.toSiteID,
		&lt.toLocationID, &lt.toDepartmentID, &lt.toCustodianEmployeeID,
		&lt.departmentID, &statusStr, &lt.requestedBy, &lt.version,
	)
	if err != nil {
		return lockedTransfer{}, err
	}
	lt.status = Status(statusStr)
	return lt, nil
}

// Submit submits a DRAFT or DITOLAK transfer into the approval engine.
func (s *Store) Submit(ctx context.Context, originScope authz.Scoped, actor, id uuid.UUID, version int32) (TransferDetail, error) {
	if actor == uuid.Nil {
		return TransferDetail{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return TransferDetail{}, fieldErr("version", "invalid")
	}

	var out TransferDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		tr, err := lockTransferTx(ctx, tx, originScope, id)
		if err != nil {
			return err
		}
		if tr.version != version {
			return ErrVersionConflict
		}
		if tr.status != StatusDraft && tr.status != StatusDitolak {
			return ErrInvalidStatus
		}
		if s.approvals == nil {
			return ErrNoApprovalRule
		}

		toSiteID := tr.toSiteID
		ownerID := tr.requestedBy
		req, err := s.approvals.SubmitTx(ctx, tx, approvals.SubmitInput{
			DocumentContext: approvals.DocumentContext{
				DocumentType:      approvals.DocTransfer,
				DocumentID:        tr.id,
				DocumentRef:       tr.transferNo,
				CompanyID:         tr.companyID,
				SiteID:            tr.fromSiteID,
				DestinationSiteID: &toSiteID,
				DepartmentID:      tr.departmentID,
				RequesterUserID:   actor,
				DocumentOwnerID:   &ownerID,
			},
		})
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.transfers
			   SET status = 'DIAJUKAN',
			       current_approval_request_id = $2,
			       submitted_at = now(),
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, tr.id, req.ID); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "transfer.submitted",
			EntityType: "transfer",
			EntityID:   tr.id,
			Data: map[string]any{
				"transfer_no":         tr.transferNo,
				"approval_request_id": req.ID.String(),
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, tr.id)
		return err
	})
	if err != nil {
		return TransferDetail{}, mapPGError(err, "submit")
	}
	return out, nil
}

// OnApprovalDecision is the transactional hook invoked by the approval engine when
// a TRANSFER approval request reaches APPROVED, REJECTED, or CANCELLED.
func (s *Store) OnApprovalDecision(ctx context.Context, tx db.Tx, req approvals.Request, actor uuid.UUID, _ string) error {
	var (
		transferNo   string
		statusStr    string
		currentReqID *uuid.UUID
	)
	err := tx.QueryRow(ctx, `
		SELECT transfer_no, status, current_approval_request_id
		  FROM public.transfers
		 WHERE id = $1
		   FOR UPDATE`, req.DocumentID).Scan(&transferNo, &statusStr, &currentReqID)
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
		if _, err := tx.Exec(ctx, `
			UPDATE public.transfers
			   SET status = 'DISETUJUI',
			       approved_at = now(),
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "transfer.approved",
			EntityType: "transfer",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"transfer_no":         transferNo,
				"approval_request_id": req.ID.String(),
			},
		})

	case approvals.StatusRejected:
		if _, err := tx.Exec(ctx, `
			UPDATE public.transfers
			   SET status = 'DITOLAK',
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "transfer.rejected",
			EntityType: "transfer",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"transfer_no":         transferNo,
				"approval_request_id": req.ID.String(),
			},
		})

	case approvals.StatusCancelled:
		if _, err := tx.Exec(ctx, `
			UPDATE public.transfers
			   SET status = 'DRAFT',
			       current_approval_request_id = NULL,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "transfer.approval_cancelled",
			EntityType: "transfer",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"transfer_no":         transferNo,
				"approval_request_id": req.ID.String(),
			},
		})

	default:
		return nil
	}
}

// Ship marks an approved transfer as DALAM_PERJALANAN. Assets remain at the origin site until Receive.
func (s *Store) Ship(ctx context.Context, originScope authz.Scoped, actor, id uuid.UUID, in ShipInput) (TransferDetail, error) {
	if actor == uuid.Nil {
		return TransferDetail{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return TransferDetail{}, err
	}

	var out TransferDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		tr, err := lockTransferTx(ctx, tx, originScope, id)
		if err != nil {
			return err
		}
		if tr.version != in.Version {
			return ErrVersionConflict
		}
		if tr.status != StatusDisetujui {
			return ErrInvalidStatus
		}

		for _, lc := range in.LineConditions {
			if lc.ShippedConditionID != nil {
				if err := checkActiveConditionTx(ctx, tx, *lc.ShippedConditionID, "line_conditions.shipped_condition_id"); err != nil {
					return err
				}
			}
			tag, err := tx.Exec(ctx, `
				UPDATE public.transfer_lines
				   SET shipped_condition_id = $3
				 WHERE transfer_id = $1 AND asset_id = $2`,
				tr.id, lc.AssetID, lc.ShippedConditionID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return fieldErr("line_conditions.asset_id", "not_found")
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.transfers
			   SET status = 'DALAM_PERJALANAN',
			       shipping_ref = $2,
			       shipped_at = now(),
			       shipped_by = $3,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, tr.id, in.ShippingRef, actor); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "transfer.shipped",
			EntityType: "transfer",
			EntityID:   tr.id,
			Data: map[string]any{
				"transfer_no":  tr.transferNo,
				"shipping_ref": in.ShippingRef,
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, tr.id)
		return err
	})
	if err != nil {
		return TransferDetail{}, mapPGError(err, "ship")
	}
	return out, nil
}

// Receive completes handover at the destination site, atomically moving each transferred
// root asset and all of its installed descendant components to the destination site/location.
func (s *Store) Receive(ctx context.Context, destScope authz.Scoped, actor, id uuid.UUID, in ReceiveInput) (TransferDetail, error) {
	if actor == uuid.Nil {
		return TransferDetail{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return TransferDetail{}, err
	}

	var out TransferDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT public.assets_lock_for_change(public.current_tenant_id())`); err != nil {
			return err
		}

		tr, err := lockTransferTx(ctx, tx, destScope, id)
		if err != nil {
			return err
		}
		if tr.version != in.Version {
			return ErrVersionConflict
		}
		if tr.status != StatusDalamPerjalanan {
			return ErrInvalidStatus
		}

		receivedCondByAsset := make(map[uuid.UUID]*uuid.UUID, len(in.LineConditions))
		for _, lc := range in.LineConditions {
			if lc.ReceivedConditionID != nil {
				if err := checkActiveConditionTx(ctx, tx, *lc.ReceivedConditionID, "line_conditions.received_condition_id"); err != nil {
					return err
				}
			}
			tag, err := tx.Exec(ctx, `
				UPDATE public.transfer_lines
				   SET received_condition_id = $3,
				       notes = CASE WHEN $4 <> '' THEN $4 ELSE notes END
				 WHERE transfer_id = $1 AND asset_id = $2`,
				tr.id, lc.AssetID, lc.ReceivedConditionID, lc.Notes)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return fieldErr("line_conditions.asset_id", "not_found")
			}
			receivedCondByAsset[lc.AssetID] = lc.ReceivedConditionID
		}

		lineRows, err := tx.Query(ctx, `
			SELECT asset_id, received_condition_id
			  FROM public.transfer_lines
			 WHERE transfer_id = $1
			 ORDER BY created_at ASC, id ASC`, tr.id)
		if err != nil {
			return err
		}
		type lineTarget struct {
			assetID        uuid.UUID
			receivedCondID *uuid.UUID
		}
		var targets []lineTarget
		for lineRows.Next() {
			var lt lineTarget
			if err := lineRows.Scan(&lt.assetID, &lt.receivedCondID); err != nil {
				lineRows.Close()
				return err
			}
			if cond, ok := receivedCondByAsset[lt.assetID]; ok {
				lt.receivedCondID = cond
			}
			targets = append(targets, lt)
		}
		if err := lineRows.Err(); err != nil {
			lineRows.Close()
			return err
		}
		lineRows.Close()

		movedAssets := 0
		for _, lt := range targets {
			type treeNode struct {
				id           uuid.UUID
				siteID       uuid.UUID
				locationID   uuid.UUID
				departmentID uuid.UUID
				custodianID  *uuid.UUID
				conditionID  *uuid.UUID
				depth        int
			}
			treeRows, err := tx.Query(ctx, `
				WITH RECURSIVE tree AS (
					SELECT a.id, a.site_id, a.location_id, a.department_id,
					       a.custodian_employee_id, a.condition_id, 0 AS depth
					  FROM public.assets a
					 WHERE a.id = $1
					UNION ALL
					SELECT c.id, c.site_id, c.location_id, c.department_id,
					       c.custodian_employee_id, c.condition_id, t.depth + 1
					  FROM public.assets c
					  JOIN tree t ON c.parent_asset_id = t.id
					 WHERE t.depth < 8
				)
				SELECT id, site_id, location_id, department_id, custodian_employee_id, condition_id, depth
				  FROM tree
				 ORDER BY depth ASC, id ASC`, lt.assetID)
			if err != nil {
				return err
			}
			var nodes []treeNode
			nodeIDs := make([]uuid.UUID, 0, 4)
			for treeRows.Next() {
				var n treeNode
				if err := treeRows.Scan(
					&n.id, &n.siteID, &n.locationID, &n.departmentID,
					&n.custodianID, &n.conditionID, &n.depth,
				); err != nil {
					treeRows.Close()
					return err
				}
				nodes = append(nodes, n)
				nodeIDs = append(nodeIDs, n.id)
			}
			if err := treeRows.Err(); err != nil {
				treeRows.Close()
				return err
			}
			treeRows.Close()

			if len(nodes) == 0 {
				return ErrNotFound
			}

			// Update the entire subtree atomically. assets_parent_fk is DEFERRABLE
			// INITIALLY DEFERRED so updating parent and descendants together succeeds.
			if _, err := tx.Exec(ctx, `
				UPDATE public.assets
				   SET site_id = $2,
				       location_id = $3,
				       department_id = COALESCE($4, department_id),
				       custodian_employee_id = CASE WHEN $5::uuid IS NOT NULL THEN $5::uuid ELSE custodian_employee_id END,
				       condition_id = CASE WHEN id = $6 AND $7::uuid IS NOT NULL THEN $7::uuid ELSE condition_id END,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = ANY($1)`,
				nodeIDs,
				tr.toSiteID,
				tr.toLocationID,
				tr.toDepartmentID,
				tr.toCustodianEmployeeID,
				lt.assetID,
				lt.receivedCondID,
			); err != nil {
				return err
			}

			for _, n := range nodes {
				movedAssets++
				if err := insertAssetEventTx(ctx, tx, n.id, "MOVED", actor, map[string]any{
					"from_site_id":     n.siteID,
					"to_site_id":       tr.toSiteID,
					"from_location_id": n.locationID,
					"to_location_id":   tr.toLocationID,
					"transfer_id":      tr.id,
					"transfer_no":      tr.transferNo,
				}); err != nil {
					return err
				}
				if tr.toCustodianEmployeeID != nil && !sameUUIDPtr(n.custodianID, tr.toCustodianEmployeeID) {
					if err := insertAssetEventTx(ctx, tx, n.id, "CUSTODIAN_CHANGED", actor, map[string]any{
						"from_employee_id": n.custodianID,
						"to_employee_id":   tr.toCustodianEmployeeID,
						"transfer_id":      tr.id,
						"transfer_no":      tr.transferNo,
					}); err != nil {
						return err
					}
				}
				if n.depth == 0 && lt.receivedCondID != nil && !sameUUIDPtr(n.conditionID, lt.receivedCondID) {
					if err := insertAssetEventTx(ctx, tx, n.id, "CONDITION_CHANGED", actor, map[string]any{
						"from_condition_id": n.conditionID,
						"to_condition_id":   lt.receivedCondID,
						"transfer_id":       tr.id,
						"transfer_no":       tr.transferNo,
					}); err != nil {
						return err
					}
				}
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.transfers
			   SET status = 'DITERIMA',
			       received_at = now(),
			       received_by = $2,
			       handover_notes = $3,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, tr.id, actor, in.HandoverNotes); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "transfer.received",
			EntityType: "transfer",
			EntityID:   tr.id,
			Data: map[string]any{
				"transfer_no":  tr.transferNo,
				"moved_assets": movedAssets,
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, tr.id)
		return err
	})
	if err != nil {
		return TransferDetail{}, mapPGError(err, "receive")
	}
	return out, nil
}

// Cancel cancels a transfer from DRAFT, DITOLAK, or DISETUJUI.
func (s *Store) Cancel(ctx context.Context, originScope authz.Scoped, actor, id uuid.UUID, version int32) (TransferDetail, error) {
	if actor == uuid.Nil {
		return TransferDetail{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return TransferDetail{}, fieldErr("version", "invalid")
	}

	var out TransferDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		tr, err := lockTransferTx(ctx, tx, originScope, id)
		if err != nil {
			return err
		}
		if tr.version != version {
			return ErrVersionConflict
		}
		switch tr.status {
		case StatusDraft, StatusDitolak, StatusDisetujui:
		default:
			return ErrInvalidStatus
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.transfers
			   SET status = 'DIBATALKAN',
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, tr.id); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "transfer.cancelled",
			EntityType: "transfer",
			EntityID:   tr.id,
			Data: map[string]any{
				"transfer_no":     tr.transferNo,
				"previous_status": string(tr.status),
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, tr.id)
		return err
	})
	if err != nil {
		return TransferDetail{}, mapPGError(err, "cancel")
	}
	return out, nil
}

func checkActiveConditionTx(ctx context.Context, tx db.Tx, condID uuid.UUID, field string) error {
	var isActive bool
	if err := tx.QueryRow(ctx, `
		SELECT is_active
		  FROM public.asset_conditions
		 WHERE id = $1`, condID).Scan(&isActive); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return fieldErr(field, "not_found")
		}
		return err
	}
	if !isActive {
		return fieldErr(field, "inactive")
	}
	return nil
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

func sameUUIDPtr(a, b *uuid.UUID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
