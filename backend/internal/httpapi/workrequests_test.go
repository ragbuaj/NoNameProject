package httpapi

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workrequests"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

type fakeWorkRequests struct {
	mu              sync.Mutex
	err             error
	markReadyErr    error
	rows            map[uuid.UUID]workrequests.WorkRequest
	photos          map[uuid.UUID]workrequests.Photo
	lastFilter      workrequests.ListFilter
	lastIncludeOwn  bool
	deletedPending  []uuid.UUID
	createdRequests []workrequests.CreateInput
}

func (f *fakeWorkRequests) putRequest(wr workrequests.WorkRequest) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows == nil {
		f.rows = map[uuid.UUID]workrequests.WorkRequest{}
	}
	f.rows[wr.ID] = wr
}

func (f *fakeWorkRequests) putPhoto(p workrequests.Photo) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.photos == nil {
		f.photos = map[uuid.UUID]workrequests.Photo{}
	}
	f.photos[p.ID] = p
}

func (f *fakeWorkRequests) Create(_ context.Context, actor uuid.UUID, _ authz.Scoped, in workrequests.CreateInput) (workrequests.WorkRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return workrequests.WorkRequest{}, f.err
	}
	f.createdRequests = append(f.createdRequests, in)
	now := time.Now().UTC()
	wr := workrequests.WorkRequest{
		ID:           uuid.New(),
		RequestNo:    "WR-20260401-ABCD1234",
		AssetID:      in.AssetID,
		AssetCode:    "AST-001",
		AssetName:    "Pompa Air",
		CompanyID:    companyID,
		SiteID:       uuid.New(),
		SiteName:     "Site Utama",
		Title:        in.Title,
		Description:  in.Description,
		Urgency:      in.Urgency,
		ReportedBy:   actor,
		ReporterName: "Budi",
		ReportedAt:   now,
		Status:       workrequests.StatusOpen,
		Version:      1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if f.rows == nil {
		f.rows = map[uuid.UUID]workrequests.WorkRequest{}
	}
	f.rows[wr.ID] = wr
	return wr, nil
}

func (f *fakeWorkRequests) List(_ context.Context, _ uuid.UUID, _ authz.Scoped, includeOwn bool, filter workrequests.ListFilter) ([]workrequests.WorkRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastFilter = filter
	f.lastIncludeOwn = includeOwn
	if f.err != nil {
		return nil, f.err
	}
	out := make([]workrequests.WorkRequest, 0, len(f.rows))
	for _, wr := range f.rows {
		out = append(out, wr)
	}
	return out, nil
}

func (f *fakeWorkRequests) Get(_ context.Context, _ uuid.UUID, _ authz.Scoped, includeOwn bool, id uuid.UUID) (workrequests.WorkRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastIncludeOwn = includeOwn
	if f.err != nil {
		return workrequests.WorkRequest{}, f.err
	}
	wr, ok := f.rows[id]
	if !ok {
		return workrequests.WorkRequest{}, workrequests.ErrNotFound
	}
	return wr, nil
}

func (f *fakeWorkRequests) Verify(_ context.Context, actor uuid.UUID, _ authz.Scoped, id uuid.UUID, version int32, note string) (workrequests.WorkRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return workrequests.WorkRequest{}, f.err
	}
	wr, ok := f.rows[id]
	if !ok {
		return workrequests.WorkRequest{}, workrequests.ErrNotFound
	}
	if wr.Version != version {
		return workrequests.WorkRequest{}, workrequests.ErrVersionConflict
	}
	if wr.Status != workrequests.StatusOpen {
		return workrequests.WorkRequest{}, workrequests.ErrAlreadyDecided
	}
	now := time.Now().UTC()
	wr.Status = workrequests.StatusVerified
	wr.VerifiedBy = &actor
	wr.VerifierName = "Supervisor"
	wr.VerifiedAt = &now
	wr.VerificationNote = note
	wr.Version++
	wr.UpdatedAt = now
	f.rows[id] = wr
	return wr, nil
}

