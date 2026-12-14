package httpapi

import (
	"context"
	"encoding/json"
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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/pm"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakePM struct {
	mu                sync.Mutex
	err               error
	rows              map[uuid.UUID]pm.Schedule
	summary           pm.Summary
	calendarEvents    []pm.CalendarEvent
	lastReadScope     authz.Scoped
	lastWriteScope    authz.Scoped
	lastAllowCategory bool
	lastFilter        pm.ListFilter
	lastCreate        pm.CreateInput
	lastUpdate        pm.UpdateInput
	lastActive        *bool
	lastCalendarFrom  time.Time
	lastCalendarTo    time.Time
	generateRes       pm.GenerateResult
	generateCalled    bool
}

func (f *fakePM) put(sc pm.Schedule) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows == nil {
		f.rows = map[uuid.UUID]pm.Schedule{}
	}
	f.rows[sc.ID] = sc
}

func (f *fakePM) List(_ context.Context, scope authz.Scoped, filter pm.ListFilter) (pm.ListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	f.lastFilter = filter
	if f.err != nil {
		return pm.ListResult{}, f.err
	}
	items := make([]pm.Schedule, 0, len(f.rows))
	for _, sc := range f.rows {
		items = append(items, sc)
	}
	return pm.ListResult{
		Summary: f.summary,
		Items:   items,
		Total:   len(items),
	}, nil
}

func (f *fakePM) Get(_ context.Context, scope authz.Scoped, id uuid.UUID) (pm.Schedule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	if f.err != nil {
		return pm.Schedule{}, f.err
	}
	sc, ok := f.rows[id]
	if !ok {
		return pm.Schedule{}, pm.ErrNotFound
	}
	return sc, nil
}

