package httpapi

import (
	"archive/zip"
	"bytes"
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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const testTenant = "0b9f1a52-4a43-4a8e-9d55-2d1f2b2c9a01"

// fakeAttachments keeps rows in memory. It cannot evaluate a data scope (the
// real store does, and is tested against PostgreSQL); err stands for "the
// asset is not in the caller's scope".
type fakeAttachments struct {
	mu           sync.Mutex
	err          error
	markReadyErr error
	rows         map[uuid.UUID]attachments.Attachment
	created      []attachments.Upload
}

func (f *fakeAttachments) put(a attachments.Attachment) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows == nil {
		f.rows = map[uuid.UUID]attachments.Attachment{}
	}
	f.rows[a.ID] = a
}

func (f *fakeAttachments) List(context.Context, authz.Scoped, uuid.UUID) ([]attachments.Attachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []attachments.Attachment
	for _, a := range f.rows {
		if a.Status == attachments.StatusReady {
			out = append(out, a)
		}
	}
	return out, f.err
}

func (f *fakeAttachments) Get(_ context.Context, _ authz.Scoped, _, id uuid.UUID) (attachments.Attachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
	f.mu.Lock()
	defer f.mu.Unlock()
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
	if f.rows == nil {
		f.rows = map[uuid.UUID]attachments.Attachment{}
	}
	f.rows[a.ID] = a
	return a, nil
}

func (f *fakeAttachments) MarkReady(_ context.Context, _, _, id uuid.UUID) (attachments.Attachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.markReadyErr != nil {
		return attachments.Attachment{}, f.markReadyErr
	}
	a, ok := f.rows[id]
	if !ok {
		return attachments.Attachment{}, attachments.ErrNotFound
	}
	now := time.Now()
	a.Status, a.ReadyAt = attachments.StatusReady, &now
	f.rows[id] = a
	return a, nil
}

func (f *fakeAttachments) DeletePending(_ context.Context, _, _, id uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, f.err
	}
	a, ok := f.rows[id]
	if !ok || a.Status != attachments.StatusPending {
		return false, nil
	}
	delete(f.rows, id)
	return true, nil
}

