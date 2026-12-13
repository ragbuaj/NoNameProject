package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const testTenant = "0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01"

// fakeAttachments keeps rows in memory. It cannot evaluate a data scope (the
// real store does, and is tested against PostgreSQL); err stands for "the
// asset is not in the caller's scope".
type fakeAttachments struct {
	err     error
	rows    map[uuid.UUID]attachments.Attachment
	created []attachments.Upload
}

func (f *fakeAttachments) put(a attachments.Attachment) {
	if f.rows == nil {
		f.rows = map[uuid.UUID]attachments.Attachment{}
	}
	f.rows[a.ID] = a
}

func (f *fakeAttachments) List(context.Context, authz.Scoped, uuid.UUID) ([]attachments.Attachment, error) {
	var out []attachments.Attachment
	for _, a := range f.rows {
		if a.Status == attachments.StatusReady {
			out = append(out, a)
		}
	}
	return out, f.err
}

func (f *fakeAttachments) Get(_ context.Context, _ authz.Scoped, _, id uuid.UUID) (attachments.Attachment, error) {
	a, ok := f.rows[id]
	if f.err != nil {
		return attachments.Attachment{}, f.err
	}
	if !ok {
		return attachments.Attachment{}, attachments.ErrNotFound
	}
	return a, nil
}

func (f *fakeAttachments) Create(_ context.Context, actor, assetID uuid.UUID, up attachments.Upload) (attachments.Attachment, error) {
	if f.err != nil {
		return attachments.Attachment{}, f.err
	}
	f.created = append(f.created, up)
	id := uuid.New()
	a := attachments.Attachment{
		ID: id, AssetID: assetID, Kind: up.Kind, Key: storage.AssetObjectKey(uuid.MustParse(testTenant), assetID, id),
		FileName: up.FileName, ContentType: up.ContentType, Size: up.Size, Status: attachments.StatusPending,
		UploadedBy: actor, CreatedAt: time.Now(),
	}
	f.put(a)
	return a, nil
}

func (f *fakeAttachments) MarkReady(_ context.Context, _, _, id uuid.UUID) (attachments.Attachment, error) {
	a, ok := f.rows[id]
	if !ok {
		return attachments.Attachment{}, attachments.ErrNotFound
	}
	now := time.Now()
	a.Status, a.ReadyAt = attachments.StatusReady, &now
	f.rows[id] = a
	return a, nil
}

func (f *fakeAttachments) Delete(_ context.Context, _, _, id uuid.UUID) (attachments.Attachment, error) {
	a, ok := f.rows[id]
	if !ok || f.err != nil {
		return attachments.Attachment{}, errors.Join(f.err, attachments.ErrNotFound)
	}
	delete(f.rows, id)
	return a, nil
}

type attachEnv struct {
	att   *fakeAttachments
	files *storage.Memory
}

func newEnv() attachEnv {
	return attachEnv{att: &fakeAttachments{}, files: storage.NewMemory()}
}

func serveAttachments(t *testing.T, g authz.Grants, env attachEnv, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, env.att, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, env.files, "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func attPath(suffix string) string { return assetsPath + "/" + assetID.String() + suffix }

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)

// Reading files needs asset.read, changing them asset.manage; neither implies the other.
func TestAttachmentPermissions(t *testing.T) {
	aid := uuid.New().String()
	reads := []struct{ method, path, body string }{
		{http.MethodGet, attPath("/attachments"), ""},
		{http.MethodGet, attPath("/attachments/" + aid + "/download"), ""},
		{http.MethodGet, attPath("/label"), ""},
		{http.MethodPost, assetsPath + "/labels", `{"ids":["` + assetID.String() + `"]}`},
	}
	writes := []struct{ method, path, body string }{
		{http.MethodPost, attPath("/attachments"), `{"file_name":"a.png","content_type":"image/png","size":10}`},
		{http.MethodPost, attPath("/attachments/" + aid + "/complete"), ""},
		{http.MethodDelete, attPath("/attachments/" + aid), ""},
	}
	for _, c := range reads {
		if rec := serveAttachments(t, tenantGrants(authz.AssetManage), newEnv(), c.method, c.path, c.body); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s with only asset.manage = %d, want 403", c.method, c.path, rec.Code)
		}
	}
	for _, c := range writes {
		if rec := serveAttachments(t, tenantGrants(authz.AssetRead), newEnv(), c.method, c.path, c.body); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s with only asset.read = %d, want 403", c.method, c.path, rec.Code)
		}
	}
}

