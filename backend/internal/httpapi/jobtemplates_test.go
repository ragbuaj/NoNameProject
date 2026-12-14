package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/jobtemplates"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeJobTemplates struct {
	mu         sync.Mutex
	err        error
	rows       map[uuid.UUID]jobtemplates.TemplateDetail
	lastFilter jobtemplates.ListFilter
	lastCreate jobtemplates.CreateInput
	lastUpdate jobtemplates.UpdateInput
	lastActive *bool
}

func (f *fakeJobTemplates) put(d jobtemplates.TemplateDetail) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows == nil {
		f.rows = map[uuid.UUID]jobtemplates.TemplateDetail{}
	}
	f.rows[d.ID] = d
}

func (f *fakeJobTemplates) ListTemplates(_ context.Context, filter jobtemplates.ListFilter) (jobtemplates.ListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastFilter = filter
	if f.err != nil {
		return jobtemplates.ListResult{}, f.err
	}
	items := make([]jobtemplates.Template, 0, len(f.rows))
	for _, d := range f.rows {
		items = append(items, d.Template)
	}
	return jobtemplates.ListResult{Items: items, Total: len(items)}, nil
}

func (f *fakeJobTemplates) GetTemplate(_ context.Context, id uuid.UUID) (jobtemplates.TemplateDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return jobtemplates.TemplateDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return jobtemplates.TemplateDetail{}, jobtemplates.ErrNotFound
	}
	return d, nil
}

func (f *fakeJobTemplates) CreateTemplate(_ context.Context, actor uuid.UUID, in jobtemplates.CreateInput) (jobtemplates.TemplateDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastCreate = in
	if f.err != nil {
		return jobtemplates.TemplateDetail{}, f.err
	}
	now := time.Now().UTC()
	id := uuid.New()
	isActive := true
	if in.IsActive != nil {
		isActive = *in.IsActive
	}
	d := jobtemplates.TemplateDetail{
		Template: jobtemplates.Template{
			ID:                       id,
			Code:                     in.Code,
			Name:                     in.Name,
			Description:              in.Description,
			CategoryID:               in.CategoryID,
			WOType:                   in.WOType,
			DefaultPriority:          in.DefaultPriority,
			EstimatedDurationMinutes: in.EstimatedDurationMinutes,
			IsActive:                 isActive,
			Version:                  1,
			CreatedBy:                actor,
			CreatedByName:            "PM Planner",
			TaskCount:                len(in.Tasks),
			PartCount:                len(in.Parts),
			ToolCount:                len(in.Tools),
			CreatedAt:                now,
			UpdatedAt:                now,
		},
	}
	for _, t := range in.Tasks {
		d.Tasks = append(d.Tasks, jobtemplates.TemplateTask{
			ID: uuid.New(), TemplateID: id, Seq: t.Seq, Title: t.Title, Description: t.Description, CreatedAt: now, UpdatedAt: now,
		})
	}
	for _, p := range in.Parts {
		d.Parts = append(d.Parts, jobtemplates.TemplatePart{
			ID: uuid.New(), TemplateID: id, PartName: p.PartName, PartCode: p.PartCode, StockItemID: p.StockItemID,
			PlannedQty: p.PlannedQty, Unit: p.Unit, UnitCost: p.UnitCost, Notes: p.Notes, CreatedAt: now, UpdatedAt: now,
		})
	}
	for _, tl := range in.Tools {
		d.Tools = append(d.Tools, jobtemplates.TemplateTool{
			ID: uuid.New(), TemplateID: id, ToolName: tl.ToolName, PlannedQty: tl.PlannedQty, Notes: tl.Notes, CreatedAt: now, UpdatedAt: now,
		})
	}
	if f.rows == nil {
		f.rows = map[uuid.UUID]jobtemplates.TemplateDetail{}
	}
	f.rows[id] = d
	return d, nil
}