func (f *fakeWorkRequests) Reject(_ context.Context, actor uuid.UUID, _ authz.Scoped, id uuid.UUID, version int32, reason string) (workrequests.WorkRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return workrequests.WorkRequest{}, f.err
	}
	wr, ok := f.rows[id]
	if !ok {
		return workrequests.WorkRequest{}, workrequests.ErrNotFound
	}
	if wr.Version != version {
		return workrequests.WorkRequest{}, workrequests.ErrVersionConflict
	}
	if wr.Status != workrequests.StatusOpen {
		return workrequests.WorkRequest{}, workrequests.ErrAlreadyDecided
	}
	now := time.Now().UTC()
	wr.Status = workrequests.StatusRejected
	wr.VerifiedBy = &actor
	wr.VerifierName = "Supervisor"
	wr.VerifiedAt = &now
	wr.RejectionReason = reason
	wr.Version++
	wr.UpdatedAt = now
	f.rows[id] = wr
	return wr, nil
}

func (f *fakeWorkRequests) CreatePhoto(_ context.Context, actor uuid.UUID, _ authz.Scoped, includeOwn bool, requestID uuid.UUID, fileName, contentType string, size int64) (workrequests.Photo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastIncludeOwn = includeOwn
	if f.err != nil {
		return workrequests.Photo{}, f.err
	}
	p := workrequests.Photo{
		ID:            uuid.New(),
		WorkRequestID: requestID,
		FileName:      fileName,
		ContentType:   contentType,
		SizeBytes:     size,
		Status:        workrequests.PhotoStatusPending,
		UploadedBy:    actor,
		CreatedAt:     time.Now().UTC(),
	}
	if f.photos == nil {
		f.photos = map[uuid.UUID]workrequests.Photo{}
	}
	f.photos[p.ID] = p
	return p, nil
}

func (f *fakeWorkRequests) GetPhoto(_ context.Context, _ uuid.UUID, _ authz.Scoped, _ bool, requestID, photoID uuid.UUID) (workrequests.Photo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return workrequests.Photo{}, f.err
	}
	p, ok := f.photos[photoID]
	if !ok || p.WorkRequestID != requestID {
		return workrequests.Photo{}, workrequests.ErrNotFound
	}
	return p, nil
}

func (f *fakeWorkRequests) MarkPhotoReady(_ context.Context, _ uuid.UUID, _ authz.Scoped, includeOwn bool, requestID, photoID uuid.UUID) (workrequests.Photo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastIncludeOwn = includeOwn
	if f.markReadyErr != nil {
		return workrequests.Photo{}, f.markReadyErr
	}
	p, ok := f.photos[photoID]
	if !ok || p.WorkRequestID != requestID {
		return workrequests.Photo{}, workrequests.ErrNotFound
	}
	p.Status = workrequests.PhotoStatusReady
	f.photos[photoID] = p
	return p, nil
}

func (f *fakeWorkRequests) DeletePendingPhoto(_ context.Context, _ uuid.UUID, _ authz.Scoped, _ bool, requestID, photoID uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedPending = append(f.deletedPending, photoID)
	p, ok := f.photos[photoID]
	if !ok || p.WorkRequestID != requestID || p.Status != workrequests.PhotoStatusPending {
		return false, nil
	}
	delete(f.photos, photoID)
	return true, nil
}

