// Package stocktakes stores stocktake (stock opname) sessions, assignees, and
// idempotent QR/manual scan counts with offline-queue batch sync support (issue #31, ADR-0012).
package stocktakes

import (
	"context"
	"crypto/rand"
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

// Store manages stocktake sessions, field count batches, reconciliation, and approval integration.
// Scoped methods expect authz.Scoped built with Data("st").
type Store struct {
	db        *db.DB
	approvals *approvals.Store
}

// NewStore creates a stocktakes Store.
func NewStore(d *db.DB, app *approvals.Store) *Store {
	return &Store{
		db:        d,
		approvals: app,
	}
}

// RegisterApprovalHook registers OnApprovalDecision on the approval store for STOCKTAKE_ADJUSTMENT documents.
func (s *Store) RegisterApprovalHook() {
	if s.approvals == nil {
		return
	}
	s.approvals.RegisterDecisionHook(approvals.DocStocktakeAdjustment, s.OnApprovalDecision)
}

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

const selectStocktake = `
SELECT st.id, st.session_no, st.title, st.company_id,
       st.site_id, s.code, s.name,
       st.location_id, COALESCE(l.name, ''),
       st.category_id, COALESCE(c.name, ''),
       st.status, st.period_start::text, st.period_end::text, st.notes,
       st.expected_count,
       (SELECT count(*) FROM public.stocktake_counts sc WHERE sc.stocktake_id = st.id),
       (SELECT count(*) FROM public.stocktake_counts sc WHERE sc.stocktake_id = st.id AND sc.asset_id IS NOT NULL),
       (SELECT count(*) FROM public.stocktake_counts sc WHERE sc.stocktake_id = st.id AND sc.asset_id IS NULL),
       (SELECT count(*) FROM public.stocktake_assignees sa WHERE sa.stocktake_id = st.id),
       st.current_approval_request_id,
       st.created_by, COALESCE(cu.display_name, ''),
       st.started_at, st.reconciliation_started_at, st.completed_at,
       st.version, st.created_at, st.updated_at
  FROM public.stocktakes st
  JOIN public.sites s ON s.id = st.site_id
  LEFT JOIN public.locations l ON l.id = st.location_id
  LEFT JOIN public.asset_categories c ON c.id = st.category_id
  JOIN public.users cu ON cu.id = st.created_by`

func scanStocktake(row interface{ Scan(...any) error }) (Stocktake, error) {
	var (
		st     Stocktake
		status string
	)
	err := row.Scan(
		&st.ID, &st.SessionNo, &st.Title, &st.CompanyID,
		&st.SiteID, &st.SiteCode, &st.SiteName,
		&st.LocationID, &st.LocationName,
		&st.CategoryID, &st.CategoryName,
		&status, &st.PeriodStart, &st.PeriodEnd, &st.Notes,
		&st.ExpectedCount,
		&st.CountedCount,
		&st.RegisteredCount,
		&st.UnregisteredCount,
		&st.AssigneeCount,
		&st.CurrentApprovalRequestID,
		&st.CreatedBy, &st.CreatedByName,
		&st.StartedAt, &st.ReconciliationStartedAt, &st.CompletedAt,
		&st.Version, &st.CreatedAt, &st.UpdatedAt,
	)
	if err != nil {
		return Stocktake{}, err
	}
	st.Status = Status(status)
	return st, nil
}

const selectAssignees = `
SELECT sa.id, sa.user_id, COALESCE(u.display_name, ''), COALESCE(u.email, ''), sa.created_at
  FROM public.stocktake_assignees sa
  JOIN public.users u ON u.id = sa.user_id
 WHERE sa.stocktake_id = $1
 ORDER BY sa.created_at ASC, sa.id ASC`

func loadAssigneesTx(ctx context.Context, tx db.Tx, stocktakeID uuid.UUID) ([]Assignee, error) {
	rows, err := tx.Query(ctx, selectAssignees, stocktakeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Assignee{}
	for rows.Next() {
		var a Assignee
		if err := rows.Scan(&a.ID, &a.UserID, &a.DisplayName, &a.Email, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func loadDetailTx(ctx context.Context, tx db.Tx, id uuid.UUID) (StocktakeDetail, error) {
	st, err := scanStocktake(tx.QueryRow(ctx, selectStocktake+` WHERE st.id = $1`, id))
	if err != nil {
		return StocktakeDetail{}, err
	}
	assignees, err := loadAssigneesTx(ctx, tx, id)
	if err != nil {
		return StocktakeDetail{}, err
	}
	return StocktakeDetail{Stocktake: st, Assignees: assignees}, nil
}

const selectCountItem = `
SELECT sc.id, sc.stocktake_id, sc.idempotency_key, sc.scanned_code,
       sc.asset_id, COALESCE(a.asset_code, ''), COALESCE(a.name, ''), COALESCE(a.status, ''),
       a.site_id, a.location_id, COALESCE(al.name, ''),
       sc.observed_location_id, COALESCE(ol.name, ''),
       sc.observed_condition_id, COALESCE(oc.code, ''), COALESCE(oc.name, ''),
       sc.scan_method, sc.scanned_at, sc.synced_at,
       sc.counted_by, COALESCE(cu.display_name, ''),
       sc.notes
  FROM public.stocktake_counts sc
  LEFT JOIN public.assets a ON a.id = sc.asset_id
  LEFT JOIN public.locations al ON al.id = a.location_id
  LEFT JOIN public.locations ol ON ol.id = sc.observed_location_id
  LEFT JOIN public.asset_conditions oc ON oc.id = sc.observed_condition_id
  JOIN public.users cu ON cu.id = sc.counted_by`

func scanCountItem(row interface{ Scan(...any) error }) (CountItem, error) {
	var (
		item       CountItem
		scanMethod string
	)
	err := row.Scan(
		&item.ID, &item.StocktakeID, &item.IdempotencyKey, &item.ScannedCode,
		&item.AssetID, &item.AssetCode, &item.AssetName, &item.AssetStatus,
		&item.AssetSiteID, &item.AssetLocationID, &item.AssetLocationName,
		&item.ObservedLocationID, &item.ObservedLocationName,
		&item.ObservedConditionID, &item.ObservedConditionCode, &item.ObservedConditionName,
		&scanMethod, &item.ScannedAt, &item.SyncedAt,
		&item.CountedBy, &item.CountedByName,
		&item.Notes,
	)
	if err != nil {
		return CountItem{}, err
	}
	item.ScanMethod = ScanMethod(scanMethod)
	return item, nil
}

func generateSessionNo(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("OPN-%s-%X", now.UTC().Format("20060102"), b), nil
}

var ilikeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Create creates a new stocktake session in DRAFT status along with its assignees.
func (s *Store) Create(ctx context.Context, scope authz.Scoped, actor uuid.UUID, in CreateInput) (StocktakeDetail, error) {
	if actor == uuid.Nil {
		return StocktakeDetail{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return StocktakeDetail{}, err
	}

	sessionNo, err := generateSessionNo(time.Now())
	if err != nil {
		return StocktakeDetail{}, fmt.Errorf("stocktakes: generate session_no: %w", err)
	}

	var out StocktakeDetail
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{in.SiteID}
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})

		var companyID uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT st.company_id
			  FROM (
				SELECT s.id AS site_id, s.company_id
				  FROM public.sites s
				 WHERE s.id = $1
			  ) st
			 WHERE (`+cond+`)`, args...).Scan(&companyID); err != nil {
			return err
		}

		if in.LocationID != nil {
			var locOK bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1
					  FROM public.locations
					 WHERE id = $1 AND site_id = $2
				)`, *in.LocationID, in.SiteID).Scan(&locOK); err != nil {
				return err
			}
			if !locOK {
				return fieldErr("location_id", "not_found")
			}
		}

		if in.CategoryID != nil {
			var catOK bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1
					  FROM public.asset_categories
					 WHERE id = $1
				)`, *in.CategoryID).Scan(&catOK); err != nil {
				return err
			}
			if !catOK {
				return fieldErr("category_id", "not_found")
			}
		}

		if len(in.AssigneeUserIDs) > 0 {
			var activeCount int
			if err := tx.QueryRow(ctx, `
				SELECT count(*)
				  FROM public.users
				 WHERE id = ANY($1)
				   AND status = 'active'`, in.AssigneeUserIDs).Scan(&activeCount); err != nil {
				return err
			}
			if activeCount != len(in.AssigneeUserIDs) {
				return fieldErr("assignee_user_ids", "not_found")
			}
		}

		var stocktakeID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.stocktakes (
				session_no, title, company_id, site_id, location_id, category_id,
				status, period_start, period_end, notes, expected_count, created_by
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				'DRAFT', $7::date, $8::date, $9, 0, $10
			)
			RETURNING id`,
			sessionNo, in.Title, companyID, in.SiteID, in.LocationID, in.CategoryID,
			in.PeriodStart, in.PeriodEnd, in.Notes, actor,
		).Scan(&stocktakeID); err != nil {
			return err
		}

		if len(in.AssigneeUserIDs) > 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO public.stocktake_assignees (stocktake_id, user_id)
				SELECT $1, u
				  FROM unnest($2::uuid[]) AS u`,
				stocktakeID, in.AssigneeUserIDs,
			); err != nil {
				return err
			}
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stocktake.created",
			EntityType: "stocktake",
			EntityID:   stocktakeID,
			Data: map[string]any{
				"session_no":     sessionNo,
				"site_id":        in.SiteID.String(),
				"assignee_count": len(in.AssigneeUserIDs),
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, stocktakeID)
		return err
	})
	if err != nil {
		return StocktakeDetail{}, mapPGError(err, "create")
	}
	return out, nil
}

// List returns paginated stocktake sessions visible within scope, newest first, along with status summary counts.
func (s *Store) List(ctx context.Context, scope authz.Scoped, filter ListFilter) (ListResult, error) {
	if filter.Status != "" && !filter.Status.Valid() {
		return ListResult{}, fieldErr("status", "invalid")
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

	res := ListResult{Items: []Stocktake{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var baseArgs []any
		baseArg := func(v any) string {
			baseArgs = append(baseArgs, v)
			return fmt.Sprintf("$%d", len(baseArgs))
		}

		baseWhere := []string{"(" + scope.SQL(baseArg) + ")"}
		if filter.SiteID != uuid.Nil {
			baseWhere = append(baseWhere, "st.site_id = "+baseArg(filter.SiteID))
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := baseArg(pattern)
			baseWhere = append(baseWhere, fmt.Sprintf(
				`(st.session_no ILIKE %s ESCAPE '\' OR st.title ILIKE %s ESCAPE '\' OR s.code ILIKE %s ESCAPE '\' OR s.name ILIKE %s ESCAPE '\' OR st.notes ILIKE %s ESCAPE '\')`,
				p, p, p, p, p,
			))
		}

		baseWhereSQL := " WHERE " + strings.Join(baseWhere, " AND ")
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE st.status = 'DRAFT'),
			       COUNT(*) FILTER (WHERE st.status = 'BERJALAN'),
			       COUNT(*) FILTER (WHERE st.status IN ('REKONSILIASI', 'MENUNGGU_APPROVAL')),
			       COUNT(*) FILTER (WHERE st.status = 'SELESAI')
			  FROM public.stocktakes st
			  JOIN public.sites s ON s.id = st.site_id`+baseWhereSQL, baseArgs...).Scan(
			&res.Summary.TotalDraft,
			&res.Summary.TotalRunning,
			&res.Summary.TotalReconciling,
			&res.Summary.TotalCompleted,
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
			where = append(where, "st.status = "+arg(string(filter.Status)))
		}
		whereSQL := " WHERE " + strings.Join(where, " AND ")

		if err := tx.QueryRow(ctx, `
			SELECT count(*)
			  FROM public.stocktakes st
			  JOIN public.sites s ON s.id = st.site_id`+whereSQL, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		listQuery := selectStocktake + whereSQL +
			" ORDER BY st.created_at DESC, st.id DESC" +
			" LIMIT " + arg(limit) +
			" OFFSET " + arg(filter.Offset)

		rows, err := tx.Query(ctx, listQuery, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			st, err := scanStocktake(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, st)
		}
		return rows.Err()
	})
	if err != nil {
		return ListResult{}, mapPGError(err, "list")
	}
	return res, nil
}

// Get returns one stocktake session and its assignees visible within scope.
func (s *Store) Get(ctx context.Context, scope authz.Scoped, id uuid.UUID) (StocktakeDetail, error) {
	var out StocktakeDetail
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		args := []any{id}
		cond := scope.SQL(func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		})
		st, err := scanStocktake(tx.QueryRow(ctx, selectStocktake+` WHERE st.id = $1 AND (`+cond+`)`, args...))
		if err != nil {
			return err
		}
		assignees, err := loadAssigneesTx(ctx, tx, st.ID)
		if err != nil {
			return err
		}
		out = StocktakeDetail{Stocktake: st, Assignees: assignees}
		return nil
	})
	if err != nil {
		return StocktakeDetail{}, mapPGError(err, "get")
	}
	return out, nil
}

type lockedStocktake struct {
	id         uuid.UUID
	sessionNo  string
	companyID  uuid.UUID
	siteID     uuid.UUID
	locationID *uuid.UUID
	categoryID *uuid.UUID
	createdBy  uuid.UUID
	status     Status
	version    int32
}

func lockStocktakeTx(ctx context.Context, tx db.Tx, scope authz.Scoped, id uuid.UUID, lockClause string) (lockedStocktake, error) {
	args := []any{id}
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	var (
		ls        lockedStocktake
		statusStr string
	)
	err := tx.QueryRow(ctx, `
		SELECT st.id, st.session_no, st.company_id, st.site_id,
		       st.location_id, st.category_id, st.created_by, st.status, st.version
		  FROM public.stocktakes st
		 WHERE st.id = $1 AND (`+cond+`)
		   `+lockClause, args...).Scan(
		&ls.id, &ls.sessionNo, &ls.companyID, &ls.siteID,
		&ls.locationID, &ls.categoryID, &ls.createdBy, &statusStr, &ls.version,
	)
	if err != nil {
		return lockedStocktake{}, err
	}
	ls.status = Status(statusStr)
	return ls, nil
}

// Start transitions a DRAFT stocktake session to BERJALAN and snapshots expected_count
// of non-written-off assets matching the session's site, optional location subtree, and optional category.
func (s *Store) Start(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (StocktakeDetail, error) {
	if actor == uuid.Nil {
		return StocktakeDetail{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return StocktakeDetail{}, fieldErr("version", "invalid")
	}

	var out StocktakeDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		st, err := lockStocktakeTx(ctx, tx, scope, id, "FOR NO KEY UPDATE OF st")
		if err != nil {
			return err
		}
		if st.version != version {
			return ErrVersionConflict
		}
		if st.status != StatusDraft {
			return ErrInvalidStatus
		}

		expectedCount, err := countExpectedAssetsTx(ctx, tx, st.siteID, st.locationID, st.categoryID)
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.stocktakes
			   SET status = 'BERJALAN',
			       expected_count = $2,
			       started_at = now(),
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, st.id, expectedCount); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stocktake.started",
			EntityType: "stocktake",
			EntityID:   st.id,
			Data: map[string]any{
				"session_no":     st.sessionNo,
				"expected_count": expectedCount,
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, st.id)
		return err
	})
	if err != nil {
		return StocktakeDetail{}, mapPGError(err, "start")
	}
	return out, nil
}

func countExpectedAssetsTx(ctx context.Context, tx db.Tx, siteID uuid.UUID, locationID, categoryID *uuid.UUID) (int, error) {
	args := []any{siteID, assets.StatusWrittenOff}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	var cte string
	where := []string{
		"a.site_id = $1",
		"a.status <> $2",
	}

	if locationID != nil {
		locParam := arg(*locationID)
		cte = `
			WITH RECURSIVE loc_tree AS (
				SELECT l.id, 1 AS depth
				  FROM public.locations l
				 WHERE l.id = ` + locParam + ` AND l.site_id = $1
				UNION ALL
				SELECT c.id, lt.depth + 1
				  FROM public.locations c
				  JOIN loc_tree lt ON c.parent_location_id = lt.id
				 WHERE c.site_id = $1 AND lt.depth < 16
			)`
		where = append(where, "a.location_id IN (SELECT id FROM loc_tree)")
	}
	if categoryID != nil {
		where = append(where, "a.category_id = "+arg(*categoryID))
	}

	var count int
	query := cte + `
		SELECT count(*)
		  FROM public.assets a
		 WHERE ` + strings.Join(where, " AND ")
	if err := tx.QueryRow(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// Cancel transitions a DRAFT or BERJALAN stocktake session to DIBATALKAN.
func (s *Store) Cancel(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (StocktakeDetail, error) {
	if actor == uuid.Nil {
		return StocktakeDetail{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return StocktakeDetail{}, fieldErr("version", "invalid")
	}

	var out StocktakeDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		st, err := lockStocktakeTx(ctx, tx, scope, id, "FOR NO KEY UPDATE OF st")
		if err != nil {
			return err
		}
		if st.version != version {
			return ErrVersionConflict
		}
		if st.status != StatusDraft && st.status != StatusBerjalan {
			return ErrInvalidStatus
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.stocktakes
			   SET status = 'DIBATALKAN',
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, st.id); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stocktake.cancelled",
			EntityType: "stocktake",
			EntityID:   st.id,
			Data: map[string]any{
				"session_no":  st.sessionNo,
				"from_status": string(st.status),
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, st.id)
		return err
	})
	if err != nil {
		return StocktakeDetail{}, mapPGError(err, "cancel")
	}
	return out, nil
}

// RecordCountsBatch idempotently records a batch of field scans (online or offline queue)
// into an active (BERJALAN) stocktake session. It never mutates public.assets (ADR-0012).
func (s *Store) RecordCountsBatch(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, in BatchCountsInput) (BatchCountsResult, error) {
	if actor == uuid.Nil {
		return BatchCountsResult{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return BatchCountsResult{}, err
	}

	res := BatchCountsResult{
		Items: make([]BatchItemResult, 0, len(in.Items)),
	}
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		st, err := lockStocktakeTx(ctx, tx, scope, id, "FOR SHARE OF st")
		if err != nil {
			return err
		}
		if st.status != StatusBerjalan {
			return ErrInvalidStatus
		}

		validLocs := map[uuid.UUID]bool{}
		validConds := map[uuid.UUID]bool{}

		for i, item := range in.Items {
			if item.ObservedLocationID != nil {
				locID := *item.ObservedLocationID
				ok, checked := validLocs[locID]
				if !checked {
					if err := tx.QueryRow(ctx, `
						SELECT EXISTS (
							SELECT 1
							  FROM public.locations
							 WHERE id = $1 AND site_id = $2
						)`, locID, st.siteID).Scan(&ok); err != nil {
						return err
					}
					validLocs[locID] = ok
				}
				if !ok {
					return fieldErr(fmt.Sprintf("items[%d].observed_location_id", i), "not_found")
				}
			}

			if item.ObservedConditionID != nil {
				condID := *item.ObservedConditionID
				ok, checked := validConds[condID]
				if !checked {
					if err := tx.QueryRow(ctx, `
						SELECT EXISTS (
							SELECT 1
							  FROM public.asset_conditions
							 WHERE id = $1
						)`, condID).Scan(&ok); err != nil {
						return err
					}
					validConds[condID] = ok
				}
				if !ok {
					return fieldErr(fmt.Sprintf("items[%d].observed_condition_id", i), "not_found")
				}
			}

			assetID, assetCode, assetName, err := resolveAssetTx(ctx, tx, item.ScannedCode)
			if err != nil {
				return err
			}

			var countID uuid.UUID
			insertErr := tx.QueryRow(ctx, `
				INSERT INTO public.stocktake_counts (
					stocktake_id, idempotency_key, scanned_code, asset_id,
					observed_location_id, observed_condition_id, scan_method,
					scanned_at, counted_by, notes
				) VALUES (
					$1, $2, $3, $4,
					$5, $6, $7,
					$8, $9, $10
				)
				ON CONFLICT (tenant_id, stocktake_id, idempotency_key) DO NOTHING
				RETURNING id`,
				st.id, item.IdempotencyKey, item.ScannedCode, assetID,
				item.ObservedLocationID, item.ObservedConditionID, string(item.ScanMethod),
				item.ScannedAt.UTC(), actor, item.Notes,
			).Scan(&countID)

			switch {
			case insertErr == nil:
				res.AcceptedCount++
				res.Items = append(res.Items, BatchItemResult{
					IdempotencyKey: item.IdempotencyKey,
					CountID:        countID,
					Outcome:        OutcomeAccepted,
					AssetID:        assetID,
					AssetCode:      assetCode,
					AssetName:      assetName,
					Registered:     assetID != nil,
				})
			case errors.Is(insertErr, db.ErrNoRows):
				var (
					existingID        uuid.UUID
					existingAssetID   *uuid.UUID
					existingAssetCode string
					existingAssetName string
				)
				if err := tx.QueryRow(ctx, `
					SELECT sc.id, sc.asset_id, COALESCE(a.asset_code, ''), COALESCE(a.name, '')
					  FROM public.stocktake_counts sc
					  LEFT JOIN public.assets a ON a.id = sc.asset_id
					 WHERE sc.stocktake_id = $1 AND sc.idempotency_key = $2`,
					st.id, item.IdempotencyKey,
				).Scan(&existingID, &existingAssetID, &existingAssetCode, &existingAssetName); err != nil {
					return err
				}
				res.DuplicateCount++
				res.Items = append(res.Items, BatchItemResult{
					IdempotencyKey: item.IdempotencyKey,
					CountID:        existingID,
					Outcome:        OutcomeDuplicate,
					AssetID:        existingAssetID,
					AssetCode:      existingAssetCode,
					AssetName:      existingAssetName,
					Registered:     existingAssetID != nil,
				})
			default:
				return insertErr
			}
		}

		if res.AcceptedCount > 0 {
			if err := audit.Record(ctx, tx, audit.Entry{
				Actor:      actor,
				Action:     "stocktake.counts_synced",
				EntityType: "stocktake",
				EntityID:   st.id,
				Data: map[string]any{
					"session_no":      st.sessionNo,
					"accepted_count":  res.AcceptedCount,
					"duplicate_count": res.DuplicateCount,
				},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return BatchCountsResult{}, mapPGError(err, "record_counts_batch")
	}
	return res, nil
}

func resolveAssetTx(ctx context.Context, tx db.Tx, scannedCode string) (*uuid.UUID, string, string, error) {
	lookupID, lookupCode := ExtractAssetLookup(scannedCode)
	var (
		id   uuid.UUID
		code string
		name string
		err  error
	)
	if lookupID != nil {
		err = tx.QueryRow(ctx, `
			SELECT id, asset_code, name
			  FROM public.assets
			 WHERE id = $1`, *lookupID).Scan(&id, &code, &name)
	} else if lookupCode != "" {
		err = tx.QueryRow(ctx, `
			SELECT id, asset_code, name
			  FROM public.assets
			 WHERE UPPER(asset_code) = UPPER($1)
			 LIMIT 1`, lookupCode).Scan(&id, &code, &name)
	} else {
		return nil, "", "", nil
	}
	if errors.Is(err, db.ErrNoRows) {
		return nil, "", "", nil
	}
	if err != nil {
		return nil, "", "", err
	}
	return &id, code, name, nil
}

// ListCounts returns paginated count items for a stocktake session visible within scope.
func (s *Store) ListCounts(ctx context.Context, scope authz.Scoped, stocktakeID uuid.UUID, filter CountListFilter) (CountListResult, error) {
	if filter.Offset < 0 || filter.Offset > MaxOffset {
		return CountListResult{}, fieldErr("offset", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	res := CountListResult{Items: []CountItem{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		scopeArgs := []any{stocktakeID}
		cond := scope.SQL(func(v any) string {
			scopeArgs = append(scopeArgs, v)
			return fmt.Sprintf("$%d", len(scopeArgs))
		})
		var exists int
		if err := tx.QueryRow(ctx, `
			SELECT 1
			  FROM public.stocktakes st
			 WHERE st.id = $1 AND (`+cond+`)`, scopeArgs...).Scan(&exists); err != nil {
			return err
		}

		args := []any{stocktakeID}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		where := []string{"sc.stocktake_id = $1"}
		if filter.RegisteredOnly != nil {
			if *filter.RegisteredOnly {
				where = append(where, "sc.asset_id IS NOT NULL")
			} else {
				where = append(where, "sc.asset_id IS NULL")
			}
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := arg(pattern)
			where = append(where, fmt.Sprintf(
				`(sc.scanned_code ILIKE %s ESCAPE '\' OR COALESCE(a.asset_code, '') ILIKE %s ESCAPE '\' OR COALESCE(a.name, '') ILIKE %s ESCAPE '\' OR sc.notes ILIKE %s ESCAPE '\')`,
				p, p, p, p,
			))
		}
		whereSQL := " WHERE " + strings.Join(where, " AND ")

		if err := tx.QueryRow(ctx, `
			SELECT count(*)
			  FROM public.stocktake_counts sc
			  LEFT JOIN public.assets a ON a.id = sc.asset_id`+whereSQL, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		listQuery := selectCountItem + whereSQL +
			" ORDER BY sc.scanned_at DESC, sc.id DESC" +
			" LIMIT " + arg(limit) +
			" OFFSET " + arg(filter.Offset)

		rows, err := tx.Query(ctx, listQuery, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			item, err := scanCountItem(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return CountListResult{}, mapPGError(err, "list_counts")
	}
	return res, nil
}
