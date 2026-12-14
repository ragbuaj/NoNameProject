package storage

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAssetObjectKeyHasTenantPrefixAndNoFileName(t *testing.T) {
	tn, a, id := uuid.New(), uuid.New(), uuid.New()
	key := AssetObjectKey(tn, a, id)
	if !strings.HasPrefix(key, "tenants/"+tn.String()+"/") {
		t.Fatalf("key %q lacks the tenant prefix", key)
	}
	if err := CheckKey(tn, key); err != nil {
		t.Fatalf("own key refused: %v", err)
	}
}

func TestCheckKeyRefusesForeignAndEvilKeys(t *testing.T) {
	tn, other := uuid.New(), uuid.New()
	good := AssetObjectKey(tn, uuid.New(), uuid.New())
	for name, key := range map[string]string{
		"other tenant":   AssetObjectKey(other, uuid.New(), uuid.New()),
		"no prefix":      "assets/x",
		"traversal":      "tenants/" + tn.String() + "/../" + other.String() + "/x",
		"dot segment":    "tenants/" + tn.String() + "/./x",
		"empty segment":  "tenants/" + tn.String() + "//x",
		"empty rest":     "tenants/" + tn.String() + "/",
		"backslash":      "tenants/" + tn.String() + "/a\b",
		"space":          good + " x",
		"control":        good + "\n",
		"non ascii":      good + "é",
		"prefix lookalk": strings.Replace(good, "tenants/", "tenants/x", 1),
		"too long":       good + "/" + strings.Repeat("a", 600),
	} {
		if err := CheckKey(tn, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%s: err = %v, want ErrInvalidKey", name, err)
		}
	}
}

func TestPresignedUploadSignsTypeAndSize(t *testing.T) {
	s := NewS3(S3Config{
		Endpoint: "http://localhost:9000", PublicEndpoint: "https://files.example.test", Region: "us-east-1",
		Bucket: "b", AccessKey: "k", SecretKey: "s", PathStyle: true,
	})
	p, err := s.PresignUpload(t.Context(), "tenants/x/y", UploadOptions{ContentType: "image/png", Size: 1234})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "files.example.test" || !strings.HasPrefix(u.Path, "/b/tenants/x/y") {
		t.Errorf("url = %s, want public host, path style", p.URL)
	}
	signed := u.Query().Get("X-Amz-SignedHeaders")
	for _, h := range []string{"content-length", "content-type"} {
		if !strings.Contains(signed, h) {
			t.Errorf("signed headers %q lack %s: type and size would not be enforced", signed, h)
		}
	}
	if u.Query().Get("X-Amz-Expires") != "300" {
		t.Errorf("expires = %s, want 300", u.Query().Get("X-Amz-Expires"))
	}
	if p.Method != "PUT" || p.Headers["Content-Type"] != "image/png" {
		t.Errorf("method/headers = %s %v", p.Method, p.Headers)
	}
}