func (f *fakeJobTemplates) UpdateTemplate(_ context.Context, _ uuid.UUID, id uuid.UUID, in jobtemplates.UpdateInput) (jobtemplates.TemplateDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastUpdate = in
	if f.err != nil {
		return jobtemplates.TemplateDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return jobtemplates.TemplateDetail{}, jobtemplates.ErrNotFound
	}
	if d.Version != in.Version {
		return jobtemplates.TemplateDetail{}, jobtemplates.ErrVersionConflict
	}
	now := time.Now().UTC()
	d.Code = in.Code
	d.Name = in.Name
	d.Description = in.Description
	d.CategoryID = in.CategoryID
	d.WOType = in.WOType
	d.DefaultPriority = in.DefaultPriority
	d.EstimatedDurationMinutes = in.EstimatedDurationMinutes
	d.Version++
	d.UpdatedAt = now
	d.TaskCount = len(in.Tasks)
	d.PartCount = len(in.Parts)
	d.ToolCount = len(in.Tools)
	d.Tasks = nil
	for _, t := range in.Tasks {
		d.Tasks = append(d.Tasks, jobtemplates.TemplateTask{
			ID: uuid.New(), TemplateID: id, Seq: t.Seq, Title: t.Title, Description: t.Description, CreatedAt: now, UpdatedAt: now,
		})
	}
	d.Parts = nil
	for _, p := range in.Parts {
		d.Parts = append(d.Parts, jobtemplates.TemplatePart{
			ID: uuid.New(), TemplateID: id, PartName: p.PartName, PartCode: p.PartCode, StockItemID: p.StockItemID,
			PlannedQty: p.PlannedQty, Unit: p.Unit, UnitCost: p.UnitCost, Notes: p.Notes, CreatedAt: now, UpdatedAt: now,
		})
	}
	d.Tools = nil
	for _, tl := range in.Tools {
		d.Tools = append(d.Tools, jobtemplates.TemplateTool{
			ID: uuid.New(), TemplateID: id, ToolName: tl.ToolName, PlannedQty: tl.PlannedQty, Notes: tl.Notes, CreatedAt: now, UpdatedAt: now,
		})
	}
	f.rows[id] = d
	return d, nil
}

func (f *fakeJobTemplates) SetActive(_ context.Context, _ uuid.UUID, id uuid.UUID, version int32, active bool) (jobtemplates.TemplateDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastActive = &active
	if f.err != nil {
		return jobtemplates.TemplateDetail{}, f.err
	}
	d, ok := f.rows[id]
	if !ok {
		return jobtemplates.TemplateDetail{}, jobtemplates.ErrNotFound
	}
	if d.Version != version {
		return jobtemplates.TemplateDetail{}, jobtemplates.ErrVersionConflict
	}
	d.IsActive = active
	d.Version++
	d.UpdatedAt = time.Now().UTC()
	f.rows[id] = d
	return d, nil
}

