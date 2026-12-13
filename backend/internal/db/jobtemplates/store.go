// Package jobtemplates stores reusable maintenance and repair job templates
// (checklist tasks, estimated parts, tools, and duration) for a tenant (issue #26).
//
// Job templates are tenant-level reference data: reads take no authz.Scoped,
// and writes require tenant-level management permission checked at the HTTP layer.
package jobtemplates

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
)

const lockTimeout = "5s"

var ilikeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Store reads and writes job templates and their checklist, part, and tool items.
type Store struct {
	db *db.DB
}

// NewStore creates a jobtemplates Store.
func NewStore(database *db.DB) *Store {
	return &Store{db: database}
}

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

const selectTemplate = `
SELECT jt.id, jt.code, jt.name, jt.description,
       jt.category_id, COALESCE(c.code, ''), COALESCE(c.name, ''),
       jt.wo_type, jt.default_priority, jt.estimated_duration_minutes,
       jt.is_active, jt.version,
       jt.created_by, COALESCE(u.display_name, ''),
       (SELECT count(*) FROM public.job_template_tasks t WHERE t.tenant_id = jt.tenant_id AND t.template_id = jt.id),
       (SELECT count(*) FROM public.job_template_parts p WHERE p.tenant_id = jt.tenant_id AND p.template_id = jt.id),
       (SELECT count(*) FROM public.job_template_tools tl WHERE tl.tenant_id = jt.tenant_id AND tl.template_id = jt.id),
       jt.created_at, jt.updated_at
  FROM public.job_templates jt
  JOIN public.users u ON u.id = jt.created_by
  LEFT JOIN public.asset_categories c ON c.tenant_id = jt.tenant_id AND c.id = jt.category_id`

func scanTemplate(row interface{ Scan(...any) error }) (Template, error) {
	var (
		t               Template
		woType          string
		defaultPriority string
	)
	err := row.Scan(
		&t.ID, &t.Code, &t.Name, &t.Description,
		&t.CategoryID, &t.CategoryCode, &t.CategoryName,
		&woType, &defaultPriority, &t.EstimatedDurationMinutes,
		&t.IsActive, &t.Version,
		&t.CreatedBy, &t.CreatedByName,
		&t.TaskCount, &t.PartCount, &t.ToolCount,
		&t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return Template{}, err
	}
	t.WOType = WOType(woType)
	t.DefaultPriority = Priority(defaultPriority)
	return t, nil
}

// ListTemplates returns paginated job templates for the current tenant.
func (s *Store) ListTemplates(ctx context.Context, filter ListFilter) (ListResult, error) {
	if filter.WOType != "" && !filter.WOType.Valid() {
		return ListResult{}, fieldErr("wo_type", "invalid")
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

	res := ListResult{Items: []Template{}}
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var args []any
		arg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args))
		}

		var where []string
		if filter.CategoryID != uuid.Nil {
			where = append(where, "jt.category_id = "+arg(filter.CategoryID))
		}
		if filter.WOType != "" {
			where = append(where, "jt.wo_type = "+arg(string(filter.WOType)))
		}
		if filter.ActiveOnly != nil {
			where = append(where, "jt.is_active = "+arg(*filter.ActiveOnly))
		}
		if q := strings.TrimSpace(filter.Query); q != "" {
			pattern := "%" + ilikeEscaper.Replace(q) + "%"
			p := arg(pattern)
			where = append(where, fmt.Sprintf(
				`(jt.code ILIKE %s ESCAPE '\' OR jt.name ILIKE %s ESCAPE '\' OR jt.description ILIKE %s ESCAPE '\')`,
				p, p, p,
			))
		}

		whereSQL := ""
		if len(where) > 0 {
			whereSQL = " WHERE " + strings.Join(where, " AND ")
		}

		countQuery := `SELECT count(*) FROM public.job_templates jt` + whereSQL
		if err := tx.QueryRow(ctx, countQuery, args...).Scan(&res.Total); err != nil {
			return err
		}
		if res.Total == 0 {
			return nil
		}

		listQuery := selectTemplate + whereSQL +
			" ORDER BY jt.is_active DESC, jt.name ASC, jt.id ASC" +
			" LIMIT " + arg(limit) +
			" OFFSET " + arg(filter.Offset)

		rows, err := tx.Query(ctx, listQuery, args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			t, err := scanTemplate(rows)
			if err != nil {
				return err
			}
			res.Items = append(res.Items, t)
		}
		return rows.Err()
	})
	if err != nil {
		return ListResult{}, mapPGError(err, "list")
	}
	return res, nil
}