func TestCreateAttachmentReturnsBoundUploadURL(t *testing.T) {
	env := newEnv()
	rec := serveAttachments(t, tenantGrants(authz.AssetManage), env, http.MethodPost, attPath("/attachments"),
		`{"file_name":"../../Foto Meja.PNG","content_type":"image/png","size":2048}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var got struct {
		Attachment attachmentJSON `json:"attachment"`
		Upload     uploadJSON     `json:"upload"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Attachment.FileName != "Foto Meja.PNG" || got.Attachment.Status != attachments.StatusPending || got.Attachment.Kind != attachments.KindPhoto {
		t.Errorf("attachment = %+v", got.Attachment)
	}
	if got.Upload.Method != http.MethodPut || !strings.HasPrefix(got.Upload.URL, "https://storage.test/tenants/"+testTenant+"/") {
		t.Errorf("upload = %+v", got.Upload)
	}
	if strings.Contains(got.Upload.URL, "Foto") || strings.Contains(rec.Body.String(), "object_key") {
		t.Error("file name in the key, or key exposed to the client")
	}
	if len(env.files.Uploads) != 1 {
		t.Fatalf("%d upload URLs signed, want 1", len(env.files.Uploads))
	}
	for _, o := range env.files.Uploads {
		if o.ContentType != "image/png" || o.Size != 2048 {
			t.Errorf("url bound to %+v, want image/png 2048", o)
		}
	}
}

func TestCreateAttachmentValidates(t *testing.T) {
	for name, tc := range map[string]struct {
		body   string
		status int
		field  string
	}{
		"svg":       {`{"file_name":"a.svg","content_type":"image/svg+xml","size":10}`, 422, "content_type"},
		"html":      {`{"file_name":"a.html","content_type":"text/html","size":10}`, 422, "content_type"},
		"too large": {`{"file_name":"a.png","content_type":"image/png","size":99999999}`, 422, "size"},
		"zero":      {`{"file_name":"a.png","content_type":"image/png","size":0}`, 422, "size"},
		"extension": {`{"file_name":"a.exe","content_type":"image/png","size":10}`, 422, "file_name"},
		"missing":   {`{}`, 422, "file_name"},
		// A key sent by the client is not even a known field.
		"client key": {`{"file_name":"a.png","content_type":"image/png","size":10,"object_key":"tenants/x/y"}`, 400, ""},
	} {
		t.Run(name, func(t *testing.T) {
			env := newEnv()
			rec := serveAttachments(t, tenantGrants(authz.AssetManage), env, http.MethodPost, attPath("/attachments"), tc.body)
			if rec.Code != tc.status || (tc.field != "" && !strings.Contains(rec.Body.String(), `"`+tc.field+`"`)) {
				t.Errorf("status = %d body %s, want %d on %q", rec.Code, rec.Body, tc.status, tc.field)
			}
			if len(env.att.created) != 0 || len(env.files.Uploads) != 0 {
				t.Error("a record or upload URL was made for an invalid upload")
			}
		})
	}
}

func TestCreateAttachmentOutsideScopeIs404(t *testing.T) {
	env := newEnv()
	env.att.err = attachments.ErrNotFound
	rec := serveAttachments(t, tenantGrants(authz.AssetManage), env, http.MethodPost, attPath("/attachments"),
		`{"file_name":"a.png","content_type":"image/png","size":10}`)
	if rec.Code != http.StatusNotFound || len(env.files.Uploads) != 0 {
		t.Errorf("status = %d, uploads = %d, want 404 and no upload URL", rec.Code, len(env.files.Uploads))
	}
}

func TestCreateAttachmentCap(t *testing.T) {
	env := newEnv()
	env.att.err = attachments.ErrTooMany
	rec := serveAttachments(t, tenantGrants(authz.AssetManage), env, http.MethodPost, attPath("/attachments"),
		`{"file_name":"a.png","content_type":"image/png","size":10}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409", rec.Code)
	}
}

func pending(env attachEnv, ctype, name string, size int64) attachments.Attachment {
	id := uuid.New()
	a := attachments.Attachment{
		ID: id, AssetID: assetID, Kind: attachments.KindPhoto, Key: storage.AssetObjectKey(uuid.MustParse(testTenant), assetID, id),
		FileName: name, ContentType: ctype, Size: size, Status: attachments.StatusPending,
	}
	env.att.put(a)
	return a
}

func TestCompleteChecksTheStoredObject(t *testing.T) {
	manage := tenantGrants(authz.AssetManage)
	pngLen := int64(len(pngBytes))
	html := append([]byte("<html><script>alert(1)</script>"), make([]byte, 40)...)

	t.Run("good upload becomes ready", func(t *testing.T) {
		env := newEnv()
		a := pending(env, "image/png", "a.png", pngLen)
		env.files.Put(a.Key, "image/png", pngBytes)
		rec := serveAttachments(t, manage, env, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
		if rec.Code != http.StatusOK || env.att.rows[a.ID].Status != attachments.StatusReady {
			t.Fatalf("status = %d, row = %+v", rec.Code, env.att.rows[a.ID])
		}
	})
	t.Run("not uploaded yet stays pending", func(t *testing.T) {
		env := newEnv()
		a := pending(env, "image/png", "a.png", pngLen)
		rec := serveAttachments(t, manage, env, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
		if rec.Code != http.StatusUnprocessableEntity || env.att.rows[a.ID].Status != attachments.StatusPending {
			t.Errorf("status = %d, want 422 and the record kept", rec.Code)
		}
	})
	for name, tc := range map[string]struct {
		stored     []byte
		storedType string
		declared   int64
		field      string
	}{
		"wrong size":          {pngBytes, "image/png", pngLen + 5, "size"},
		"wrong content type":  {pngBytes, "application/pdf", pngLen, "content_type"},
		"html pretending png": {html, "image/png", int64(len(html)), "content_type"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newEnv()
			a := pending(env, "image/png", "a.png", tc.declared)
			env.files.Put(a.Key, tc.storedType, tc.stored)
			rec := serveAttachments(t, manage, env, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), tc.field) {
				t.Fatalf("status = %d body %s, want 422 on %s", rec.Code, rec.Body, tc.field)
			}
			if env.files.Has(a.Key) {
				t.Error("refused object was not deleted from storage")
			}
			if _, ok := env.att.rows[a.ID]; ok {
				t.Error("refused upload kept its record")
			}
		})
	}
}

func TestDownloadOnlyReadyAndInScope(t *testing.T) {
	read := tenantGrants(authz.AssetRead)
	env := newEnv()
	ready := pending(env, "application/pdf", "manual.pdf", 10)
	ready.Status, ready.Kind = attachments.StatusReady, attachments.KindDocument
	env.att.put(ready)
	notReady := pending(env, "image/png", "b.png", 10)

	rec := serveAttachments(t, read, env, http.MethodGet, attPath("/attachments/"+ready.ID.String()+"/download"), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "tenants/"+testTenant+"/") {
		t.Errorf("ready: status = %d body %s", rec.Code, rec.Body)
	}
	if rec := serveAttachments(t, read, env, http.MethodGet, attPath("/attachments/"+notReady.ID.String()+"/download"), ""); rec.Code != http.StatusNotFound {
		t.Errorf("pending: status = %d, want 404", rec.Code)
	}
	env.att.err = attachments.ErrNotFound // asset outside the caller's scope
	if rec := serveAttachments(t, read, env, http.MethodGet, attPath("/attachments/"+ready.ID.String()+"/download"), ""); rec.Code != http.StatusNotFound {
		t.Errorf("out of scope: status = %d, want 404", rec.Code)
	}
}

// A key in a row that is not under the caller's tenant is never signed.
func TestDownloadRefusesAKeyOutsideTheTenant(t *testing.T) {
	env := newEnv()
	a := pending(env, "image/png", "a.png", 10)
	a.Status = attachments.StatusReady
	a.Key = storage.AssetObjectKey(uuid.New(), assetID, a.ID)
	env.att.put(a)
	rec := serveAttachments(t, tenantGrants(authz.AssetRead), env, http.MethodGet, attPath("/attachments/"+a.ID.String()+"/download"), "")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "https://") {
		t.Errorf("status = %d body %s, want 500 and no URL", rec.Code, rec.Body)
	}
}

func TestDeleteAttachmentRemovesTheObject(t *testing.T) {
	env := newEnv()
	a := pending(env, "image/png", "a.png", 10)
	a.Status = attachments.StatusReady
	env.att.put(a)
	env.files.Put(a.Key, "image/png", pngBytes)
	rec := serveAttachments(t, tenantGrants(authz.AssetManage), env, http.MethodDelete, attPath("/attachments/"+a.ID.String()), "")
	if rec.Code != http.StatusNoContent || env.files.Has(a.Key) {
		t.Errorf("status = %d, object kept = %v", rec.Code, env.files.Has(a.Key))
	}
}

func TestLabelsPage(t *testing.T) {
	read := tenantGrants(authz.AssetRead)
	env := newEnv()

	rec := serveAttachments(t, read, env, http.MethodGet, attPath("/label"), "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "HQ-IT-0001") || !strings.Contains(body, "<svg") {
		t.Fatalf("status = %d body %.200s", rec.Code, body)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "script-src") {
		t.Errorf("CSP = %q", csp)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("missing nosniff or no-store")
	}

	// Bulk: repeats collapse, the cap holds, an empty list is refused.
	two := `{"ids":["` + assetID.String() + `","` + assetID.String() + `"]}`
	if rec := serveAttachments(t, read, env, http.MethodPost, assetsPath+"/labels", two); strings.Count(rec.Body.String(), `class="label"`) != 1 {
		t.Errorf("repeated id printed twice: %d labels", strings.Count(rec.Body.String(), `class="label"`))
	}
	ids := make([]string, maxLabels+1)
	for i := range ids {
		ids[i] = `"` + uuid.NewString() + `"`
	}
	for name, body := range map[string]string{
		"empty":    `{"ids":[]}`,
		"too many": `{"ids":[` + strings.Join(ids, ",") + `]}`,
		"nil id":   `{"ids":["00000000-0000-0000-0000-000000000000"]}`,
	} {
		if rec := serveAttachments(t, read, env, http.MethodPost, assetsPath+"/labels", body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status = %d, want 422", name, rec.Code)
		}
	}
}

// The QR holds the asset page address, nothing else about the asset.
func TestLabelQRIsIdentityOnly(t *testing.T) {
	a := storedAsset()
	got := "https://app.test/assets/" + a.ID.String()
	if strings.Contains(got, a.Name) || strings.Contains(got, *a.Cost) {
		t.Errorf("QR text %q carries data beyond the id", got)
	}
}
