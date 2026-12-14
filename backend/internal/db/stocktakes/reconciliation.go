package stocktakes

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workrequests"
)

// FindingType classifies a reconciliation discrepancy between expected assets and field counts.
type FindingType string

const (
	FindingMatched       FindingType = "SESUAI"
	FindingMoved         FindingType = "PINDAH_LOKASI"
	FindingMissing       FindingType = "TIDAK_DITEMUKAN"
	FindingUnregistered  FindingType = "TIDAK_TERDAFTAR"
	FindingConditionDiff FindingType = "KONDISI_BERBEDA"
)

// Valid reports whether f is a known reconciliation finding type.
func (f FindingType) Valid() bool {
	switch f {
	case FindingMatched, FindingMoved, FindingMissing, FindingUnregistered, FindingConditionDiff:
		return true
	default:
		return false
	}
}

// ProposedAction is the adjustment to apply to public.assets once a stocktake is approved.
type ProposedAction string

const (
	ActionNone               ProposedAction = "NONE"
	ActionMoveLocation       ProposedAction = "MOVE_LOCATION"
	ActionMarkLost           ProposedAction = "MARK_LOST"
	ActionRegisterAsset      ProposedAction = "REGISTER_ASSET"
	ActionUpdateCondition    ProposedAction = "UPDATE_CONDITION"
	ActionCreateDamageReport ProposedAction = "CREATE_DAMAGE_REPORT"
	ActionIgnore             ProposedAction = "IGNORE"
)

// Valid reports whether a is a known proposed reconciliation action.
func (a ProposedAction) Valid() bool {
	switch a {
	case ActionNone, ActionMoveLocation, ActionMarkLost, ActionRegisterAsset,
		ActionUpdateCondition, ActionCreateDamageReport, ActionIgnore:
		return true
	default:
		return false
	}
}

// AllowedActionsForFinding returns the valid proposed actions for a finding type.
func AllowedActionsForFinding(f FindingType) []ProposedAction {
	switch f {
	case FindingMatched:
		return []ProposedAction{ActionNone}
	case FindingMoved:
		return []ProposedAction{ActionMoveLocation, ActionIgnore}
	case FindingMissing:
		return []ProposedAction{ActionMarkLost, ActionIgnore}
	case FindingUnregistered:
		return []ProposedAction{ActionRegisterAsset, ActionIgnore}
	case FindingConditionDiff:
		return []ProposedAction{ActionUpdateCondition, ActionCreateDamageReport, ActionIgnore}
	default:
		return nil
	}
}

// IsActionAllowed reports whether action is permitted for finding.
func IsActionAllowed(finding FindingType, action ProposedAction) bool {
	return slices.Contains(AllowedActionsForFinding(finding), action)
}

func defaultActionForFinding(f FindingType) ProposedAction {
	switch f {
	case FindingMatched:
		return ActionNone
	case FindingMoved:
		return ActionMoveLocation
	case FindingMissing:
		return ActionMarkLost
	case FindingUnregistered:
		return ActionRegisterAsset
	case FindingConditionDiff:
		return ActionUpdateCondition
	default:
		return ActionIgnore
	}
}

const (
	maxResolutionNotesRunes = 1000
	maxPayloadBytes         = 8192
	maxAssetNameRunes       = 200
)