func (f *fakePM) Create(_ context.Context, scope authz.Scoped, allowCategory bool, actor uuid.UUID, in pm.CreateInput) (pm.Schedule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastWriteScope = scope
	f.lastAllowCategory = allowCategory
	f.lastCreate = in
	if f.err != nil {
		return pm.Schedule{}, f.err
	}
	if in.TargetType == pm.TargetCategory && !allowCategory {
		return pm.Schedule{}, pm.ErrForbidden
	}
	now := time.Now().UTC()
	id := uuid.New()
	isActive := true
	if in.IsActive != nil {
		isActive = *in.IsActive
	}
	leadDays := int32(pm.DefaultLeadDays)
	if in.LeadDays != nil {
		leadDays = *in.LeadDays
	}
	nextDue := in.NextDueDate
	if nextDue == nil && in.AnchorDate != nil {
		d := *in.AnchorDate
		nextDue = &d
	}
	sc := pm.Schedule{
		ID:                 id,
		Code:               in.Code,
		Name:               in.Name,
		Description:        in.Description,
		TargetType:         in.TargetType,
		AssetID:            in.AssetID,
		CategoryID:         in.CategoryID,
		JobTemplateID:      in.JobTemplateID,
		TriggerType:        in.TriggerType,
		IntervalValue:      in.IntervalValue,
		IntervalUnit:       in.IntervalUnit,
		LeadDays:           leadDays,
		AnchorDate:         in.AnchorDate,
		NextDueDate:        nextDue,
		MeterID:            in.MeterID,
		MeterName:          in.MeterName,
		MeterUnit:          in.MeterUnit,
		MeterInterval:      in.MeterInterval,
		MeterLead:          in.MeterLead,
		LastMeterValue:     in.LastMeterValue,
		Priority:           in.Priority,
		AssignedEmployeeID: in.AssignedEmployeeID,
		VendorID:           in.VendorID,
		IsActive:           isActive,
		Version:            1,
		CreatedBy:          actor,
		CreatedByName:      "PM Planner",
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if f.rows == nil {
		f.rows = map[uuid.UUID]pm.Schedule{}
	}
	f.rows[id] = sc
	return sc, nil
}

func (f *fakePM) Update(_ context.Context, scope authz.Scoped, allowCategory bool, _ uuid.UUID, id uuid.UUID, in pm.UpdateInput) (pm.Schedule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastWriteScope = scope
	f.lastAllowCategory = allowCategory
	f.lastUpdate = in
	if f.err != nil {
		return pm.Schedule{}, f.err
	}
	sc, ok := f.rows[id]
	if !ok {
		return pm.Schedule{}, pm.ErrNotFound
	}
	if (sc.TargetType == pm.TargetCategory || in.TargetType == pm.TargetCategory) && !allowCategory {
		return pm.Schedule{}, pm.ErrForbidden
	}
	if sc.Version != in.Version {
		return pm.Schedule{}, pm.ErrVersionConflict
	}
	sc.Code = in.Code
	sc.Name = in.Name
	sc.Description = in.Description
	sc.TargetType = in.TargetType
	sc.AssetID = in.AssetID
	sc.CategoryID = in.CategoryID
	sc.JobTemplateID = in.JobTemplateID
	sc.TriggerType = in.TriggerType
	sc.IntervalValue = in.IntervalValue
	sc.IntervalUnit = in.IntervalUnit
	if in.LeadDays != nil {
		sc.LeadDays = *in.LeadDays
	}
	sc.AnchorDate = in.AnchorDate
	sc.NextDueDate = in.NextDueDate
	sc.MeterID = in.MeterID
	sc.MeterName = in.MeterName
	sc.MeterUnit = in.MeterUnit
	sc.MeterInterval = in.MeterInterval
	sc.MeterLead = in.MeterLead
	sc.LastMeterValue = in.LastMeterValue
	sc.Priority = in.Priority
	sc.AssignedEmployeeID = in.AssignedEmployeeID
	sc.VendorID = in.VendorID
	sc.Version++
	sc.UpdatedAt = time.Now().UTC()
	f.rows[id] = sc
	return sc, nil
}

func (f *fakePM) SetActive(_ context.Context, scope authz.Scoped, allowCategory bool, _ uuid.UUID, id uuid.UUID, version int32, isActive bool) (pm.Schedule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastWriteScope = scope
	f.lastAllowCategory = allowCategory
	f.lastActive = &isActive
	if f.err != nil {
		return pm.Schedule{}, f.err
	}
	sc, ok := f.rows[id]
	if !ok {
		return pm.Schedule{}, pm.ErrNotFound
	}
	if sc.TargetType == pm.TargetCategory && !allowCategory {
		return pm.Schedule{}, pm.ErrForbidden
	}
	if sc.Version != version {
		return pm.Schedule{}, pm.ErrVersionConflict
	}
	sc.IsActive = isActive
	sc.Version++
	sc.UpdatedAt = time.Now().UTC()
	f.rows[id] = sc
	return sc, nil
}

func (f *fakePM) GenerateDueWorkOrders(_ context.Context, scope *authz.Scoped, _ uuid.UUID, _ pm.TriggerSource) (pm.GenerateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if scope != nil {
		f.lastWriteScope = *scope
	}
	f.generateCalled = true
	if f.err != nil {
		return pm.GenerateResult{}, f.err
	}
	return f.generateRes, nil
}

func (f *fakePM) Calendar(_ context.Context, scope authz.Scoped, from, to time.Time) ([]pm.CalendarEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastReadScope = scope
	f.lastCalendarFrom = from
	f.lastCalendarTo = to
	if f.err != nil {
		return nil, f.err
	}
	return f.calendarEvents, nil
}

func servePM(t *testing.T, g authz.Grants, sched *fakePM, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{},
		&fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, sched, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPMRBACAndAllowCategory(t *testing.T) {
	sched := &fakePM{}
	assetID := uuid.New()
	catID := uuid.New()
	jtID := uuid.New()
	id := uuid.New()
	anchor := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	interval := int32(30)
	unit := pm.UnitDay
	sched.put(pm.Schedule{
		ID:            id,
		Code:          "PM-001",
		Name:          "Servis Bulanan Genset",
		TargetType:    pm.TargetAsset,
		AssetID:       &assetID,
		JobTemplateID: jtID,
		TriggerType:   pm.TriggerTimeFixed,
		IntervalValue: &interval,
		IntervalUnit:  &unit,
		LeadDays:      7,
		AnchorDate:    &anchor,
		NextDueDate:   &anchor,
		Priority:      pm.PriorityMedium,
		IsActive:      true,
		Version:       1,
		CreatedBy:     actorID,
	})

	pmTenant := tenantGrants(authz.PMManage)
	woRead := tenantGrants(authz.WORead)
	none := authz.Grants{}
	unrelated := tenantGrants(authz.AssetRead)

	// No grants and unrelated grant -> 403 on all 6 routes.
	for name, g := range map[string]authz.Grants{"none": none, "unrelated": unrelated} {
		for _, tc := range []struct{ method, path, body string }{
			{"GET", "/api/v1/maintenance-schedules", ""},
			{"GET", "/api/v1/maintenance-schedules/calendar", ""},
			{"GET", "/api/v1/maintenance-schedules/" + id.String(), ""},
			{"POST", "/api/v1/maintenance-schedules", `{}`},
			{"PATCH", "/api/v1/maintenance-schedules/" + id.String(), `{}`},
			{"PATCH", "/api/v1/maintenance-schedules/" + id.String() + "/active", `{}`},
		} {
			rec := servePM(t, g, sched, tc.method, tc.path, tc.body)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s %s = %d, want 403", name, tc.method, tc.path, rec.Code)
			}
		}
	}

	// wo.read can read list, calendar, and detail, but is forbidden on write routes.
	if rec := servePM(t, woRead, sched, "GET", "/api/v1/maintenance-schedules", ""); rec.Code != http.StatusOK {
		t.Errorf("wo.read GET list = %d, want 200", rec.Code)
	}
	if rec := servePM(t, woRead, sched, "GET", "/api/v1/maintenance-schedules/calendar", ""); rec.Code != http.StatusOK {
		t.Errorf("wo.read GET calendar = %d, want 200", rec.Code)
	}
	if rec := servePM(t, woRead, sched, "GET", "/api/v1/maintenance-schedules/"+id.String(), ""); rec.Code != http.StatusOK {
		t.Errorf("wo.read GET detail = %d, want 200", rec.Code)
	}
	if rec := servePM(t, woRead, sched, "POST", "/api/v1/maintenance-schedules", `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("wo.read POST = %d, want 403", rec.Code)
	}
	if rec := servePM(t, woRead, sched, "PATCH", "/api/v1/maintenance-schedules/"+id.String(), `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("wo.read PATCH = %d, want 403", rec.Code)
	}
	if rec := servePM(t, woRead, sched, "PATCH", "/api/v1/maintenance-schedules/"+id.String()+"/active", `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("wo.read PATCH active = %d, want 403", rec.Code)
	}

	// Site-scoped pm.manage: allowCategory=false, so CATEGORY create -> 403, ASSET create -> 201.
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
	catBody := `{
		"code": "PM-CAT-01",
		"name": "Servis Kategori Pompa",
		"target_type": "CATEGORY",
		"category_id": "` + catID.String() + `",
		"job_template_id": "` + jtID.String() + `",
		"trigger_type": "TIME_FIXED",
		"interval_value": 1,
		"interval_unit": "MONTH",
		"anchor_date": "2026-05-01"
	}`
	if rec := servePM(t, sitePM, sched, "POST", "/api/v1/maintenance-schedules", catBody); rec.Code != http.StatusForbidden {
		t.Errorf("site pm.manage POST category = %d (%s), want 403", rec.Code, rec.Body.String())
	}
	if sched.lastAllowCategory {
		t.Errorf("site pm.manage allowCategory = true, want false")
	}

	assetBody := `{
		"code": "PM-AST-01",
		"name": "Servis Aset Genset",
		"target_type": "ASSET",
		"asset_id": "` + assetID.String() + `",
		"job_template_id": "` + jtID.String() + `",
		"trigger_type": "TIME_FIXED",
		"interval_value": 14,
		"interval_unit": "DAY",
		"anchor_date": "2026-05-01"
	}`
	if rec := servePM(t, sitePM, sched, "POST", "/api/v1/maintenance-schedules", assetBody); rec.Code != http.StatusCreated {
		t.Errorf("site pm.manage POST asset = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	if sched.lastAllowCategory {
		t.Errorf("site pm.manage asset allowCategory = true, want false")
	}

	// Tenant-wide pm.manage: allowCategory=true, so CATEGORY create -> 201.
	if rec := servePM(t, pmTenant, sched, "POST", "/api/v1/maintenance-schedules", catBody); rec.Code != http.StatusCreated {
		t.Fatalf("tenant pm.manage POST category = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	if !sched.lastAllowCategory {
		t.Errorf("tenant pm.manage allowCategory = false, want true")
	}
}

func TestPMCRUDFiltersSetActiveAndCalendar(t *testing.T) {
	sched := &fakePM{
		summary: pm.Summary{
			TotalActive:    3,
			DueWithin7Days: 1,
			Overdue:        1,
			MeterBased:     1,
		},
	}
	grants := tenantGrants(authz.PMManage)
	assetID := uuid.New()
	catID := uuid.New()
	siteID := uuid.New()
	jtID := uuid.New()
	meterID := uuid.New()

	// 1. Create TIME_FIXED schedule -> 201.
	rec := servePM(t, grants, sched, "POST", "/api/v1/maintenance-schedules", `{
		"code": "PM-GEN-01",
		"name": "Inspeksi Bulanan Genset",
		"description": "Cek oli dan filter",
		"target_type": "ASSET",
		"asset_id": "`+assetID.String()+`",
		"job_template_id": "`+jtID.String()+`",
		"trigger_type": "TIME_FIXED",
		"interval_value": 1,
		"interval_unit": "MONTH",
		"lead_days": 5,
		"anchor_date": "2026-05-15",
		"priority": "HIGH"
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create time = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	var created pmScheduleJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Code != "PM-GEN-01" || created.Version != 1 || !created.IsActive ||
		created.AnchorDate == nil || *created.AnchorDate != "2026-05-15" ||
		created.NextDueDate == nil || *created.NextDueDate != "2026-05-15" {
		t.Fatalf("unexpected created schedule: %+v", created)
	}

	// 2. Create METER schedule -> 201.
	rec = servePM(t, grants, sched, "POST", "/api/v1/maintenance-schedules", `{
		"code": "PM-MTR-01",
		"name": "Ganti Oli 250 Jam",
		"target_type": "ASSET",
		"asset_id": "`+assetID.String()+`",
		"job_template_id": "`+jtID.String()+`",
		"trigger_type": "METER",
		"meter_id": "`+meterID.String()+`",
		"meter_interval": "250",
		"meter_lead": "25",
		"last_meter_value": "1000"
	}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create meter = %d (%s), want 201", rec.Code, rec.Body.String())
	}
	if sched.lastCreate.MeterInterval == nil || *sched.lastCreate.MeterInterval != "250.00" || sched.lastCreate.MeterLead != "25.00" {
		t.Errorf("unexpected normalized meter input: %+v", sched.lastCreate)
	}

	// 3. Get detail -> 200; invalid ID -> 404.
	rec = servePM(t, grants, sched, "GET", "/api/v1/maintenance-schedules/"+created.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d, want 200", rec.Code)
	}
	rec = servePM(t, grants, sched, "GET", "/api/v1/maintenance-schedules/not-a-uuid", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get invalid id = %d, want 404", rec.Code)
	}

	// 4. List with all filters -> 200 and verify filter + response shape.
	rec = servePM(t, grants, sched, "GET",
		"/api/v1/maintenance-schedules?q=genset&target_type=ASSET&trigger_type=TIME_FIXED"+
			"&asset_id="+assetID.String()+
			"&category_id="+catID.String()+
			"&site_id="+siteID.String()+
			"&job_template_id="+jtID.String()+
			"&is_active=true&due_only=true&limit=20&offset=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	if sched.lastFilter.Query != "genset" ||
		sched.lastFilter.TargetType != pm.TargetAsset ||
		sched.lastFilter.TriggerType != pm.TriggerTimeFixed ||
		sched.lastFilter.AssetID != assetID ||
		sched.lastFilter.CategoryID != catID ||
		sched.lastFilter.SiteID != siteID ||
		sched.lastFilter.JobTemplateID != jtID ||
		sched.lastFilter.ActiveOnly == nil || !*sched.lastFilter.ActiveOnly ||
		!sched.lastFilter.DueOnly ||
		sched.lastFilter.Limit != 20 || sched.lastFilter.Offset != 5 {
		t.Errorf("unexpected list filter: %+v", sched.lastFilter)
	}
	var listResp struct {
		Summary pmSummaryJSON    `json:"summary"`
		Items   []pmScheduleJSON `json:"items"`
		Total   int              `json:"total"`
		Limit   int              `json:"limit"`
		Offset  int              `json:"offset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Summary.TotalActive != 3 || listResp.Total != 2 || listResp.Limit != 20 || listResp.Offset != 5 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// 5. List with invalid query params -> 400.
	rec = servePM(t, grants, sched, "GET",
		"/api/v1/maintenance-schedules?target_type=BAD&trigger_type=BAD&asset_id=x&category_id=x&site_id=x&job_template_id=x&is_active=1&due_only=yes&limit=999&offset=-1", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid list query = %d, want 400", rec.Code)
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"target_type", "trigger_type", "asset_id", "category_id", "site_id", "job_template_id", "is_active", "due_only", "limit", "offset"} {
		if errResp.Fields[field] != "invalid" {
			t.Errorf("expected fields[%q]=invalid, got %+v", field, errResp.Fields)
		}
	}

	// 6. PATCH update -> 200 and version bumped.
	rec = servePM(t, grants, sched, "PATCH", "/api/v1/maintenance-schedules/"+created.ID.String(), `{
		"version": 1,
		"code": "PM-GEN-01",
		"name": "Inspeksi Bulanan Genset v2",
		"target_type": "ASSET",
		"asset_id": "`+assetID.String()+`",
		"job_template_id": "`+jtID.String()+`",
		"trigger_type": "TIME_FLOATING",
		"interval_value": 30,
		"interval_unit": "DAY",
		"anchor_date": "2026-05-15",
		"next_due_date": "2026-06-14",
		"priority": "CRITICAL"
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var updated pmScheduleJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.Name != "Inspeksi Bulanan Genset v2" ||
		updated.NextDueDate == nil || *updated.NextDueDate != "2026-06-14" {
		t.Fatalf("unexpected updated schedule: %+v", updated)
	}

	// 7. PATCH active -> 200, then stale version -> 409 version_conflict.
	rec = servePM(t, grants, sched, "PATCH", "/api/v1/maintenance-schedules/"+created.ID.String()+"/active", `{"version":2,"is_active":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("setActive = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var deactivated pmScheduleJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &deactivated); err != nil {
		t.Fatal(err)
	}
	if deactivated.IsActive || deactivated.Version != 3 {
		t.Fatalf("unexpected deactivated schedule: %+v", deactivated)
	}
	rec = servePM(t, grants, sched, "PATCH", "/api/v1/maintenance-schedules/"+created.ID.String()+"/active", `{"version":1,"is_active":true}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"version_conflict"`) {
		t.Fatalf("stale setActive = %d %s, want 409 version_conflict", rec.Code, rec.Body.String())
	}

	// 8. Calendar with explicit range -> 200 and formatted dates.
	sched.calendarEvents = []pm.CalendarEvent{
		{
			ScheduleID:      created.ID,
			ScheduleCode:    "PM-GEN-01",
			ScheduleName:    "Inspeksi Bulanan Genset",
			TargetType:      pm.TargetAsset,
			AssetID:         &assetID,
			TriggerType:     pm.TriggerTimeFixed,
			JobTemplateCode: "JT-01",
			JobTemplateName: "Template Genset",
			Priority:        pm.PriorityHigh,
			Date:            time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC),
			IsProjected:     false,
		},
	}
	rec = servePM(t, grants, sched, "GET", "/api/v1/maintenance-schedules/calendar?from=2026-05-01&to=2026-05-31", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("calendar = %d (%s), want 200", rec.Code, rec.Body.String())
	}
	var calResp struct {
		From  string                `json:"from"`
		To    string                `json:"to"`
		Items []pmCalendarEventJSON `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &calResp); err != nil {
		t.Fatal(err)
	}
	if calResp.From != "2026-05-01" || calResp.To != "2026-05-31" || len(calResp.Items) != 1 || calResp.Items[0].Date != "2026-05-15" {
		t.Fatalf("unexpected calendar response: %+v", calResp)
	}

	// 9. Calendar validation errors -> 400.
	for _, query := range []string{
		"?from=bad",
		"?to=bad",
		"?from=2026-05-20&to=2026-05-10",
		"?from=2026-01-01&to=2026-06-01",
	} {
		rec = servePM(t, grants, sched, "GET", "/api/v1/maintenance-schedules/calendar"+query, "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("calendar%s = %d, want 400", query, rec.Code)
		}
	}
}

func TestPMValidation(t *testing.T) {
	sched := &fakePM{}
	grants := tenantGrants(authz.PMManage)

	// Unknown field -> 400 invalid_json.
	rec := servePM(t, grants, sched, "POST", "/api/v1/maintenance-schedules", `{"unknown_field": 1}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_json"`) {
		t.Fatalf("unknown field = %d %s, want 400 invalid_json", rec.Code, rec.Body.String())
	}

	// Empty create -> 422 with required fields.
	rec = servePM(t, grants, sched, "POST", "/api/v1/maintenance-schedules", `{}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty create = %d, want 422", rec.Code)
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["code"] != "required" || errResp.Fields["name"] != "required" || errResp.Fields["job_template_id"] != "required" {
		t.Errorf("unexpected fields: %+v", errResp.Fields)
	}

	// Malformed date and UUID -> 422 preserving "invalid" over "required".
	rec = servePM(t, grants, sched, "POST", "/api/v1/maintenance-schedules", `{
		"code": "PM-BAD",
		"name": "Invalid Date",
		"target_type": "ASSET",
		"asset_id": "not-a-uuid",
		"job_template_id": "not-a-uuid",
		"trigger_type": "TIME_FIXED",
		"interval_value": 7,
		"interval_unit": "DAY",
		"anchor_date": "15-05-2026"
	}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("malformed fields = %d, want 422", rec.Code)
	}
	errResp = errorResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["asset_id"] != "invalid" || errResp.Fields["job_template_id"] != "invalid" || errResp.Fields["anchor_date"] != "invalid" {
		t.Errorf("expected invalid field codes, got %+v", errResp.Fields)
	}

	// Empty setActive -> 422 with version & is_active required.
	rec = servePM(t, grants, sched, "PATCH", "/api/v1/maintenance-schedules/"+uuid.NewString()+"/active", `{}`)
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
}

func TestPMErrorMapping(t *testing.T) {
	grants := tenantGrants(authz.PMManage)
	id := uuid.New()

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		retryAfter string
	}{
		{"not_found", pm.ErrNotFound, http.StatusNotFound, "not_found", ""},
		{"forbidden", pm.ErrForbidden, http.StatusForbidden, "forbidden", ""},
		{"code_taken", pm.ErrCodeTaken, http.StatusConflict, "code_taken", ""},
		{"version_conflict", pm.ErrVersionConflict, http.StatusConflict, "version_conflict", ""},
		{"validation_fields", &pm.ValidationError{Fields: map[string]string{"asset_id": "not_found"}}, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"validation", pm.ErrValidation, http.StatusUnprocessableEntity, "validation_failed", ""},
		{"busy", pm.ErrBusy, http.StatusServiceUnavailable, "busy", "1"},
		{"canceled", context.Canceled, http.StatusServiceUnavailable, "unavailable", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sched := &fakePM{err: tc.err}
			rec := servePM(t, grants, sched, "GET", "/api/v1/maintenance-schedules/"+id.String(), "")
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

func TestPMGenerateDueWorkOrders(t *testing.T) {
	// Viewer with only wo.read is denied.
	rec := servePM(t, tenantGrants(authz.WORead), &fakePM{}, "POST", "/api/v1/maintenance-schedules/generate", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wo.read POST /generate status = %d, want 403", rec.Code)
	}

	woID := uuid.New()
	schedID := uuid.New()
	assetID := uuid.New()
	store := &fakePM{
		generateRes: pm.GenerateResult{
			Generated: []pm.GeneratedWO{{
				ScheduleID:   schedID,
				ScheduleCode: "PM-001",
				AssetID:      assetID,
				AssetCode:    "GS-001",
				WorkOrderID:  woID,
				WorkOrderNo:  "WO-20261215-ABCD1234",
				DueKey:       "date:2026-12-15",
			}},
			SkippedCount: 1,
			CheckedCount: 2,
		},
	}
	rec = servePM(t, tenantGrants(authz.PMManage), store, "POST", "/api/v1/maintenance-schedules/generate", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("pm.manage POST /generate status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if !store.generateCalled {
		t.Fatalf("expected GenerateDueWorkOrders to be called")
	}
	var resp struct {
		GeneratedCount int                 `json:"generated_count"`
		SkippedCount   int                 `json:"skipped_count"`
		CheckedCount   int                 `json:"checked_count"`
		Generated      []pmGeneratedWOJSON `json:"generated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.GeneratedCount != 1 || resp.SkippedCount != 1 || resp.CheckedCount != 2 || len(resp.Generated) != 1 || resp.Generated[0].WorkOrderID != woID {
		t.Fatalf("unexpected generate response: %+v", resp)
	}
}