func TestPresignedDownloadForcesDisposition(t *testing.T) {
	s := NewS3(S3Config{Endpoint: "http://localhost:9000", Region: "us-east-1", Bucket: "b", AccessKey: "k", SecretKey: "s", PathStyle: true})
	p, err := s.PresignDownload(t.Context(), "tenants/x/y", DownloadOptions{ContentType: "application/pdf", Disposition: "attachment", FileName: "laporan servis.pdf"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(p.URL)
	if got := u.Query().Get("response-content-disposition"); !strings.HasPrefix(got, "attachment;") || !strings.Contains(got, "laporan servis.pdf") {
		t.Errorf("disposition = %q", got)
	}
	if u.Query().Get("response-content-type") != "application/pdf" || u.Query().Get("X-Amz-Expires") != "60" {
		t.Errorf("query = %v", u.Query())
	}
}

func TestAssetStagingKey(t *testing.T) {
	tn, a, id := uuid.New(), uuid.New(), uuid.New()
	finalKey := AssetObjectKey(tn, a, id)
	stagingKey := AssetStagingKey(tn, a, id)
	if stagingKey == finalKey {
		t.Fatalf("staging key must differ from final key: %q", stagingKey)
	}
	if !strings.HasSuffix(stagingKey, ".pending") {
		t.Fatalf("staging key %q lacks .pending suffix", stagingKey)
	}
	if err := CheckKey(tn, stagingKey); err != nil {
		t.Fatalf("staging key refused by CheckKey: %v", err)
	}
}

func TestWorkRequestPhotoKeys(t *testing.T) {
	tn, reqID, photoID := uuid.New(), uuid.New(), uuid.New()
	finalKey := WorkRequestPhotoKey(tn, reqID, photoID)
	stagingKey := WorkRequestPhotoStagingKey(tn, reqID, photoID)

	wantFinal := "tenants/" + tn.String() + "/work-requests/" + reqID.String() + "/photos/" + photoID.String()
	if finalKey != wantFinal {
		t.Fatalf("final key = %q, want %q", finalKey, wantFinal)
	}
	if stagingKey != wantFinal+".pending" {
		t.Fatalf("staging key = %q, want %q", stagingKey, wantFinal+".pending")
	}
	if err := CheckKey(tn, finalKey); err != nil {
		t.Fatalf("final key refused by CheckKey: %v", err)
	}
	if err := CheckKey(tn, stagingKey); err != nil {
		t.Fatalf("staging key refused by CheckKey: %v", err)
	}
}

func TestWorkOrderPhotoKeys(t *testing.T) {
	tn, woID, photoID := uuid.New(), uuid.New(), uuid.New()
	finalKey := WorkOrderPhotoKey(tn, woID, photoID)
	stagingKey := WorkOrderPhotoStagingKey(tn, woID, photoID)

	wantFinal := "tenants/" + tn.String() + "/work-orders/" + woID.String() + "/photos/" + photoID.String()
	if finalKey != wantFinal {
		t.Fatalf("final key = %q, want %q", finalKey, wantFinal)
	}
	if stagingKey != wantFinal+".pending" {
		t.Fatalf("staging key = %q, want %q", stagingKey, wantFinal+".pending")
	}
	if err := CheckKey(tn, finalKey); err != nil {
		t.Fatalf("final key refused by CheckKey: %v", err)
	}
	if err := CheckKey(tn, stagingKey); err != nil {
		t.Fatalf("staging key refused by CheckKey: %v", err)
	}
}

func TestMemoryCopy(t *testing.T) {
	m := NewMemory()
	ctx := t.Context()
	if err := m.Copy(ctx, "missing", "dst", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Copy(missing) = %v, want ErrNotFound", err)
	}
	m.Put("src", "image/png", []byte("original"))
	srcInfo, err := m.Stat(ctx, "src")
	if err != nil {
		t.Fatalf("Stat(src) = %v", err)
	}
	if srcInfo.ETag == "" {
		t.Fatal("Stat(src) returned empty ETag")
	}
	// Wrong ETag must fail with ErrPreconditionFailed and not create dst.
	if err := m.Copy(ctx, "src", "dst", `"wrong-etag"`); !errors.Is(err, ErrPreconditionFailed) {
		t.Fatalf("Copy(wrong etag) = %v, want ErrPreconditionFailed", err)
	}
	if m.Has("dst") {
		t.Fatal("dst should not exist after ErrPreconditionFailed")
	}
	// Matching ETag succeeds.
	if err := m.Copy(ctx, "src", "dst", srcInfo.ETag); err != nil {
		t.Fatalf("Copy(src, dst, etag) = %v", err)
	}
	// Overwriting src after Copy changes its ETag and must not affect dst.
	m.Put("src", "text/html", []byte("tampered"))
	if err := m.Copy(ctx, "src", "dst2", srcInfo.ETag); !errors.Is(err, ErrPreconditionFailed) {
		t.Fatalf("Copy(after overwrite with old etag) = %v, want ErrPreconditionFailed", err)
	}
	info, err := m.Stat(ctx, "dst")
	if err != nil {
		t.Fatalf("Stat(dst) = %v", err)
	}
	if info.ContentType != "image/png" || info.Size != 8 || info.ETag != srcInfo.ETag {
		t.Errorf("dst stat = %+v, want image/png size 8 etag %s", info, srcInfo.ETag)
	}
	got, err := m.Read(ctx, "dst", 64)
	if err != nil {
		t.Fatalf("Read(dst) = %v", err)
	}
	if string(got) != "original" {
		t.Errorf("dst body = %q, want %q", got, "original")
	}
}

func TestMemoryHeadIfMatch(t *testing.T) {
	m := NewMemory()
	ctx := t.Context()
	m.Put("k", "image/jpeg", []byte("abcdef"))
	info, err := m.Stat(ctx, "k")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if _, err := m.Head(ctx, "k", 4, `"wrong"`); !errors.Is(err, ErrPreconditionFailed) {
		t.Fatalf("Head(wrong etag) = %v, want ErrPreconditionFailed", err)
	}
	head, err := m.Head(ctx, "k", 4, info.ETag)
	if err != nil || string(head) != "abcd" {
		t.Fatalf("Head(matching etag) = (%q, %v), want (abcd, nil)", head, err)
	}
	head, err = m.Head(ctx, "k", 4, "")
	if err != nil || string(head) != "abcd" {
		t.Fatalf("Head(no etag) = (%q, %v), want (abcd, nil)", head, err)
	}
}