// GetTemplate returns one job template with its checklist tasks, parts, and tools.
func (s *Store) GetTemplate(ctx context.Context, id uuid.UUID) (TemplateDetail, error) {
	var out TemplateDetail
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		out, err = loadDetailTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return TemplateDetail{}, mapPGError(err, "get")
	}
	return out, nil
}

// CreateTemplate inserts a new job template and its tasks, parts, and tools.
func (s *Store) CreateTemplate(ctx context.Context, actor uuid.UUID, in CreateInput) (TemplateDetail, error) {
	if actor == uuid.Nil {
		return TemplateDetail{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return TemplateDetail{}, err
	}

	isActive := true
	if in.IsActive != nil {
		isActive = *in.IsActive
	}

	var out TemplateDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if in.CategoryID != nil {
			if err := lockActiveCategoryTx(ctx, tx, *in.CategoryID); err != nil {
				return err
			}
		}

		var id uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.job_templates (
				code, name, description, category_id, wo_type, default_priority,
				estimated_duration_minutes, is_active, created_by
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id`,
			in.Code, in.Name, in.Description, in.CategoryID, string(in.WOType), string(in.DefaultPriority),
			in.EstimatedDurationMinutes, isActive, actor,
		).Scan(&id); err != nil {
			return err
		}

		if err := insertItemsTx(ctx, tx, id, in.Tasks, in.Parts, in.Tools); err != nil {
			return err
		}

		auditData := map[string]any{
			"code":             in.Code,
			"name":             in.Name,
			"wo_type":          string(in.WOType),
			"default_priority": string(in.DefaultPriority),
			"is_active":        isActive,
			"task_count":       len(in.Tasks),
			"part_count":       len(in.Parts),
			"tool_count":       len(in.Tools),
		}
		if in.CategoryID != nil {
			auditData["category_id"] = in.CategoryID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "job_template.created",
			EntityType: "job_template",
			EntityID:   id,
			Data:       auditData,
		}); err != nil {
			return err
		}

		var err error
		out, err = loadDetailTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return TemplateDetail{}, mapPGError(err, "create")
	}
	return out, nil
}

// UpdateTemplate updates a job template header and replaces its tasks, parts, and tools
// if the record is still at in.Version.
func (s *Store) UpdateTemplate(ctx context.Context, actor uuid.UUID, id uuid.UUID, in UpdateInput) (TemplateDetail, error) {
	if actor == uuid.Nil {
		return TemplateDetail{}, fieldErr("actor", "required")
	}
	if err := in.Validate(); err != nil {
		return TemplateDetail{}, err
	}

	var out TemplateDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var curVersion int32
		if err := tx.QueryRow(ctx, `
			SELECT version
			  FROM public.job_templates
			 WHERE id = $1`, id).Scan(&curVersion); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if curVersion != in.Version {
			return ErrVersionConflict
		}

		if in.CategoryID != nil {
			if err := lockActiveCategoryTx(ctx, tx, *in.CategoryID); err != nil {
				return err
			}
		}

		if err := tx.QueryRow(ctx, `
			SELECT version
			  FROM public.job_templates
			 WHERE id = $1
			   FOR NO KEY UPDATE`, id).Scan(&curVersion); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if curVersion != in.Version {
			return ErrVersionConflict
		}

		var newVersion int32
		if err := tx.QueryRow(ctx, `
			UPDATE public.job_templates
			   SET code = $2,
			       name = $3,
			       description = $4,
			       category_id = $5,
			       wo_type = $6,
			       default_priority = $7,
			       estimated_duration_minutes = $8,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1
			RETURNING version`,
			id, in.Code, in.Name, in.Description, in.CategoryID,
			string(in.WOType), string(in.DefaultPriority), in.EstimatedDurationMinutes,
		).Scan(&newVersion); err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `DELETE FROM public.job_template_tasks WHERE template_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM public.job_template_parts WHERE template_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM public.job_template_tools WHERE template_id = $1`, id); err != nil {
			return err
		}

		if err := insertItemsTx(ctx, tx, id, in.Tasks, in.Parts, in.Tools); err != nil {
			return err
		}

		auditData := map[string]any{
			"code":             in.Code,
			"name":             in.Name,
			"wo_type":          string(in.WOType),
			"default_priority": string(in.DefaultPriority),
			"version":          newVersion,
			"task_count":       len(in.Tasks),
			"part_count":       len(in.Parts),
			"tool_count":       len(in.Tools),
		}
		if in.CategoryID != nil {
			auditData["category_id"] = in.CategoryID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "job_template.updated",
			EntityType: "job_template",
			EntityID:   id,
			Data:       auditData,
		}); err != nil {
			return err
		}

		var err error
		out, err = loadDetailTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return TemplateDetail{}, mapPGError(err, "update")
	}
	return out, nil
}

// SetActive activates or deactivates a job template using optimistic locking on version.
func (s *Store) SetActive(ctx context.Context, actor uuid.UUID, id uuid.UUID, version int32, active bool) (TemplateDetail, error) {
	if actor == uuid.Nil {
		return TemplateDetail{}, fieldErr("actor", "required")
	}
	if version < 1 {
		return TemplateDetail{}, fieldErr("version", "invalid")
	}

	var out TemplateDetail
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var (
			curVersion int32
			code       string
		)
		if err := tx.QueryRow(ctx, `
			SELECT version, code
			  FROM public.job_templates
			 WHERE id = $1
			   FOR NO KEY UPDATE`, id).Scan(&curVersion, &code); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if curVersion != version {
			return ErrVersionConflict
		}

		var newVersion int32
		if err := tx.QueryRow(ctx, `
			UPDATE public.job_templates
			   SET is_active = $2,
			       version = version + 1,
			       updated_at = now()
			 WHERE id = $1
			RETURNING version`,
			id, active,
		).Scan(&newVersion); err != nil {
			return err
		}

		action := "job_template.deactivated"
		if active {
			action = "job_template.activated"
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     action,
			EntityType: "job_template",
			EntityID:   id,
			Data: map[string]any{
				"code":      code,
				"is_active": active,
				"version":   newVersion,
			},
		}); err != nil {
			return err
		}

		var err error
		out, err = loadDetailTx(ctx, tx, id)
		return err
	})
	if err != nil {
		return TemplateDetail{}, mapPGError(err, "set_active")
	}
	return out, nil
}

func lockActiveCategoryTx(ctx context.Context, tx db.Tx, categoryID uuid.UUID) error {
	var isActive bool
	if err := tx.QueryRow(ctx, `
		SELECT is_active
		  FROM public.asset_categories
		 WHERE id = $1
		   FOR SHARE`, categoryID).Scan(&isActive); err != nil {
		if errors.Is(err, db.ErrNoRows) {
			return ErrCategoryNotFound
		}
		return err
	}
	if !isActive {
		return ErrCategoryInactive
	}
	return nil
}

func insertItemsTx(
	ctx context.Context,
	tx db.Tx,
	templateID uuid.UUID,
	tasks []TaskInput,
	parts []PartInput,
	tools []ToolInput,
) error {
	if len(tasks) > 0 {
		seqs := make([]int32, len(tasks))
		titles := make([]string, len(tasks))
		descs := make([]string, len(tasks))
		for i, t := range tasks {
			seqs[i] = t.Seq
			titles[i] = t.Title
			descs[i] = t.Description
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.job_template_tasks (template_id, seq, title, description)
			SELECT $1, u.seq, u.title, u.description
			  FROM pg_catalog.unnest($2::integer[], $3::text[], $4::text[])
			    AS u (seq, title, description)`,
			templateID, seqs, titles, descs,
		); err != nil {
			return err
		}
	}
	if len(parts) > 0 {
		names := make([]string, len(parts))
		codes := make([]string, len(parts))
		stockIDs := make([]*uuid.UUID, len(parts))
		qtys := make([]string, len(parts))
		units := make([]string, len(parts))
		costs := make([]string, len(parts))
		notes := make([]string, len(parts))
		for i, p := range parts {
			names[i] = p.PartName
			codes[i] = p.PartCode
			stockIDs[i] = p.StockItemID
			qtys[i] = p.PlannedQty
			units[i] = p.Unit
			costs[i] = p.UnitCost
			notes[i] = p.Notes
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.job_template_parts (
				template_id, part_name, part_code, stock_item_id,
				planned_qty, unit, unit_cost, notes
			)
			SELECT $1, u.part_name, u.part_code, u.stock_item_id,
			       u.planned_qty::numeric, u.unit, u.unit_cost::numeric, u.notes
			  FROM pg_catalog.unnest(
				$2::text[], $3::text[], $4::uuid[],
				$5::text[], $6::text[], $7::text[], $8::text[]
			  ) AS u (
				part_name, part_code, stock_item_id,
				planned_qty, unit, unit_cost, notes
			  )`,
			templateID, names, codes, stockIDs, qtys, units, costs, notes,
		); err != nil {
			return err
		}
	}
	if len(tools) > 0 {
		names := make([]string, len(tools))
		qtys := make([]int32, len(tools))
		notes := make([]string, len(tools))
		for i, tl := range tools {
			names[i] = tl.ToolName
			qtys[i] = tl.PlannedQty
			notes[i] = tl.Notes
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.job_template_tools (template_id, tool_name, planned_qty, notes)
			SELECT $1, u.tool_name, u.planned_qty, u.notes
			  FROM pg_catalog.unnest($2::text[], $3::integer[], $4::text[])
			    AS u (tool_name, planned_qty, notes)`,
			templateID, names, qtys, notes,
		); err != nil {
			return err
		}
	}
	return nil
}