func serveJobTemplates(t *testing.T, g authz.Grants, jt *fakeJobTemplates, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, jt, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestJobTemplatesRBAC(t *testing.T) {
	jt := &fakeJobTemplates{}
	id := uuid.New()
	jt.put(jobtemplates.TemplateDetail{
		Template: jobtemplates.Template{
			ID: id, Code: "PM-001", Name: "PM Pompa", WOType: jobtemplates.TypeMaintenance,
			DefaultPriority: jobtemplates.PriorityMedium, IsActive: true, Version: 1, CreatedBy: actorID,
		},
	})

	pm := tenantGrants(authz.PMManage)
	woRead := tenantGrants(authz.WORead)
	woCreate := tenantGrants(authz.WOCreate)
	none := authz.Grants{}
	unrelated := tenantGrants(authz.AssetRead)

	// No grants and unrelated grant -> 403 on every route.
	for name, g := range map[string]authz.Grants{"none": none, "unrelated": unrelated} {
		for _, tc := range []struct{ method, path, body string }{
			{"GET", "/api/v1/job-templates", ""},
			{"GET", "/api/v1/job-templates/" + id.String(), ""},
			{"POST", "/api/v1/job-templates", `{}`},
			{"PATCH", "/api/v1/job-templates/" + id.String(), `{}`},
			{"POST", "/api/v1/job-templates/" + id.String() + "/active", `{}`},
		} {
			rec := serveJobTemplates(t, g, jt, tc.method, tc.path, tc.body)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s %s = %d, want 403", name, tc.method, tc.path, rec.Code)
			}
		}
	}

	// wo.read and wo.create can list & get, forbidden on write routes.
	for name, g := range map[string]authz.Grants{"wo.read": woRead, "wo.create": woCreate} {
		if rec := serveJobTemplates(t, g, jt, "GET", "/api/v1/job-templates", ""); rec.Code != http.StatusOK {
			t.Errorf("%s GET list = %d, want 200", name, rec.Code)
		}
		if rec := serveJobTemplates(t, g, jt, "GET", "/api/v1/job-templates/"+id.String(), ""); rec.Code != http.StatusOK {
			t.Errorf("%s GET detail = %d, want 200", name, rec.Code)
		}
		if rec := serveJobTemplates(t, g, jt, "POST", "/api/v1/job-templates", `{}`); rec.Code != http.StatusForbidden {
			t.Errorf("%s POST create = %d, want 403", name, rec.Code)
		}
		if rec := serveJobTemplates(t, g, jt, "PATCH", "/api/v1/job-templates/"+id.String(), `{}`); rec.Code != http.StatusForbidden {
			t.Errorf("%s PATCH = %d, want 403", name, rec.Code)
		}
		if rec := serveJobTemplates(t, g, jt, "POST", "/api/v1/job-templates/"+id.String()+"/active", `{"version":1,"is_active":false}`); rec.Code != http.StatusForbidden {
			t.Errorf("%s POST active = %d, want 403", name, rec.Code)
		}
	}

	// Site-scoped pm.manage can read, but is forbidden on tenant-wide write routes.
	sitePM := authz.NewGrants([]authz.Grant{
		{
			Permission: authz.PMManage,
			DataScope:  authz.DataScopeAll,
			Scope: authz.Scope{
				Type:           authz.ScopeSite,
				CompanyID:      companyID,
				SiteID:         uuid.New(),
				DepartmentMode: authz.DeptAll,
			},
		},
	})
	if rec := serveJobTemplates(t, sitePM, jt, "GET", "/api/v1/job-templates", ""); rec.Code != http.StatusOK {
		t.Errorf("site pm.manage GET list = %d, want 200", rec.Code)
	}
	if rec := serveJobTemplates(t, sitePM, jt, "GET", "/api/v1/job-templates/"+id.String(), ""); rec.Code != http.StatusOK {
		t.Errorf("site pm.manage GET detail = %d, want 200", rec.Code)
	}
	if rec := serveJobTemplates(t, sitePM, jt, "POST", "/api/v1/job-templates", `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("site pm.manage POST create = %d, want 403", rec.Code)
	}
	if rec := serveJobTemplates(t, sitePM, jt, "PATCH", "/api/v1/job-templates/"+id.String(), `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("site pm.manage PATCH = %d, want 403", rec.Code)
	}
	if rec := serveJobTemplates(t, sitePM, jt, "POST", "/api/v1/job-templates/"+id.String()+"/active", `{"version":1,"is_active":false}`); rec.Code != http.StatusForbidden {
		t.Errorf("site pm.manage POST active = %d, want 403", rec.Code)
	}

	// pm.manage can read and write.
	if rec := serveJobTemplates(t, pm, jt, "GET", "/api/v1/job-templates", ""); rec.Code != http.StatusOK {
		t.Fatalf("pm.manage GET list = %d, want 200", rec.Code)
	}
	if rec := serveJobTemplates(t, pm, jt, "POST", "/api/v1/job-templates/"+id.String()+"/active", `{"version":1,"is_active":false}`); rec.Code != http.StatusOK {
		t.Fatalf("pm.manage POST active = %d (%s), want 200", rec.Code, rec.Body.String())
	}
}