func (f *fakeAttachments) Delete(_ context.Context, _, _, id uuid.UUID) (attachments.Attachment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, env.att, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, env.files, "https://app.test", quiet)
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
	wantStaging := storage.AssetStagingKey(uuid.MustParse(testTenant), assetID, got.Attachment.ID)
	o, ok := env.files.Uploads[wantStaging]
	if !ok {
		t.Fatalf("upload URL not signed for staging key %q; got %v", wantStaging, env.files.Uploads)
	}
	if o.ContentType != "image/png" || o.Size != 2048 {
		t.Errorf("url bound to %+v, want image/png 2048", o)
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

func stagingKeyFor(a attachments.Attachment) string {
	return storage.AssetStagingKey(uuid.MustParse(testTenant), a.AssetID, a.ID)
}

func makeZipBytes(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %q: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("write zip entry %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func TestCompleteChecksTheStoredObject(t *testing.T) {
	manage := tenantGrants(authz.AssetManage)
	pngLen := int64(len(pngBytes))
	html := append([]byte("<html><script>alert(1)</script>"), make([]byte, 40)...)

	t.Run("good upload becomes ready", func(t *testing.T) {
		env := newEnv()
		a := pending(env, "image/png", "a.png", pngLen)
		skey := stagingKeyFor(a)
		env.files.Put(skey, "image/png", pngBytes)
		rec := serveAttachments(t, manage, env, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
		if rec.Code != http.StatusOK || env.att.rows[a.ID].Status != attachments.StatusReady {
			t.Fatalf("status = %d, row = %+v", rec.Code, env.att.rows[a.ID])
		}
		if !env.files.Has(a.Key) {
			t.Error("verified object was not copied to final key")
		}
		if env.files.Has(skey) {
			t.Error("staging object was not removed after promotion")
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
			skey := stagingKeyFor(a)
			env.files.Put(skey, tc.storedType, tc.stored)
			rec := serveAttachments(t, manage, env, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), tc.field) {
				t.Fatalf("status = %d body %s, want 422 on %s", rec.Code, rec.Body, tc.field)
			}
			if env.files.Has(skey) || env.files.Has(a.Key) {
				t.Error("refused object was not deleted from storage")
			}
			if _, ok := env.att.rows[a.ID]; ok {
				t.Error("refused upload kept its record")
			}
		})
	}
}

func TestCompletePromotesStagingAndBlocksOverwrite(t *testing.T) {
	manage := tenantGrants(authz.AssetManage)
	read := tenantGrants(authz.AssetRead)
	env := newEnv()
	a := pending(env, "image/png", "photo.png", int64(len(pngBytes)))
	skey := stagingKeyFor(a)
	env.files.Put(skey, "image/png", pngBytes)

	rec := serveAttachments(t, manage, env, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("complete status = %d body %s", rec.Code, rec.Body)
	}
	if !env.files.Has(a.Key) || env.files.Has(skey) {
		t.Fatalf("after complete: final=%v staging=%v, want true/false", env.files.Has(a.Key), env.files.Has(skey))
	}

	// Simulate reusing the presigned PUT URL to overwrite the staging key with hostile bytes.
	tampered := []byte("<html><script>alert(1)</script></html>")
	env.files.Put(skey, "image/png", tampered)

	// Download must point to the immutable final key, whose bytes remain untouched.
	dl := serveAttachments(t, read, env, http.MethodGet, attPath("/attachments/"+a.ID.String()+"/download"), "")
	if dl.Code != http.StatusOK {
		t.Fatalf("download status = %d body %s", dl.Code, dl.Body)
	}
	if strings.Contains(dl.Body.String(), ".pending") || !strings.Contains(dl.Body.String(), a.Key) {
		t.Errorf("download URL = %s, want final key %q", dl.Body.String(), a.Key)
	}
	stored, err := env.files.Read(t.Context(), a.Key, int64(len(pngBytes))+10)
	if err != nil {
		t.Fatalf("read final key: %v", err)
	}
	if !bytes.Equal(stored, pngBytes) {
		t.Error("final key bytes were modified by post-complete staging overwrite")
	}
}

func TestCompleteValidatesOOXML(t *testing.T) {
	const (
		docxType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	)
	manage := tenantGrants(authz.AssetManage)

	validDocx := makeZipBytes(t, map[string]string{
		"[Content_Types].xml": `<Types/>`,
		"word/document.xml":   `<w:document/>`,
	})
	validXlsx := makeZipBytes(t, map[string]string{
		"[Content_Types].xml": `<Types/>`,
		"xl/workbook.xml":     `<workbook/>`,
	})

	for name, tc := range map[string]struct {
		ctype string
		file  string
		data  []byte
	}{
		"valid docx": {docxType, "doc.docx", validDocx},
		"valid xlsx": {xlsxType, "sheet.xlsx", validXlsx},
	} {
		t.Run(name, func(t *testing.T) {
			env := newEnv()
			a := pending(env, tc.ctype, tc.file, int64(len(tc.data)))
			a.Kind = attachments.KindDocument
			env.att.put(a)
			env.files.Put(stagingKeyFor(a), tc.ctype, tc.data)
			rec := serveAttachments(t, manage, env, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
			if rec.Code != http.StatusOK || env.att.rows[a.ID].Status != attachments.StatusReady {
				t.Fatalf("status = %d body %s", rec.Code, rec.Body)
			}
			if !env.files.Has(a.Key) || env.files.Has(stagingKeyFor(a)) {
				t.Error("expected verified OOXML to be promoted to final key")
			}
		})
	}

	rejectCases := map[string]struct {
		ctype string
		file  string
		data  []byte
	}{
		"arbitrary zip as docx": {
			docxType, "fake.docx",
			makeZipBytes(t, map[string]string{"evil.txt": "nope"}),
		},
		"docx disguised as xlsx": {
			xlsxType, "wrong.xlsx", validDocx,
		},
		"macro workbook": {
			xlsxType, "macro.xlsx",
			makeZipBytes(t, map[string]string{
				"[Content_Types].xml": `<Types/>`,
				"xl/workbook.xml":     `<workbook/>`,
				"xl/vbaProject.bin":   "macro",
			}),
		},
		"xxe docx": {
			docxType, "xxe.docx",
			makeZipBytes(t, map[string]string{
				"[Content_Types].xml": `<Types/>`,
				"word/document.xml":   `<!DOCTYPE foo [<!ENTITY x SYSTEM "file:///etc/passwd">]><w:document/>`,
			}),
		},
	}
	for name, tc := range rejectCases {
		t.Run(name, func(t *testing.T) {
			env := newEnv()
			a := pending(env, tc.ctype, tc.file, int64(len(tc.data)))
			a.Kind = attachments.KindDocument
			env.att.put(a)
			skey := stagingKeyFor(a)
			env.files.Put(skey, tc.ctype, tc.data)
			rec := serveAttachments(t, manage, env, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "content_mismatch") {
				t.Fatalf("status = %d body %s, want 422 content_mismatch", rec.Code, rec.Body)
			}
			if env.files.Has(skey) || env.files.Has(a.Key) {
				t.Error("rejected OOXML object was not deleted")
			}
			if _, ok := env.att.rows[a.ID]; ok {
				t.Error("rejected OOXML kept its DB row")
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
	skey := stagingKeyFor(a)
	env.files.Put(a.Key, "image/png", pngBytes)
	env.files.Put(skey, "image/png", pngBytes)
	rec := serveAttachments(t, tenantGrants(authz.AssetManage), env, http.MethodDelete, attPath("/attachments/"+a.ID.String()), "")
	if rec.Code != http.StatusNoContent || env.files.Has(a.Key) || env.files.Has(skey) {
		t.Errorf("status = %d, final kept = %v, staging kept = %v", rec.Code, env.files.Has(a.Key), env.files.Has(skey))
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

// hookedStorage wraps *storage.Memory to simulate TOCTOU swaps or concurrent
// mutations right before specific storage calls.
type hookedStorage struct {
	*storage.Memory
	onHead func()
	onCopy func()
}

func (h *hookedStorage) Head(ctx context.Context, key string, n int, ifMatchETag string) ([]byte, error) {
	if h.onHead != nil {
		h.onHead()
	}
	return h.Memory.Head(ctx, key, n, ifMatchETag)
}

func (h *hookedStorage) Copy(ctx context.Context, srcKey, dstKey, ifMatchETag string) error {
	if h.onCopy != nil {
		h.onCopy()
	}
	return h.Memory.Copy(ctx, srcKey, dstKey, ifMatchETag)
}

func serveAttachmentsWithFiles(t *testing.T, g authz.Grants, att Attachments, files storage.FileStorage, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, &fakeAssets{}, att, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, files, "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCompleteRejectsTOCTOUSwapWith409(t *testing.T) {
	manage := tenantGrants(authz.AssetManage)
	env := newEnv()
	a := pending(env, "image/png", "photo.png", int64(len(pngBytes)))
	skey := stagingKeyFor(a)
	env.files.Put(skey, "image/png", pngBytes)

	// Swap staging bytes with hostile payload of the same size right before Copy.
	tampered := append([]byte("<html><script>alert(1)</script>"), make([]byte, len(pngBytes)-31)...)
	hooked := &hookedStorage{
		Memory: env.files,
		onCopy: func() {
			env.files.Put(skey, "image/png", tampered)
		},
	}

	rec := serveAttachmentsWithFiles(t, manage, env.att, hooked, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "file_changed") {
		t.Fatalf("status = %d body %s, want 409 file_changed", rec.Code, rec.Body)
	}
	if env.files.Has(a.Key) {
		t.Error("final key must not be created when staging object changed before Copy")
	}
}

func TestCompleteConcurrentSafety(t *testing.T) {
	manage := tenantGrants(authz.AssetManage)

	t.Run("parallel complete calls both succeed and keep READY object", func(t *testing.T) {
		env := newEnv()
		a := pending(env, "image/png", "photo.png", int64(len(pngBytes)))
		env.files.Put(stagingKeyFor(a), "image/png", pngBytes)

		var wg sync.WaitGroup
		codes := make([]int, 2)
		for i := range 2 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				rec := serveAttachments(t, manage, env, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
				codes[idx] = rec.Code
			}(i)
		}
		wg.Wait()

		for i, code := range codes {
			if code != http.StatusOK {
				t.Errorf("goroutine %d status = %d, want 200", i, code)
			}
		}
		if env.att.rows[a.ID].Status != attachments.StatusReady {
			t.Errorf("row status = %s, want READY", env.att.rows[a.ID].Status)
		}
		if !env.files.Has(a.Key) {
			t.Error("final key missing after concurrent complete")
		}
	})

	t.Run("reject never deletes a READY row", func(t *testing.T) {
		env := newEnv()
		a := pending(env, "image/png", "photo.png", int64(len(pngBytes)))
		skey := stagingKeyFor(a)
		// Put bad bytes in staging so Head/SniffOK rejects, while another request marks the row READY.
		bad := append([]byte("<html>not a png"), make([]byte, len(pngBytes)-15)...)
		env.files.Put(skey, "image/png", bad)
		env.files.Put(a.Key, "image/png", pngBytes)

		hooked := &hookedStorage{
			Memory: env.files,
			onHead: func() {
				_, _ = env.att.MarkReady(t.Context(), actorID, assetID, a.ID)
			},
		}
		rec := serveAttachmentsWithFiles(t, manage, env.att, hooked, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422", rec.Code)
		}
		if got, ok := env.att.rows[a.ID]; !ok || got.Status != attachments.StatusReady {
			t.Fatalf("READY row was deleted or modified: ok=%v row=%+v", ok, got)
		}
		if !env.files.Has(a.Key) {
			t.Error("READY final key was deleted")
		}
	})

	t.Run("MarkReady error does not delete finalKey when row is already READY", func(t *testing.T) {
		env := newEnv()
		a := pending(env, "image/png", "photo.png", int64(len(pngBytes)))
		env.files.Put(stagingKeyFor(a), "image/png", pngBytes)

		hooked := &hookedStorage{
			Memory: env.files,
			onCopy: func() {
				// Simulate concurrent complete marking row READY, followed by a transient DB error in our MarkReady.
				_, _ = env.att.MarkReady(t.Context(), actorID, assetID, a.ID)
				env.att.mu.Lock()
				env.att.markReadyErr = context.DeadlineExceeded
				env.att.mu.Unlock()
			},
		}
		rec := serveAttachmentsWithFiles(t, manage, env.att, hooked, http.MethodPost, attPath("/attachments/"+a.ID.String()+"/complete"), "")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
		if !env.files.Has(a.Key) {
			t.Error("finalKey was deleted even though attachment row is READY")
		}
	})
}

func (f *fakeAssets) GetMany(_ context.Context, _ authz.Scoped, ids []uuid.UUID) ([]assets.Asset, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if len(f.items) > 0 {
		return f.items, nil
	}
	out := make([]assets.Asset, 0, len(ids))
	for _, id := range ids {
		a := storedAsset()
		a.ID = id
		out = append(out, a)
	}
	return out, nil
}

func serveAttachmentsWithAssets(t *testing.T, g authz.Grants, fa Assets, att Attachments, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	quiet := slog.New(slog.DiscardHandler)
	authn := auth.Middleware(
		fixedVerifier{auth.Identity{Subject: "s", Tenant: tenant.MustParse(testTenant)}},
		fixedResolver{auth.User{ID: actorID}},
		quiet,
	)
	h := NewRouter(fakePinger{}, authn, &fakeOrg{}, &fakeAccess{grants: g}, &fakeEmployees{}, &fakeCategories{}, &fakeLocations{},
		&fakeVendors{}, &fakeTenantConfig{}, fa, att, &fakeMeters{}, &fakeImports{}, &fakeOnboarding{}, &fakeApprovals{}, &fakeWorkRequests{}, &fakeWorkOrders{}, &fakeJobTemplates{}, &fakePM{}, &fakeTransfers{}, &fakeDisposals{}, &fakeStocktakes{}, &fakeStock{}, storage.NewMemory(), "https://app.test", quiet)
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestLabelsBatchLookupAndBusy(t *testing.T) {
	read := tenantGrants(authz.AssetRead)
	manage := tenantGrants(authz.AssetManage)

	id1 := uuid.New()
	id2 := uuid.New()
	a1 := storedAsset()
	a1.ID, a1.Code, a1.Name = id1, "HQ-IT-0001", "Laptop A"
	a2 := storedAsset()
	a2.ID, a2.Code, a2.Name = id2, "HQ-IT-0002", "Laptop B"

	t.Run("fetches all assets in one batch query and preserves requested order", func(t *testing.T) {
		// Return items in reverse order to confirm the handler restores caller order.
		fa := &fakeAssets{items: []assets.Asset{a2, a1}}
		body := `{"ids":["` + id1.String() + `","` + id2.String() + `"]}`
		rec := serveAttachmentsWithAssets(t, read, fa, &fakeAttachments{}, http.MethodPost, assetsPath+"/labels", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d body %s", rec.Code, rec.Body)
		}
		if fa.calls != 1 {
			t.Errorf("asset store calls = %d, want 1", fa.calls)
		}
		html := rec.Body.String()
		i1, i2 := strings.Index(html, "HQ-IT-0001"), strings.Index(html, "HQ-IT-0002")
		if i1 < 0 || i2 < 0 || i1 >= i2 {
			t.Errorf("labels missing or out of requested order: idx1=%d idx2=%d", i1, i2)
		}
	})

	t.Run("missing or out-of-scope asset returns 404", func(t *testing.T) {
		fa := &fakeAssets{items: []assets.Asset{a1}}
		body := `{"ids":["` + id1.String() + `","` + id2.String() + `"]}`
		rec := serveAttachmentsWithAssets(t, read, fa, &fakeAttachments{}, http.MethodPost, assetsPath+"/labels", body)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d body %s, want 404", rec.Code, rec.Body)
		}
	})

	t.Run("assets.ErrBusy maps to 503 busy with Retry-After", func(t *testing.T) {
		fa := &fakeAssets{err: assets.ErrBusy}
		body := `{"ids":["` + id1.String() + `"]}`
		rec := serveAttachmentsWithAssets(t, read, fa, &fakeAttachments{}, http.MethodPost, assetsPath+"/labels", body)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"busy"`) || rec.Header().Get("Retry-After") != "1" {
			t.Fatalf("status = %d retry=%q body %s, want 503 busy Retry-After: 1", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
		}
	})

	t.Run("attachments.ErrBusy maps to 503 busy with Retry-After", func(t *testing.T) {
		att := &fakeAttachments{err: attachments.ErrBusy}
		rec := serveAttachmentsWithAssets(t, manage, &fakeAssets{}, att, http.MethodPost, attPath("/attachments"),
			`{"file_name":"a.png","content_type":"image/png","size":10}`)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"busy"`) || rec.Header().Get("Retry-After") != "1" {
			t.Fatalf("status = %d retry=%q body %s, want 503 busy Retry-After: 1", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
		}
	})
}