func loadDetailTx(ctx context.Context, tx db.Tx, id uuid.UUID) (TemplateDetail, error) {
	tmpl, err := scanTemplate(tx.QueryRow(ctx, selectTemplate+` WHERE jt.id = $1`, id))
	if err != nil {
		return TemplateDetail{}, err
	}
	detail := TemplateDetail{
		Template: tmpl,
		Tasks:    []TemplateTask{},
		Parts:    []TemplatePart{},
		Tools:    []TemplateTool{},
	}

	taskRows, err := tx.Query(ctx, `
		SELECT id, template_id, seq, title, description, created_at, updated_at
		  FROM public.job_template_tasks
		 WHERE template_id = $1
		 ORDER BY seq ASC, id ASC`, id)
	if err != nil {
		return TemplateDetail{}, err
	}
	defer taskRows.Close()
	for taskRows.Next() {
		var t TemplateTask
		if err := taskRows.Scan(
			&t.ID, &t.TemplateID, &t.Seq, &t.Title, &t.Description, &t.CreatedAt, &t.UpdatedAt,
		); err != nil {
			return TemplateDetail{}, err
		}
		detail.Tasks = append(detail.Tasks, t)
	}
	if err := taskRows.Err(); err != nil {
		return TemplateDetail{}, err
	}

	partRows, err := tx.Query(ctx, `
		SELECT id, template_id, part_name, part_code, stock_item_id,
		       planned_qty::text, unit, unit_cost::text, notes, created_at, updated_at
		  FROM public.job_template_parts
		 WHERE template_id = $1
		 ORDER BY created_at ASC, id ASC`, id)
	if err != nil {
		return TemplateDetail{}, err
	}
	defer partRows.Close()
	for partRows.Next() {
		var p TemplatePart
		if err := partRows.Scan(
			&p.ID, &p.TemplateID, &p.PartName, &p.PartCode, &p.StockItemID,
			&p.PlannedQty, &p.Unit, &p.UnitCost, &p.Notes, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return TemplateDetail{}, err
		}
		detail.Parts = append(detail.Parts, p)
	}
	if err := partRows.Err(); err != nil {
		return TemplateDetail{}, err
	}

	toolRows, err := tx.Query(ctx, `
		SELECT id, template_id, tool_name, planned_qty, notes, created_at, updated_at
		  FROM public.job_template_tools
		 WHERE template_id = $1
		 ORDER BY created_at ASC, id ASC`, id)
	if err != nil {
		return TemplateDetail{}, err
	}
	defer toolRows.Close()
	for toolRows.Next() {
		var tl TemplateTool
		if err := toolRows.Scan(
			&tl.ID, &tl.TemplateID, &tl.ToolName, &tl.PlannedQty, &tl.Notes, &tl.CreatedAt, &tl.UpdatedAt,
		); err != nil {
			return TemplateDetail{}, err
		}
		detail.Tools = append(detail.Tools, tl)
	}
	if err := toolRows.Err(); err != nil {
		return TemplateDetail{}, err
	}

	return detail, nil
}