func TestJobTemplatesCRUDFiltersAndSetActive(t *testing.T) {
	jt := &fakeJobTemplates{}
	grants := tenantGrants(authz.PMManage)
	catID := uuid.New()

	// Create valid template with empty tools -> 201 and tools serialized as [].
	rec := serveJobTemplates(t, grants, jt, "POST", "/api/v1/job-templates", `{
		"code": "PM-PUMP-01",
		"name": "Servis Pompa Bulanan",
		"description": "Pemeriksaan rutin seal dan bearing",
		"category_id": "`+catID.String()+`",
		"wo_type": "MAINTENANCE",
		"default_priority": "HIGH",
		"estimated_duration_minutes": 90,
		"tasks": [{"title": "Cek tekanan"}, {"title": "Lumasi bearing"}],
		"parts": [{"part_name": "Seal Kit", "part_code": "SK-1", "planned_qty": "2", "unit": "set", "unit_cost": "75000"}]
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"tools":[]`) {
		t.Errorf("expected empty tools array in response: %s", rec.Body.String())
	}
	var created templateDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Code != "PM-PUMP-01" || created.TaskCount != 2 || created.PartCount != 1 || created.ToolCount != 0 || !created.IsActive {
		t.Fatalf("unexpected created template: %+v", created)
	}

	// Get detail -> 200.
	rec = serveJobTemplates(t, grants, jt, "GET", "/api/v1/job-templates/"+created.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d, want 200", rec.Code)
	}

	// List with filters -> 200 and filter parsed accurately.
	rec = serveJobTemplates(t, grants, jt, "GET",
		"/api/v1/job-templates?search=pompa&category_id="+catID.String()+"&wo_type=MAINTENANCE&active_only=true&limit=25&offset=10", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if jt.lastFilter.Query != "pompa" ||
		jt.lastFilter.CategoryID != catID ||
		jt.lastFilter.WOType != jobtemplates.TypeMaintenance ||
		jt.lastFilter.ActiveOnly == nil || !*jt.lastFilter.ActiveOnly ||
		jt.lastFilter.Limit != 25 || jt.lastFilter.Offset != 10 {
		t.Errorf("unexpected filter: %+v", jt.lastFilter)
	}
	var listResp struct {
		Items []templateSummaryJSON `json:"items"`
		Total int                   `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Total != 1 || len(listResp.Items) != 1 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// Invalid list query params -> 400.
	rec = serveJobTemplates(t, grants, jt, "GET", "/api/v1/job-templates?category_id=bad&wo_type=BOGUS&active_only=maybe&limit=999&offset=-1", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid list query = %d, want 400", rec.Code)
	}

	// PATCH update -> 200 and version bumped.
	rec = serveJobTemplates(t, grants, jt, "PATCH", "/api/v1/job-templates/"+created.ID.String(), `{
		"version": 1,
		"code": "PM-PUMP-01",
		"name": "Servis Pompa Bulanan v2",
		"wo_type": "INSPECTION",
		"default_priority": "MEDIUM",
		"estimated_duration_minutes": 120,
		"tools": [{"tool_name": "Kunci Torsi", "planned_qty": 1}]
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"tasks":[]`) || !strings.Contains(rec.Body.String(), `"parts":[]`) {
		t.Errorf("expected empty tasks/parts arrays in patch response: %s", rec.Body.String())
	}
	var updated templateDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.Name != "Servis Pompa Bulanan v2" || len(updated.Tools) != 1 {
		t.Fatalf("unexpected updated template: %+v", updated)
	}

	// SetActive deactivate -> 200.
	rec = serveJobTemplates(t, grants, jt, "POST", "/api/v1/job-templates/"+created.ID.String()+"/active", `{"version":2,"is_active":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("setActive = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var deactivated templateDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &deactivated); err != nil {
		t.Fatal(err)
	}
	if deactivated.IsActive || deactivated.Version != 3 {
		t.Fatalf("unexpected deactivated template: %+v", deactivated)
	}

	// SetActive stale version -> 409 version_conflict.
	rec = serveJobTemplates(t, grants, jt, "POST", "/api/v1/job-templates/"+created.ID.String()+"/active", `{"version":1,"is_active":true}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"version_conflict"`) {
		t.Fatalf("stale setActive = %d %s, want 409 version_conflict", rec.Code, rec.Body.String())
	}
}

func TestJobTemplatesValidation(t *testing.T) {
	jt := &fakeJobTemplates{}
	grants := tenantGrants(authz.PMManage)

	// Empty create -> 422 with required fields.
	rec := serveJobTemplates(t, grants, jt, "POST", "/api/v1/job-templates", `{}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty create = %d, want 422", rec.Code)
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["code"] != "required" || errResp.Fields["name"] != "required" {
		t.Errorf("unexpected fields: %+v", errResp.Fields)
	}

	// SetActive missing fields -> 422.
	rec = serveJobTemplates(t, grants, jt, "POST", "/api/v1/job-templates/"+uuid.NewString()+"/active", `{}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty setActive = %d, want 422", rec.Code)
	}
	errResp = errorResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["version"] != "required" || errResp.Fields["is_active"] != "required" {
		t.Errorf("unexpected setActive fields: %+v", errResp.Fields)
	}

	// Too many tasks (> MaxPlanItems) rejected before iterating -> 422 with tasks=too_many.
	var sb strings.Builder
	sb.WriteString(`{"code":"BIG-1","name":"Terlalu Banyak","tasks":[`)
	for i := range jobtemplates.MaxPlanItems + 1 {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, `{"title":"T%d"}`, i)
	}
	sb.WriteString(`]}`)
	rec = serveJobTemplates(t, grants, jt, "POST", "/api/v1/job-templates", sb.String())
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("too many tasks = %d (%s), want 422", rec.Code, rec.Body.String())
	}
	errResp = errorResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["tasks"] != "too_many" {
		t.Errorf("expected tasks=too_many, got %+v", errResp.Fields)
	}
}

func TestJobTemplatesErrorMapping(t *testing.T) {
	grants := tenantGrants(authz.PMManage)
	id := uuid.New()

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		retryAfter string
	}{
		{"not_found", jobtemplates.ErrNotFound, http.StatusNotFound, "not_found", ""},
		{"validation", jobtemplates.ErrValidation, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"validation_fields", &jobtemplates.ValidationError{Fields: map[string]string{"code": "required"}}, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"duplicate_code", jobtemplates.ErrDuplicateCode, http.StatusConflict, "duplicate_code", ""},
		{"version_conflict", jobtemplates.ErrVersionConflict, http.StatusConflict, "version_conflict", ""},
		{"category_not_found", jobtemplates.ErrCategoryNotFound, http.StatusConflict, "category_not_found", ""},
		{"category_inactive", jobtemplates.ErrCategoryInactive, http.StatusConflict, "category_inactive", ""},
		{"busy", jobtemplates.ErrBusy, http.StatusServiceUnavailable, "busy", "1"},
		{"canceled", context.Canceled, http.StatusServiceUnavailable, "unavailable", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			jt := &fakeJobTemplates{err: tc.err}
			rec := serveJobTemplates(t, grants, jt, "GET", "/api/v1/job-templates/"+id.String(), "")
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"`+tc.wantCode+`"`) {
				t.Errorf("body = %s, want code %q", rec.Body.String(), tc.wantCode)
			}
			if tc.retryAfter != "" && rec.Header().Get("Retry-After") != tc.retryAfter {
				t.Errorf("Retry-After = %q, want %q", rec.Header().Get("Retry-After"), tc.retryAfter)
			}
		})
	}
}
