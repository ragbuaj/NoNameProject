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