func serveWorkRequests(t *testing.T, g authz.Grants, wr *fakeWorkRequests, files storage.FileStorage, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, &fakeAttachments{}, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, wr, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, files, "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWorkRequestsRBAC(t *testing.T) {
	wr := &fakeWorkRequests{}
	files := storage.NewMemory()
	id := uuid.New()
	wr.putRequest(workrequests.WorkRequest{
		ID: id, RequestNo: "WR-1", AssetID: uuid.New(), Title: "Bocor",
		Urgency: workrequests.UrgencyHigh, Status: workrequests.StatusOpen, Version: 1,
	})

	reporter := tenantGrants(authz.DamageReportCreate)
	supervisor := tenantGrants(authz.WOCreate)
	viewer := tenantGrants(authz.WORead)

	// Reporter can create, list, get; forbidden on verify and reject.
	rec := serveWorkRequests(t, reporter, wr, files, "POST", "/api/v1/work-requests",
		`{"asset_id":"`+uuid.NewString()+`","title":"Pipa bocor"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("reporter POST create = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	rec = serveWorkRequests(t, reporter, wr, files, "GET", "/api/v1/work-requests", "")
	if rec.Code != http.StatusOK || !wr.lastIncludeOwn {
		t.Fatalf("reporter GET list = %d (includeOwn=%v), want 200 (true)", rec.Code, wr.lastIncludeOwn)
	}
	rec = serveWorkRequests(t, reporter, wr, files, "GET", "/api/v1/work-requests/"+id.String(), "")
	if rec.Code != http.StatusOK || !wr.lastIncludeOwn {
		t.Fatalf("reporter GET one = %d (includeOwn=%v), want 200 (true)", rec.Code, wr.lastIncludeOwn)
	}
	for _, action := range []string{"verify", "reject"} {
		rec = serveWorkRequests(t, reporter, wr, files, "POST", "/api/v1/work-requests/"+id.String()+"/"+action, `{"version":1,"reason":"x"}`)
		if rec.Code != http.StatusForbidden {
			t.Errorf("reporter POST %s = %d, want 403", action, rec.Code)
		}
	}

	// Supervisor (wo.create only) cannot create, can verify.
	rec = serveWorkRequests(t, supervisor, wr, files, "POST", "/api/v1/work-requests",
		`{"asset_id":"`+uuid.NewString()+`","title":"Pipa bocor"}`)
	if rec.Code != http.StatusForbidden {
		t.Errorf("supervisor POST create = %d, want 403", rec.Code)
	}
	rec = serveWorkRequests(t, supervisor, wr, files, "POST", "/api/v1/work-requests/"+id.String()+"/verify", `{"version":1,"note":"OK"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("supervisor POST verify = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}

	// Viewer (wo.read only) can list/get, cannot create/verify/reject/upload.
	rec = serveWorkRequests(t, viewer, wr, files, "GET", "/api/v1/work-requests", "")
	if rec.Code != http.StatusOK || wr.lastIncludeOwn {
		t.Errorf("viewer GET list = %d (includeOwn=%v), want 200 (false)", rec.Code, wr.lastIncludeOwn)
	}
	rec = serveWorkRequests(t, viewer, wr, files, "POST", "/api/v1/work-requests/"+id.String()+"/photos",
		`{"file_name":"a.jpg","content_type":"image/jpeg","size":100}`)
	if rec.Code != http.StatusForbidden {
		t.Errorf("viewer POST photo = %d, want 403", rec.Code)
	}
}

func TestWorkRequestsCreateAndListFilters(t *testing.T) {
	wr := &fakeWorkRequests{}
	files := storage.NewMemory()
	grants := tenantGrants(authz.DamageReportCreate, authz.WOCreate)
	assetID := uuid.New()

	// Validation error on missing fields.
	rec := serveWorkRequests(t, grants, wr, files, "POST", "/api/v1/work-requests", `{}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty create = %d, want 422", rec.Code)
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Fields["asset_id"] != "required" || errResp.Fields["title"] != "required" {
		t.Errorf("unexpected fields: %+v", errResp.Fields)
	}

	// Valid create returns 201 with non-nil photos slice and default MEDIUM urgency.
	rec = serveWorkRequests(t, grants, wr, files, "POST", "/api/v1/work-requests",
		`{"asset_id":"`+assetID.String()+`","title":"Motor panas","description":"Suhu naik"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"photos":[]`) {
		t.Errorf("expected non-nil empty photos slice in response: %s", rec.Body.String())
	}
	var created workRequestJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Urgency != workrequests.UrgencyMedium || created.Status != workrequests.StatusOpen {
		t.Errorf("got urgency=%q status=%q, want MEDIUM OPEN", created.Urgency, created.Status)
	}

	// List with filters.
	rec = serveWorkRequests(t, grants, wr, files, "GET",
		"/api/v1/work-requests?status=OPEN&urgency=HIGH&asset_id="+assetID.String()+"&q=pompa&limit=25", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list with filters = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if wr.lastFilter.Status != workrequests.StatusOpen ||
		wr.lastFilter.Urgency != workrequests.UrgencyHigh ||
		wr.lastFilter.AssetID != assetID ||
		wr.lastFilter.Query != "pompa" ||
		wr.lastFilter.Limit != 25 {
		t.Errorf("unexpected filter: %+v", wr.lastFilter)
	}

	// Invalid query params -> 400.
	rec = serveWorkRequests(t, grants, wr, files, "GET", "/api/v1/work-requests?status=BOGUS&limit=999", "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid filter = %d, want 400", rec.Code)
	}
	rec = serveWorkRequests(t, grants, wr, files, "GET", "/api/v1/work-requests?q="+strings.Repeat("a", 101), "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"q":"invalid"`) {
		t.Errorf("overlong q = %d %s, want 400 q=invalid", rec.Code, rec.Body.String())
	}
}

func TestWorkRequestsVerifyAndReject(t *testing.T) {
	files := storage.NewMemory()
	supervisor := tenantGrants(authz.WOCreate)
	id := uuid.New()

	t.Run("verify success, version conflict, already decided, busy", func(t *testing.T) {
		wr := &fakeWorkRequests{}
		wr.putRequest(workrequests.WorkRequest{
			ID: id, RequestNo: "WR-1", AssetID: uuid.New(), Title: "Rusak",
			Urgency: workrequests.UrgencyMedium, Status: workrequests.StatusOpen, Version: 1,
		})

		// Wrong version -> 409 version_conflict.
		rec := serveWorkRequests(t, supervisor, wr, files, "POST", "/api/v1/work-requests/"+id.String()+"/verify", `{"version":2}`)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"version_conflict"`) {
			t.Fatalf("version conflict = %d %s, want 409 version_conflict", rec.Code, rec.Body.String())
		}

		// Busy -> 503 with Retry-After: 1.
		wr.err = workrequests.ErrBusy
		rec = serveWorkRequests(t, supervisor, wr, files, "POST", "/api/v1/work-requests/"+id.String()+"/verify", `{"version":1}`)
		if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "1" {
			t.Fatalf("busy = %d Retry-After=%q, want 503 Retry-After=1", rec.Code, rec.Header().Get("Retry-After"))
		}
		wr.err = nil

		// Success -> 200 VERIFIED.
		rec = serveWorkRequests(t, supervisor, wr, files, "POST", "/api/v1/work-requests/"+id.String()+"/verify", `{"version":1,"note":"Valid"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("verify = %d %s, want 200", rec.Code, rec.Body.String())
		}
		var out workRequestJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.Status != workrequests.StatusVerified || out.Version != 2 || out.VerificationNote != "Valid" {
			t.Errorf("unexpected verified response: %+v", out)
		}

		// Already decided (with latest version 2) -> 409 already_decided.
		rec = serveWorkRequests(t, supervisor, wr, files, "POST", "/api/v1/work-requests/"+id.String()+"/verify", `{"version":2}`)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"already_decided"`) {
			t.Fatalf("already decided = %d %s, want 409 already_decided", rec.Code, rec.Body.String())
		}
	})

	t.Run("reject requires reason and succeeds with reason", func(t *testing.T) {
		wr := &fakeWorkRequests{}
		wr.putRequest(workrequests.WorkRequest{
			ID: id, RequestNo: "WR-2", AssetID: uuid.New(), Title: "Rusak",
			Urgency: workrequests.UrgencyLow, Status: workrequests.StatusOpen, Version: 1,
		})

		// Empty reason -> 422.
		rec := serveWorkRequests(t, supervisor, wr, files, "POST", "/api/v1/work-requests/"+id.String()+"/reject", `{"version":1,"reason":"   "}`)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"reason":"required"`) {
			t.Fatalf("empty reason = %d %s, want 422 reason=required", rec.Code, rec.Body.String())
		}

		// Valid reason -> 200 REJECTED.
		rec = serveWorkRequests(t, supervisor, wr, files, "POST", "/api/v1/work-requests/"+id.String()+"/reject", `{"version":1,"reason":"Duplikat laporan"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("reject = %d %s, want 200", rec.Code, rec.Body.String())
		}
		var out workRequestJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.Status != workrequests.StatusRejected || out.RejectionReason != "Duplikat laporan" || out.Version != 2 {
			t.Errorf("unexpected rejected response: %+v", out)
		}
	})
}

func TestWorkRequestsPhotoUploadCompleteAndDownload(t *testing.T) {
	reporter := tenantGrants(authz.DamageReportCreate)
	reqID := uuid.New()
	jpegBytes := append([]byte{0xff, 0xd8, 0xff, 0xe0}, make([]byte, 32)...)

	t.Run("rejects PDF with 422", func(t *testing.T) {
		wr := &fakeWorkRequests{}
		files := storage.NewMemory()
		rec := serveWorkRequests(t, reporter, wr, files, "POST", "/api/v1/work-requests/"+reqID.String()+"/photos",
			`{"file_name":"manual.pdf","content_type":"application/pdf","size":1024}`)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("PDF upload = %d, want 422 (%s)", rec.Code, rec.Body.String())
		}
		var errResp errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatal(err)
		}
		if errResp.Fields["content_type"] != "not_allowed" {
			t.Errorf("expected content_type=not_allowed, got %+v", errResp.Fields)
		}
	})

	t.Run("create, staging upload, ETag promote, download", func(t *testing.T) {
		wr := &fakeWorkRequests{}
		files := storage.NewMemory()

		rec := serveWorkRequests(t, reporter, wr, files, "POST", "/api/v1/work-requests/"+reqID.String()+"/photos",
			`{"file_name":"kerusakan.jpg","content_type":"image/jpeg","size":36}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create photo = %d, want 201 (%s)", rec.Code, rec.Body.String())
		}
		var resp struct {
			Photo  photoJSON  `json:"photo"`
			Upload uploadJSON `json:"upload"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Photo.Status != workrequests.PhotoStatusPending || resp.Photo.Size != 36 || resp.Upload.URL == "" {
			t.Fatalf("unexpected create photo response: %+v", resp)
		}

		// Download before READY -> 404.
		rec = serveWorkRequests(t, reporter, wr, files, "GET",
			"/api/v1/work-requests/"+reqID.String()+"/photos/"+resp.Photo.ID.String()+"/download", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("download pending = %d, want 404", rec.Code)
		}

		// Put valid JPEG bytes at staging key.
		tid := uuid.MustParse(testTenant)
		stagingKey := storage.WorkRequestPhotoStagingKey(tid, reqID, resp.Photo.ID)
		finalKey := storage.WorkRequestPhotoKey(tid, reqID, resp.Photo.ID)
		files.Put(stagingKey, "image/jpeg", jpegBytes)

		// Complete -> 200 READY, promoted to finalKey, staging deleted.
		rec = serveWorkRequests(t, reporter, wr, files, "POST",
			"/api/v1/work-requests/"+reqID.String()+"/photos/"+resp.Photo.ID.String()+"/complete", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("complete photo = %d, want 200 (%s)", rec.Code, rec.Body.String())
		}
		var done photoJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
			t.Fatal(err)
		}
		if done.Status != workrequests.PhotoStatusReady {
			t.Errorf("status = %q, want READY", done.Status)
		}
		if _, err := files.Stat(t.Context(), finalKey); err != nil {
			t.Errorf("final key not found after promote: %v", err)
		}
		if _, err := files.Stat(t.Context(), stagingKey); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("staging key should be deleted after promote, got err=%v", err)
		}

		// Download -> 200 with url, method, expires_at.
		rec = serveWorkRequests(t, reporter, wr, files, "GET",
			"/api/v1/work-requests/"+reqID.String()+"/photos/"+resp.Photo.ID.String()+"/download", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("download ready = %d, want 200 (%s)", rec.Code, rec.Body.String())
		}
		var dl struct {
			URL       string    `json:"url"`
			Method    string    `json:"method"`
			ExpiresAt time.Time `json:"expires_at"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &dl); err != nil {
			t.Fatal(err)
		}
		if dl.URL == "" || dl.Method != "GET" || dl.ExpiresAt.IsZero() {
			t.Errorf("unexpected download response: %+v", dl)
		}
	})

	t.Run("complete rejects TOCTOU swap with 409 file_changed", func(t *testing.T) {
		wr := &fakeWorkRequests{}
		mem := storage.NewMemory()
		pid := uuid.New()
		tid := uuid.MustParse(testTenant)
		stagingKey := storage.WorkRequestPhotoStagingKey(tid, reqID, pid)
		finalKey := storage.WorkRequestPhotoKey(tid, reqID, pid)

		wr.putPhoto(workrequests.Photo{
			ID: pid, WorkRequestID: reqID, FileName: "foto.jpg",
			ContentType: "image/jpeg", SizeBytes: int64(len(jpegBytes)),
			Status: workrequests.PhotoStatusPending, UploadedBy: actorID,
		})
		mem.Put(stagingKey, "image/jpeg", jpegBytes)

		swapped := &swapOnCopyStorage{
			Memory:  mem,
			swapKey: stagingKey,
			swapCT:  "image/jpeg",
			swapVal: append([]byte("<html>evil</html>"), make([]byte, len(jpegBytes)-17)...),
		}

		rec := serveWorkRequests(t, reporter, wr, swapped, "POST",
			"/api/v1/work-requests/"+reqID.String()+"/photos/"+pid.String()+"/complete", "")
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"file_changed"`) {
			t.Fatalf("TOCTOU complete = %d %s, want 409 file_changed", rec.Code, rec.Body.String())
		}
		if _, err := mem.Stat(t.Context(), finalKey); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("final key should not exist after TOCTOU failure, got err=%v", err)
		}
	})

	t.Run("complete rejects Head TOCTOU swap with 409 file_changed", func(t *testing.T) {
		wr := &fakeWorkRequests{}
		mem := storage.NewMemory()
		pid := uuid.New()
		tid := uuid.MustParse(testTenant)
		stagingKey := storage.WorkRequestPhotoStagingKey(tid, reqID, pid)
		finalKey := storage.WorkRequestPhotoKey(tid, reqID, pid)

		wr.putPhoto(workrequests.Photo{
			ID: pid, WorkRequestID: reqID, FileName: "foto.jpg",
			ContentType: "image/jpeg", SizeBytes: int64(len(jpegBytes)),
			Status: workrequests.PhotoStatusPending, UploadedBy: actorID,
		})
		mem.Put(stagingKey, "image/jpeg", jpegBytes)

		swapped := &hookedStorage{
			Memory: mem,
			onHead: func() {
				mem.Put(stagingKey, "image/jpeg", append([]byte("<html>evil</html>"), make([]byte, len(jpegBytes)-17)...))
			},
		}

		rec := serveWorkRequests(t, reporter, wr, swapped, "POST",
			"/api/v1/work-requests/"+reqID.String()+"/photos/"+pid.String()+"/complete", "")
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"file_changed"`) {
			t.Fatalf("Head TOCTOU complete = %d %s, want 409 file_changed", rec.Code, rec.Body.String())
		}
		if _, err := mem.Stat(t.Context(), finalKey); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("final key should not exist after Head TOCTOU failure, got err=%v", err)
		}
	})

	t.Run("complete cleans up staging and final keys when request already decided", func(t *testing.T) {
		wr := &fakeWorkRequests{markReadyErr: workrequests.ErrAlreadyDecided}
		mem := storage.NewMemory()
		pid := uuid.New()
		tid := uuid.MustParse(testTenant)
		stagingKey := storage.WorkRequestPhotoStagingKey(tid, reqID, pid)
		finalKey := storage.WorkRequestPhotoKey(tid, reqID, pid)

		wr.putPhoto(workrequests.Photo{
			ID: pid, WorkRequestID: reqID, FileName: "foto.jpg",
			ContentType: "image/jpeg", SizeBytes: int64(len(jpegBytes)),
			Status: workrequests.PhotoStatusPending, UploadedBy: actorID,
		})
		mem.Put(stagingKey, "image/jpeg", jpegBytes)

		rec := serveWorkRequests(t, reporter, wr, mem, "POST",
			"/api/v1/work-requests/"+reqID.String()+"/photos/"+pid.String()+"/complete", "")
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"already_decided"`) {
			t.Fatalf("already decided complete = %d %s, want 409 already_decided", rec.Code, rec.Body.String())
		}
		if _, err := mem.Stat(t.Context(), finalKey); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("final key should be deleted after ErrAlreadyDecided, got err=%v", err)
		}
		if _, err := mem.Stat(t.Context(), stagingKey); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("staging key should be deleted after ErrAlreadyDecided, got err=%v", err)
		}
	})
}

type swapOnCopyStorage struct {
	*storage.Memory
	swapKey string
	swapCT  string
	swapVal []byte
}

func (s *swapOnCopyStorage) Copy(ctx context.Context, srcKey, dstKey, ifMatchETag string) error {
	if srcKey == s.swapKey {
		s.Put(s.swapKey, s.swapCT, s.swapVal)
	}
	return s.Memory.Copy(ctx, srcKey, dstKey, ifMatchETag)
}