// ReconciliationItem is one discrepancy row generated when reconciling a stocktake session.
type ReconciliationItem struct {
	ID                    uuid.UUID
	StocktakeID           uuid.UUID
	AssetID               *uuid.UUID
	AssetCode             string
	AssetName             string
	AssetStatus           string
	CountID               *uuid.UUID
	ScannedCode           string
	FindingType           FindingType
	ExpectedLocationID    *uuid.UUID
	ExpectedLocationName  string
	ObservedLocationID    *uuid.UUID
	ObservedLocationName  string
	ExpectedConditionID   *uuid.UUID
	ExpectedConditionCode string
	ExpectedConditionName string
	ObservedConditionID   *uuid.UUID
	ObservedConditionCode string
	ObservedConditionName string
	ProposedAction        ProposedAction
	ProposedPayload       map[string]any
	ResolutionNotes       string
	AppliedAt             *time.Time
	AppliedResult         map[string]any
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// ReconciliationSummary holds finding and actionable counts across one session.
type ReconciliationSummary struct {
	TotalMatched       int
	TotalMoved         int
	TotalMissing       int
	TotalUnregistered  int
	TotalConditionDiff int
	TotalActionable    int
}

// ReconciliationListFilter narrows ListReconciliations.
type ReconciliationListFilter struct {
	FindingType FindingType
	Action      ProposedAction
	Limit       int
	Offset      int
}

// ReconciliationListResult is a paginated list of reconciliation rows plus summary counts.
type ReconciliationListResult struct {
	Items   []ReconciliationItem
	Total   int
	Summary ReconciliationSummary
}

// UpdateReconciliationInput configures the proposed action, notes, and payload on one finding.
type UpdateReconciliationInput struct {
	ProposedAction  ProposedAction
	ResolutionNotes string
	ProposedPayload map[string]any
}

// Validate normalizes and validates UpdateReconciliationInput.
func (in *UpdateReconciliationInput) Validate() error {
	fields := map[string]string{}

	if !in.ProposedAction.Valid() {
		fields["proposed_action"] = "invalid"
	}

	in.ResolutionNotes = strings.TrimSpace(in.ResolutionNotes)
	if utf8.RuneCountInString(in.ResolutionNotes) > maxResolutionNotesRunes {
		fields["resolution_notes"] = "too_long"
	} else if !isValidText(in.ResolutionNotes, true) {
		fields["resolution_notes"] = "invalid_characters"
	}

	if in.ProposedPayload != nil {
		raw, err := json.Marshal(in.ProposedPayload)
		if err != nil {
			fields["proposed_payload"] = "invalid"
		} else if len(raw) > maxPayloadBytes {
			fields["proposed_payload"] = "too_large"
		}

		switch in.ProposedAction {
		case ActionRegisterAsset:
			for _, key := range []string{"category_id", "department_id", "location_id", "condition_id"} {
				if val, ok := in.ProposedPayload[key]; ok && val != nil {
					s, isStr := val.(string)
					if !isStr {
						fields["proposed_payload."+key] = "invalid"
						continue
					}
					s = strings.TrimSpace(s)
					if s == "" {
						continue
					}
					if id, err := uuid.Parse(s); err != nil || id == uuid.Nil {
						fields["proposed_payload."+key] = "invalid"
					}
				}
			}
			if val, ok := in.ProposedPayload["name"]; ok && val != nil {
				s, isStr := val.(string)
				if !isStr {
					fields["proposed_payload.name"] = "invalid"
				} else {
					s = strings.TrimSpace(s)
					if utf8.RuneCountInString(s) > maxAssetNameRunes {
						fields["proposed_payload.name"] = "too_long"
					} else if !isValidText(s, false) {
						fields["proposed_payload.name"] = "invalid_characters"
					}
				}
			}

		case ActionCreateDamageReport:
			if val, ok := in.ProposedPayload["urgency"]; ok && val != nil {
				s, isStr := val.(string)
				if !isStr {
					fields["proposed_payload.urgency"] = "invalid"
				} else if _, ok := normalizeDamageUrgency(s); !ok {
					fields["proposed_payload.urgency"] = "invalid"
				}
			}
			if val, ok := in.ProposedPayload["title"]; ok && val != nil {
				s, isStr := val.(string)
				if !isStr {
					fields["proposed_payload.title"] = "invalid"
				} else {
					s = strings.TrimSpace(s)
					if utf8.RuneCountInString(s) > 200 {
						fields["proposed_payload.title"] = "too_long"
					} else if !isValidText(s, false) {
						fields["proposed_payload.title"] = "invalid_characters"
					}
				}
			}
			if val, ok := in.ProposedPayload["description"]; ok && val != nil {
				s, isStr := val.(string)
				if !isStr {
					fields["proposed_payload.description"] = "invalid"
				} else if utf8.RuneCountInString(strings.TrimSpace(s)) > 4000 {
					fields["proposed_payload.description"] = "too_long"
				} else if !isValidText(s, true) {
					fields["proposed_payload.description"] = "invalid_characters"
				}
			}
		}
	}

	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// normalizeDamageUrgency accepts both Indonesian (RENDAH|NORMAL|TINGGI|KRITIS) and
// work_requests enum values (LOW|MEDIUM|HIGH|CRITICAL), returning the DB urgency value.
func normalizeDamageUrgency(raw string) (workrequests.Urgency, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "NORMAL", "MEDIUM":
		return workrequests.UrgencyMedium, true
	case "RENDAH", "LOW":
		return workrequests.UrgencyLow, true
	case "TINGGI", "HIGH":
		return workrequests.UrgencyHigh, true
	case "KRITIS", "CRITICAL":
		return workrequests.UrgencyCritical, true
	default:
		return "", false
	}
}

const selectReconciliationItem = `
SELECT r.id, r.stocktake_id,
       r.asset_id, COALESCE(a.asset_code, ''), COALESCE(a.name, ''), COALESCE(a.status, ''),
       r.count_id, r.scanned_code, r.finding_type,
       r.expected_location_id, COALESCE(el.name, ''),
       r.observed_location_id, COALESCE(ol.name, ''),
       r.expected_condition_id, COALESCE(ec.code, ''), COALESCE(ec.name, ''),
       r.observed_condition_id, COALESCE(oc.code, ''), COALESCE(oc.name, ''),
       r.proposed_action, r.proposed_payload, r.resolution_notes,
       r.applied_at, r.applied_result,
       r.created_at, r.updated_at
  FROM public.stocktake_reconciliations r
  LEFT JOIN public.assets a ON a.id = r.asset_id
  LEFT JOIN public.locations el ON el.id = r.expected_location_id
  LEFT JOIN public.locations ol ON ol.id = r.observed_location_id
  LEFT JOIN public.asset_conditions ec ON ec.id = r.expected_condition_id
  LEFT JOIN public.asset_conditions oc ON oc.id = r.observed_condition_id`

func scanReconciliationItem(row interface{ Scan(...any) error }) (ReconciliationItem, error) {
	var (
		item          ReconciliationItem
		findingStr    string
		actionStr     string
		payloadRaw    []byte
		appliedResRaw []byte
	)
	err := row.Scan(
		&item.ID, &item.StocktakeID,
		&item.AssetID, &item.AssetCode, &item.AssetName, &item.AssetStatus,
		&item.CountID, &item.ScannedCode, &findingStr,
		&item.ExpectedLocationID, &item.ExpectedLocationName,
		&item.ObservedLocationID, &item.ObservedLocationName,
		&item.ExpectedConditionID, &item.ExpectedConditionCode, &item.ExpectedConditionName,
		&item.ObservedConditionID, &item.ObservedConditionCode, &item.ObservedConditionName,
		&actionStr, &payloadRaw, &item.ResolutionNotes,
		&item.AppliedAt, &appliedResRaw,
		&item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return ReconciliationItem{}, err
	}
	item.FindingType = FindingType(findingStr)
	item.ProposedAction = ProposedAction(actionStr)
	item.ProposedPayload = map[string]any{}
	if len(payloadRaw) > 0 {
		if err := json.Unmarshal(payloadRaw, &item.ProposedPayload); err != nil {
			return ReconciliationItem{}, err
		}
	}
	item.AppliedResult = map[string]any{}
	if len(appliedResRaw) > 0 {
		if err := json.Unmarshal(appliedResRaw, &item.AppliedResult); err != nil {
			return ReconciliationItem{}, err
		}
	}
	return item, nil
}

type expectedAssetRow struct {
	id          uuid.UUID
	assetCode   string
	locationID  uuid.UUID
	conditionID *uuid.UUID
}

type latestCountRow struct {
	countID             uuid.UUID
	assetID             uuid.UUID
	scannedCode         string
	observedLocationID  *uuid.UUID
	observedConditionID *uuid.UUID
	assetLocationID     uuid.UUID
	assetConditionID    *uuid.UUID
}

type unregisteredCountRow struct {
	countID             uuid.UUID
	scannedCode         string
	observedLocationID  *uuid.UUID
	observedConditionID *uuid.UUID
}

type reconciliationInsert struct {
	assetID             *uuid.UUID
	countID             *uuid.UUID
	scannedCode         string
	findingType         FindingType
	expectedLocationID  *uuid.UUID
	observedLocationID  *uuid.UUID
	expectedConditionID *uuid.UUID
	observedConditionID *uuid.UUID
	proposedAction      ProposedAction
}

func loadExpectedAssetsTx(ctx context.Context, tx db.Tx, siteID uuid.UUID, locationID, categoryID *uuid.UUID) ([]expectedAssetRow, error) {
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

	query := cte + `
		SELECT a.id, a.asset_code, a.location_id, a.condition_id
		  FROM public.assets a
		 WHERE ` + strings.Join(where, " AND ") + `
		 ORDER BY a.asset_code ASC, a.id ASC`

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []expectedAssetRow
	for rows.Next() {
		var r expectedAssetRow
		if err := rows.Scan(&r.id, &r.assetCode, &r.locationID, &r.conditionID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Reconcile compares expected assets against recorded counts for a BERJALAN stocktake,
// inserts reconciliation findings into public.stocktake_reconciliations without mutating
// public.assets, and transitions the session to REKONSILIASI.
func (s *Store) Reconcile(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (StocktakeDetail, error) {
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
		if st.status != StatusBerjalan {
			return ErrInvalidStatus
		}

		expected, err := loadExpectedAssetsTx(ctx, tx, st.siteID, st.locationID, st.categoryID)
		if err != nil {
			return err
		}

		// Latest count per registered asset.
		regRows, err := tx.Query(ctx, `
			SELECT DISTINCT ON (sc.asset_id)
			       sc.id, sc.asset_id, sc.scanned_code,
			       sc.observed_location_id, sc.observed_condition_id,
			       a.location_id, a.condition_id
			  FROM public.stocktake_counts sc
			  JOIN public.assets a ON a.id = sc.asset_id
			 WHERE sc.stocktake_id = $1 AND sc.asset_id IS NOT NULL
			 ORDER BY sc.asset_id, sc.scanned_at DESC, sc.id DESC`, st.id)
		if err != nil {
			return err
		}
		countedByAsset := make(map[uuid.UUID]latestCountRow)
		var countedOrder []uuid.UUID
		for regRows.Next() {
			var r latestCountRow
			if err := regRows.Scan(
				&r.countID, &r.assetID, &r.scannedCode,
				&r.observedLocationID, &r.observedConditionID,
				&r.assetLocationID, &r.assetConditionID,
			); err != nil {
				regRows.Close()
				return err
			}
			countedByAsset[r.assetID] = r
			countedOrder = append(countedOrder, r.assetID)
		}
		if err := regRows.Err(); err != nil {
			regRows.Close()
			return err
		}
		regRows.Close()

		// All unregistered counts.
		unregRows, err := tx.Query(ctx, `
			SELECT sc.id, sc.scanned_code, sc.observed_location_id, sc.observed_condition_id
			  FROM public.stocktake_counts sc
			 WHERE sc.stocktake_id = $1 AND sc.asset_id IS NULL
			 ORDER BY sc.scanned_at ASC, sc.id ASC`, st.id)
		if err != nil {
			return err
		}
		var unregistered []unregisteredCountRow
		for unregRows.Next() {
			var r unregisteredCountRow
			if err := unregRows.Scan(&r.countID, &r.scannedCode, &r.observedLocationID, &r.observedConditionID); err != nil {
				unregRows.Close()
				return err
			}
			unregistered = append(unregistered, r)
		}
		if err := unregRows.Err(); err != nil {
			unregRows.Close()
			return err
		}
		unregRows.Close()

		// Clear any prior reconciliation rows (defensive; normally none exist in BERJALAN).
		if _, err := tx.Exec(ctx, `DELETE FROM public.stocktake_reconciliations WHERE stocktake_id = $1`, st.id); err != nil {
			return err
		}

		var (
			toInsert        []reconciliationInsert
			summary         ReconciliationSummary
			processedAssets = make(map[uuid.UUID]struct{}, len(expected))
		)

		appendFinding := func(ins reconciliationInsert) {
			toInsert = append(toInsert, ins)
			switch ins.findingType {
			case FindingMatched:
				summary.TotalMatched++
			case FindingMoved:
				summary.TotalMoved++
			case FindingMissing:
				summary.TotalMissing++
			case FindingUnregistered:
				summary.TotalUnregistered++
			case FindingConditionDiff:
				summary.TotalConditionDiff++
			}
		}

		classifyCounted := func(assetID uuid.UUID, expLoc uuid.UUID, expCond *uuid.UUID, cnt latestCountRow) {
			aid := assetID
			cid := cnt.countID
			eloc := expLoc
			moved := cnt.observedLocationID != nil && *cnt.observedLocationID != expLoc
			condDiff := cnt.observedConditionID != nil && (expCond == nil || *cnt.observedConditionID != *expCond)

			if !moved && !condDiff {
				appendFinding(reconciliationInsert{
					assetID:             &aid,
					countID:             &cid,
					scannedCode:         cnt.scannedCode,
					findingType:         FindingMatched,
					expectedLocationID:  &eloc,
					observedLocationID:  cnt.observedLocationID,
					expectedConditionID: expCond,
					observedConditionID: cnt.observedConditionID,
					proposedAction:      defaultActionForFinding(FindingMatched),
				})
				return
			}
			if moved {
				appendFinding(reconciliationInsert{
					assetID:             &aid,
					countID:             &cid,
					scannedCode:         cnt.scannedCode,
					findingType:         FindingMoved,
					expectedLocationID:  &eloc,
					observedLocationID:  cnt.observedLocationID,
					expectedConditionID: expCond,
					observedConditionID: cnt.observedConditionID,
					proposedAction:      defaultActionForFinding(FindingMoved),
				})
			}
			if condDiff {
				appendFinding(reconciliationInsert{
					assetID:             &aid,
					countID:             &cid,
					scannedCode:         cnt.scannedCode,
					findingType:         FindingConditionDiff,
					expectedLocationID:  &eloc,
					observedLocationID:  cnt.observedLocationID,
					expectedConditionID: expCond,
					observedConditionID: cnt.observedConditionID,
					proposedAction:      defaultActionForFinding(FindingConditionDiff),
				})
			}
		}

		for _, exp := range expected {
			processedAssets[exp.id] = struct{}{}
			cnt, found := countedByAsset[exp.id]
			if !found {
				aid := exp.id
				eloc := exp.locationID
				appendFinding(reconciliationInsert{
					assetID:             &aid,
					findingType:         FindingMissing,
					expectedLocationID:  &eloc,
					expectedConditionID: exp.conditionID,
					proposedAction:      defaultActionForFinding(FindingMissing),
				})
				continue
			}
			classifyCounted(exp.id, exp.locationID, exp.conditionID, cnt)
		}

		// Registered assets scanned in this session that were outside the expected set
		// (e.g., an asset moved in from another location).
		for _, aid := range countedOrder {
			if _, ok := processedAssets[aid]; ok {
				continue
			}
			cnt := countedByAsset[aid]
			classifyCounted(cnt.assetID, cnt.assetLocationID, cnt.assetConditionID, cnt)
		}

		// Unregistered scans.
		for _, u := range unregistered {
			cid := u.countID
			appendFinding(reconciliationInsert{
				countID:             &cid,
				scannedCode:         u.scannedCode,
				findingType:         FindingUnregistered,
				observedLocationID:  u.observedLocationID,
				observedConditionID: u.observedConditionID,
				proposedAction:      defaultActionForFinding(FindingUnregistered),
			})
		}

		for _, ins := range toInsert {
			if _, err := tx.Exec(ctx, `
				INSERT INTO public.stocktake_reconciliations (
					stocktake_id, asset_id, count_id, scanned_code, finding_type,
					expected_location_id, observed_location_id,
					expected_condition_id, observed_condition_id,
					proposed_action
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
				st.id, ins.assetID, ins.countID, ins.scannedCode, string(ins.findingType),
				ins.expectedLocationID, ins.observedLocationID,
				ins.expectedConditionID, ins.observedConditionID,
				string(ins.proposedAction),
			); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.stocktakes
			   SET status = 'REKONSILIASI',
			       reconciliation_started_at = now(),
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, st.id); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stocktake.reconciled",
			EntityType: "stocktake",
			EntityID:   st.id,
			Data: map[string]any{
				"session_no":           st.sessionNo,
				"total_matched":        summary.TotalMatched,
				"total_moved":          summary.TotalMoved,
				"total_missing":        summary.TotalMissing,
				"total_unregistered":   summary.TotalUnregistered,
				"total_condition_diff": summary.TotalConditionDiff,
			},
		}); err != nil {
			return err
		}

		out, err = loadDetailTx(ctx, tx, st.id)
		return err
	})
	if err != nil {
		return StocktakeDetail{}, mapPGError(err, "reconcile")
	}
	return out, nil
}

// ListReconciliations returns paginated reconciliation items and summary counts for a stocktake
// session visible within scope.
func (s *Store) ListReconciliations(ctx context.Context, scope authz.Scoped, stocktakeID uuid.UUID, filter ReconciliationListFilter) (ReconciliationListResult, error) {
	if filter.FindingType != "" && !filter.FindingType.Valid() {
		return ReconciliationListResult{}, fieldErr("finding_type", "invalid")
	}
	if filter.Action != "" && !filter.Action.Valid() {
		return ReconciliationListResult{}, fieldErr("action", "invalid")
	}
	if filter.Offset < 0 || filter.Offset > MaxOffset {
		return ReconciliationListResult{}, fieldErr("offset", "invalid")
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultListLimit
	}
	if limit > MaxListLimit {
		limit = MaxListLimit
	}

	res := ReconciliationListResult{Items: []ReconciliationItem{}}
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

		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (WHERE finding_type = 'SESUAI'),
			       COUNT(*) FILTER (WHERE finding_type = 'PINDAH_LOKASI'),
			       COUNT(*) FILTER (WHERE finding_type = 'TIDAK_DITEMUKAN'),
			       COUNT(*) FILTER (WHERE finding_type = 'TIDAK_TERDAFTAR'),
			       COUNT(*) FILTER (WHERE finding_type = 'KONDISI_BERBEDA'),
			       COUNT(*) FILTER (WHERE proposed_action NOT IN ('NONE', 'IGNORE'))
			  FROM public.stocktake_reconciliations
			 WHERE stocktake_id = $1`, stocktakeID).Scan(
			&res.Summary.TotalMatched,
			&res.Summary.TotalMoved,
			&res.Summary.TotalMissing,
			&res.Summary.TotalUnregistered,
			&res.Summary.TotalConditionDiff,
			&res.Summary.TotalActionable,
		); err != nil {
			return err
		}

		args := []any{stocktakeID}
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}
		where := []string{"r.stocktake_id = $1"}
		if filter.FindingType != "" {
			where = append(where, "r.finding_type = "+arg(string(filter.FindingType)))
		}
		if filter.Action != "" {
			where = append(where, "r.proposed_action = "+arg(string(filter.Action)))
		}
		whereSQL := " WHERE " + strings.Join(where, " AND ")

		if err := tx.QueryRow(ctx, `
			SELECT count(*)
			  FROM public.stocktake_reconciliations r`+whereSQL, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		listQuery := selectReconciliationItem + whereSQL +
			" ORDER BY r.finding_type ASC, r.id ASC" +
			" LIMIT " + arg(limit) +
			" OFFSET " + arg(filter.Offset)

		rows, err := tx.Query(ctx, listQuery, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			item, err := scanReconciliationItem(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return ReconciliationListResult{}, mapPGError(err, "list_reconciliations")
	}
	return res, nil
}

// UpdateReconciliation updates the proposed action, resolution notes, and proposed payload
// on one reconciliation row while the stocktake session is in REKONSILIASI status.
func (s *Store) UpdateReconciliation(ctx context.Context, scope authz.Scoped, actor, stocktakeID, recID uuid.UUID, in UpdateReconciliationInput) (ReconciliationItem, error) {
	if actor == uuid.Nil {
		return ReconciliationItem{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return ReconciliationItem{}, err
	}

	payload := in.ProposedPayload
	if payload == nil {
		payload = map[string]any{}
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return ReconciliationItem{}, fieldErr("proposed_payload", "invalid")
	}

	var out ReconciliationItem
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		st, err := lockStocktakeTx(ctx, tx, scope, stocktakeID, "FOR SHARE OF st")
		if err != nil {
			return err
		}
		if st.status != StatusRekonsiliasi {
			return ErrInvalidStatus
		}

		var findingStr string
		if err := tx.QueryRow(ctx, `
			SELECT finding_type
			  FROM public.stocktake_reconciliations
			 WHERE id = $1 AND stocktake_id = $2
			   FOR NO KEY UPDATE`, recID, st.id).Scan(&findingStr); err != nil {
			return err
		}

		finding := FindingType(findingStr)
		if !IsActionAllowed(finding, in.ProposedAction) {
			return fieldErr("proposed_action", "not_allowed")
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.stocktake_reconciliations
			   SET proposed_action = $3,
			       proposed_payload = $4::jsonb,
			       resolution_notes = $5,
			       updated_at = now()
			 WHERE id = $1 AND stocktake_id = $2`,
			recID, st.id, string(in.ProposedAction), string(payloadJSON), in.ResolutionNotes,
		); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stocktake.reconciliation_updated",
			EntityType: "stocktake",
			EntityID:   st.id,
			Data: map[string]any{
				"session_no":        st.sessionNo,
				"reconciliation_id": recID.String(),
				"finding_type":      string(finding),
				"proposed_action":   string(in.ProposedAction),
			},
		}); err != nil {
			return err
		}

		out, err = scanReconciliationItem(tx.QueryRow(ctx, selectReconciliationItem+` WHERE r.id = $1`, recID))
		return err
	})
	if err != nil {
		return ReconciliationItem{}, mapPGError(err, "update_reconciliation")
	}
	return out, nil
}

type registerAssetSpec struct {
	name         string
	categoryID   uuid.UUID
	departmentID uuid.UUID
	locationID   uuid.UUID
	conditionID  *uuid.UUID
}

func parsePayloadString(m map[string]any, key string) (string, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(s), true
}

func parsePayloadUUID(m map[string]any, key string) (*uuid.UUID, bool) {
	s, ok := parsePayloadString(m, key)
	if !ok || s == "" {
		return nil, false
	}
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		return nil, false
	}
	return &id, true
}

func normalizeAssetName(raw string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
}

func resolveRegisterAssetSpec(payload map[string]any, observedLocID, sessionLocID, observedCondID *uuid.UUID) (registerAssetSpec, map[string]string) {
	fields := map[string]string{}
	var spec registerAssetSpec

	rawName, _ := parsePayloadString(payload, "name")
	spec.name = normalizeAssetName(rawName)
	if spec.name == "" {
		fields["name"] = "required"
	} else if utf8.RuneCountInString(spec.name) > maxAssetNameRunes {
		fields["name"] = "too_long"
	} else if !isValidText(spec.name, false) {
		fields["name"] = "invalid_characters"
	}

	if catID, ok := parsePayloadUUID(payload, "category_id"); ok {
		spec.categoryID = *catID
	} else {
		fields["category_id"] = "required"
	}

	if deptID, ok := parsePayloadUUID(payload, "department_id"); ok {
		spec.departmentID = *deptID
	} else {
		fields["department_id"] = "required"
	}

	switch {
	case func() bool {
		if locID, ok := parsePayloadUUID(payload, "location_id"); ok {
			spec.locationID = *locID
			return true
		}
		return false
	}():
	case observedLocID != nil && *observedLocID != uuid.Nil:
		spec.locationID = *observedLocID
	case sessionLocID != nil && *sessionLocID != uuid.Nil:
		spec.locationID = *sessionLocID
	default:
		fields["location_id"] = "required"
	}

	if condID, ok := parsePayloadUUID(payload, "condition_id"); ok {
		spec.conditionID = condID
	} else if observedCondID != nil && *observedCondID != uuid.Nil {
		c := *observedCondID
		spec.conditionID = &c
	}

	return spec, fields
}

// SubmitApproval validates actionable reconciliation items and submits a REKONSILIASI
// stocktake session to the approval engine under STOCKTAKE_ADJUSTMENT.
// If the approval engine immediately auto-approves the request, adjustments are applied
// atomically in the same transaction.
func (s *Store) SubmitApproval(ctx context.Context, scope authz.Scoped, actor, id uuid.UUID, version int32) (StocktakeDetail, error) {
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
		if st.status != StatusRekonsiliasi {
			return ErrInvalidStatus
		}
		if s.approvals == nil {
			return ErrNoApprovalRule
		}

		// Validate all REGISTER_ASSET rows before entering the approval engine.
		rows, err := tx.Query(ctx, `
			SELECT id, observed_location_id, observed_condition_id, proposed_payload
			  FROM public.stocktake_reconciliations
			 WHERE stocktake_id = $1 AND proposed_action = 'REGISTER_ASSET'
			 ORDER BY id ASC`, st.id)
		if err != nil {
			return err
		}
		type regCheck struct {
			id             uuid.UUID
			observedLocID  *uuid.UUID
			observedCondID *uuid.UUID
			payload        map[string]any
		}
		var regItems []regCheck
		for rows.Next() {
			var (
				rc         regCheck
				payloadRaw []byte
			)
			if err := rows.Scan(&rc.id, &rc.observedLocID, &rc.observedCondID, &payloadRaw); err != nil {
				rows.Close()
				return err
			}
			rc.payload = map[string]any{}
			if len(payloadRaw) > 0 {
				if err := json.Unmarshal(payloadRaw, &rc.payload); err != nil {
					rows.Close()
					return err
				}
			}
			regItems = append(regItems, rc)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		valFields := map[string]string{}
		for _, rc := range regItems {
			spec, itemFields := resolveRegisterAssetSpec(rc.payload, rc.observedLocID, st.locationID, rc.observedCondID)
			prefix := "reconciliations." + rc.id.String() + "."
			for k, v := range itemFields {
				valFields[prefix+k] = v
			}
			if len(itemFields) > 0 {
				continue
			}

			var catOK bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.asset_categories WHERE id = $1)`, spec.categoryID).Scan(&catOK); err != nil {
				return err
			}
			if !catOK {
				valFields[prefix+"category_id"] = "not_found"
			}

			var deptOK bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.departments WHERE id = $1 AND company_id = $2)`, spec.departmentID, st.companyID).Scan(&deptOK); err != nil {
				return err
			}
			if !deptOK {
				valFields[prefix+"department_id"] = "not_found"
			}

			var locOK bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.locations WHERE id = $1 AND site_id = $2)`, spec.locationID, st.siteID).Scan(&locOK); err != nil {
				return err
			}
			if !locOK {
				valFields[prefix+"location_id"] = "not_found"
			}

			if spec.conditionID != nil {
				var condOK bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM public.asset_conditions WHERE id = $1)`, *spec.conditionID).Scan(&condOK); err != nil {
					return err
				}
				if !condOK {
					valFields[prefix+"condition_id"] = "not_found"
				}
			}
		}
		if len(valFields) > 0 {
			return &ValidationError{Fields: valFields}
		}

		ownerID := st.createdBy
		req, err := s.approvals.SubmitTx(ctx, tx, approvals.SubmitInput{
			DocumentContext: approvals.DocumentContext{
				DocumentType:    approvals.DocStocktakeAdjustment,
				DocumentID:      st.id,
				DocumentRef:     st.sessionNo,
				CompanyID:       st.companyID,
				SiteID:          st.siteID,
				CategoryID:      st.categoryID,
				RequesterUserID: actor,
				DocumentOwnerID: &ownerID,
			},
		})
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.stocktakes
			   SET status = 'MENUNGGU_APPROVAL',
			       current_approval_request_id = $2,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, st.id, req.ID); err != nil {
			return err
		}

		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stocktake.submitted_for_approval",
			EntityType: "stocktake",
			EntityID:   st.id,
			Data: map[string]any{
				"session_no":          st.sessionNo,
				"approval_request_id": req.ID.String(),
			},
		}); err != nil {
			return err
		}

		if req.Status == approvals.StatusApproved {
			if err := s.applyApprovedTx(ctx, tx, st.id, st.sessionNo, st.companyID, st.siteID, st.locationID, req.ID, actor); err != nil {
				return err
			}
		}

		out, err = loadDetailTx(ctx, tx, st.id)
		return err
	})
	if err != nil {
		return StocktakeDetail{}, mapPGError(err, "submit_approval")
	}
	return out, nil
}

// OnApprovalDecision is the transactional hook invoked by the approval engine when
// a STOCKTAKE_ADJUSTMENT approval request reaches APPROVED, REJECTED, or CANCELLED.
func (s *Store) OnApprovalDecision(ctx context.Context, tx db.Tx, req approvals.Request, actor uuid.UUID, _ string) error {
	var (
		sessionNo    string
		companyID    uuid.UUID
		siteID       uuid.UUID
		locationID   *uuid.UUID
		statusStr    string
		currentReqID *uuid.UUID
	)
	err := tx.QueryRow(ctx, `
		SELECT session_no, company_id, site_id, location_id, status, current_approval_request_id
		  FROM public.stocktakes
		 WHERE id = $1
		   FOR NO KEY UPDATE`, req.DocumentID).Scan(
		&sessionNo, &companyID, &siteID, &locationID, &statusStr, &currentReqID,
	)
	if errors.Is(err, db.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	if Status(statusStr) != StatusMenungguApproval {
		return nil
	}
	if currentReqID == nil || *currentReqID != req.ID {
		return nil
	}

	switch req.Status {
	case approvals.StatusApproved:
		return s.applyApprovedTx(ctx, tx, req.DocumentID, sessionNo, companyID, siteID, locationID, req.ID, actor)

	case approvals.StatusRejected:
		if _, err := tx.Exec(ctx, `
			UPDATE public.stocktakes
			   SET status = 'REKONSILIASI',
			       current_approval_request_id = NULL,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stocktake.rejected",
			EntityType: "stocktake",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"session_no":          sessionNo,
				"approval_request_id": req.ID.String(),
			},
		})

	case approvals.StatusCancelled:
		if _, err := tx.Exec(ctx, `
			UPDATE public.stocktakes
			   SET status = 'REKONSILIASI',
			       current_approval_request_id = NULL,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1`, req.DocumentID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "stocktake.approval_cancelled",
			EntityType: "stocktake",
			EntityID:   req.DocumentID,
			Data: map[string]any{
				"session_no":          sessionNo,
				"approval_request_id": req.ID.String(),
			},
		})

	default:
		return nil
	}
}

type actionableRecRow struct {
	id                  uuid.UUID
	assetID             *uuid.UUID
	scannedCode         string
	findingType         FindingType
	observedLocationID  *uuid.UUID
	observedConditionID *uuid.UUID
	proposedAction      ProposedAction
	proposedPayload     map[string]any
	resolutionNotes     string
}

func (s *Store) applyApprovedTx(
	ctx context.Context,
	tx db.Tx,
	stocktakeID uuid.UUID,
	sessionNo string,
	companyID uuid.UUID,
	siteID uuid.UUID,
	sessionLocationID *uuid.UUID,
	approvalRequestID uuid.UUID,
	actor uuid.UUID,
) error {
	rows, err := tx.Query(ctx, `
		SELECT id, asset_id, scanned_code, finding_type,
		       observed_location_id, observed_condition_id,
		       proposed_action, proposed_payload, resolution_notes
		  FROM public.stocktake_reconciliations
		 WHERE stocktake_id = $1
		 ORDER BY id ASC
		   FOR NO KEY UPDATE`, stocktakeID)
	if err != nil {
		return err
	}
	var items []actionableRecRow
	for rows.Next() {
		var (
			r          actionableRecRow
			findingStr string
			actionStr  string
			payloadRaw []byte
		)
		if err := rows.Scan(
			&r.id, &r.assetID, &r.scannedCode, &findingStr,
			&r.observedLocationID, &r.observedConditionID,
			&actionStr, &payloadRaw, &r.resolutionNotes,
		); err != nil {
			rows.Close()
			return err
		}
		r.findingType = FindingType(findingStr)
		r.proposedAction = ProposedAction(actionStr)
		r.proposedPayload = map[string]any{}
		if len(payloadRaw) > 0 {
			if err := json.Unmarshal(payloadRaw, &r.proposedPayload); err != nil {
				rows.Close()
				return err
			}
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	appliedCount := 0
	for _, item := range items {
		var appliedResult map[string]any

		switch item.proposedAction {
		case ActionNone, ActionIgnore:
			continue

		case ActionMoveLocation:
			if item.assetID == nil {
				continue
			}
			targetLocID := item.observedLocationID
			if pLoc, ok := parsePayloadUUID(item.proposedPayload, "location_id"); ok {
				targetLocID = pLoc
			}
			if targetLocID == nil {
				continue
			}
			var prevLocID uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT location_id
				  FROM public.assets
				 WHERE id = $1
				   FOR NO KEY UPDATE`, *item.assetID).Scan(&prevLocID); err != nil {
				return err
			}
			var locCompanyID, locSiteID uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT company_id, site_id
				  FROM public.locations
				 WHERE id = $1`, *targetLocID).Scan(&locCompanyID, &locSiteID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.assets
				   SET company_id = $2,
				       site_id = $3,
				       location_id = $4,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, *item.assetID, locCompanyID, locSiteID, *targetLocID); err != nil {
				return err
			}
			if err := insertAssetEventTx(ctx, tx, *item.assetID, assets.EventMoved, actor, map[string]any{
				"from_location_id": prevLocID.String(),
				"to_location_id":   targetLocID.String(),
				"stocktake_id":     stocktakeID.String(),
				"session_no":       sessionNo,
			}); err != nil {
				return err
			}
			appliedResult = map[string]any{
				"action":           string(ActionMoveLocation),
				"asset_id":         item.assetID.String(),
				"from_location_id": prevLocID.String(),
				"to_location_id":   targetLocID.String(),
			}

		case ActionMarkLost:
			if item.assetID == nil {
				continue
			}
			var prevStatus string
			if err := tx.QueryRow(ctx, `
				SELECT status
				  FROM public.assets
				 WHERE id = $1
				   FOR NO KEY UPDATE`, *item.assetID).Scan(&prevStatus); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.assets
				   SET status = 'HILANG',
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, *item.assetID); err != nil {
				return err
			}
			if err := insertAssetEventTx(ctx, tx, *item.assetID, assets.EventStatusChanged, actor, map[string]any{
				"from":         prevStatus,
				"to":           assets.StatusLost,
				"stocktake_id": stocktakeID.String(),
				"session_no":   sessionNo,
			}); err != nil {
				return err
			}
			appliedResult = map[string]any{
				"action":      string(ActionMarkLost),
				"asset_id":    item.assetID.String(),
				"from_status": prevStatus,
				"to_status":   assets.StatusLost,
			}

		case ActionUpdateCondition:
			if item.assetID == nil {
				continue
			}
			targetCondID := item.observedConditionID
			if pCond, ok := parsePayloadUUID(item.proposedPayload, "condition_id"); ok {
				targetCondID = pCond
			}
			if targetCondID == nil {
				continue
			}
			var prevCondID *uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT condition_id
				  FROM public.assets
				 WHERE id = $1
				   FOR NO KEY UPDATE`, *item.assetID).Scan(&prevCondID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.assets
				   SET condition_id = $2,
				       version = version + 1,
				       updated_at = now()
				 WHERE id = $1`, *item.assetID, *targetCondID); err != nil {
				return err
			}
			evData := map[string]any{
				"to_condition_id": targetCondID.String(),
				"stocktake_id":    stocktakeID.String(),
				"session_no":      sessionNo,
			}
			if prevCondID != nil {
				evData["from_condition_id"] = prevCondID.String()
			}
			if err := insertAssetEventTx(ctx, tx, *item.assetID, assets.EventConditionChanged, actor, evData); err != nil {
				return err
			}
			appliedResult = map[string]any{
				"action":       string(ActionUpdateCondition),
				"asset_id":     item.assetID.String(),
				"condition_id": targetCondID.String(),
			}

		case ActionCreateDamageReport:
			if item.assetID == nil {
				continue
			}
			var (
				assetCode    string
				assetCompany uuid.UUID
				assetSite    uuid.UUID
				assetDept    *uuid.UUID
				prevCondID   *uuid.UUID
			)
			if err := tx.QueryRow(ctx, `
				SELECT asset_code, company_id, site_id, department_id, condition_id
				  FROM public.assets
				 WHERE id = $1
				   FOR NO KEY UPDATE`, *item.assetID).Scan(
				&assetCode, &assetCompany, &assetSite, &assetDept, &prevCondID,
			); err != nil {
				return err
			}

			// Also update asset condition if an observed condition was recorded.
			targetCondID := item.observedConditionID
			if pCond, ok := parsePayloadUUID(item.proposedPayload, "condition_id"); ok {
				targetCondID = pCond
			}
			if targetCondID != nil && (prevCondID == nil || *prevCondID != *targetCondID) {
				if _, err := tx.Exec(ctx, `
					UPDATE public.assets
					   SET condition_id = $2,
					       version = version + 1,
					       updated_at = now()
					 WHERE id = $1`, *item.assetID, *targetCondID); err != nil {
					return err
				}
				evData := map[string]any{
					"to_condition_id": targetCondID.String(),
					"stocktake_id":    stocktakeID.String(),
					"session_no":      sessionNo,
				}
				if prevCondID != nil {
					evData["from_condition_id"] = prevCondID.String()
				}
				if err := insertAssetEventTx(ctx, tx, *item.assetID, assets.EventConditionChanged, actor, evData); err != nil {
					return err
				}
			}

			requestNo, err := generateWorkRequestNo(time.Now())
			if err != nil {
				return err
			}
			title, _ := parsePayloadString(item.proposedPayload, "title")
			if title == "" {
				title = fmt.Sprintf("Temuan kondisi stock opname %s (%s)", sessionNo, assetCode)
			}
			if utf8.RuneCountInString(title) > 200 {
				title = string([]rune(title)[:200])
			}
			desc, _ := parsePayloadString(item.proposedPayload, "description")
			if desc == "" {
				desc = item.resolutionNotes
			}
			urgencyRaw, _ := parsePayloadString(item.proposedPayload, "urgency")
			urgency, ok := normalizeDamageUrgency(urgencyRaw)
			if !ok {
				urgency = workrequests.UrgencyMedium
			}

			var workRequestID uuid.UUID
			if err := tx.QueryRow(ctx, `
				INSERT INTO public.work_requests (
					request_no, asset_id, company_id, site_id, department_id,
					title, description, urgency, reported_by
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
				RETURNING id`,
				requestNo, *item.assetID, assetCompany, assetSite, assetDept,
				title, desc, string(urgency), actor,
			).Scan(&workRequestID); err != nil {
				return err
			}

			if err := insertAssetEventTx(ctx, tx, *item.assetID, workrequests.EventDamageReported, actor, map[string]any{
				"work_request_id": workRequestID.String(),
				"request_no":      requestNo,
				"urgency":         string(urgency),
				"stocktake_id":    stocktakeID.String(),
				"session_no":      sessionNo,
			}); err != nil {
				return err
			}

			appliedResult = map[string]any{
				"action":          string(ActionCreateDamageReport),
				"asset_id":        item.assetID.String(),
				"work_request_id": workRequestID.String(),
				"request_no":      requestNo,
			}

		case ActionRegisterAsset:
			spec, itemFields := resolveRegisterAssetSpec(item.proposedPayload, item.observedLocationID, sessionLocationID, item.observedConditionID)
			if len(itemFields) > 0 {
				return &ValidationError{Fields: itemFields}
			}

			var siteCode, categoryCode string
			if err := tx.QueryRow(ctx, `SELECT code FROM public.sites WHERE id = $1`, siteID).Scan(&siteCode); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT code FROM public.asset_categories WHERE id = $1`, spec.categoryID).Scan(&categoryCode); err != nil {
				return err
			}

			assetCode, err := tenantconfig.NextAssetCode(ctx, tx, siteCode, categoryCode)
			if err != nil {
				return err
			}

			var newAssetID uuid.UUID
			if err := tx.QueryRow(ctx, `
				INSERT INTO public.assets (
					asset_code, name, category_id, company_id, site_id,
					location_id, department_id, status, condition_id
				) VALUES ($1, $2, $3, $4, $5, $6, $7, 'AKTIF', $8)
				RETURNING id`,
				assetCode, spec.name, spec.categoryID, companyID, siteID,
				spec.locationID, spec.departmentID, spec.conditionID,
			).Scan(&newAssetID); err != nil {
				return err
			}

			if err := insertAssetEventTx(ctx, tx, newAssetID, assets.EventCreated, actor, map[string]any{
				"asset_code":   assetCode,
				"scanned_code": item.scannedCode,
				"stocktake_id": stocktakeID.String(),
				"session_no":   sessionNo,
			}); err != nil {
				return err
			}

			appliedResult = map[string]any{
				"action":     string(ActionRegisterAsset),
				"asset_id":   newAssetID.String(),
				"asset_code": assetCode,
			}
		}

		if appliedResult != nil {
			resJSON, err := json.Marshal(appliedResult)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.stocktake_reconciliations
				   SET applied_at = now(),
				       applied_result = $2::jsonb,
				       updated_at = now()
				 WHERE id = $1`, item.id, string(resJSON)); err != nil {
				return err
			}
			appliedCount++
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE public.stocktakes
		   SET status = 'SELESAI',
		       completed_at = now(),
		       version = version + 1,
		       updated_at = now()
		 WHERE id = $1`, stocktakeID); err != nil {
		return err
	}

	return audit.Record(ctx, tx, audit.Entry{
		Actor:      actor,
		Action:     "stocktake.approved_applied",
		EntityType: "stocktake",
		EntityID:   stocktakeID,
		Data: map[string]any{
			"session_no":          sessionNo,
			"approval_request_id": approvalRequestID.String(),
			"applied_count":       appliedCount,
		},
	})
}

func generateWorkRequestNo(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("WR-%s-%X", now.UTC().Format("20060102"), b), nil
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
