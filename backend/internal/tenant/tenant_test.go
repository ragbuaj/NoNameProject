package tenant_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const idA = "6f1c2f1e-8d55-4a8e-9a43-0f3c1d2b7a10"

func ctxWith(t *testing.T) context.Context {
	t.Helper()
	return tenant.WithID(context.Background(), tenant.MustParse(idA))
}

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{"valid", idA, false},
		{"nil uuid", "00000000-0000-0000-0000-000000000000", true},
		{"empty", "", true},
		{"garbage", "not-a-uuid", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := tenant.Parse(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Parse(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
			}
			if !tt.wantErr && id.String() != tt.in {
				t.Fatalf("String() = %q, want %q", id.String(), tt.in)
			}
		})
	}
}

func TestFromContext(t *testing.T) {
	if _, err := tenant.FromContext(context.Background()); !errors.Is(err, tenant.ErrMissing) {
		t.Fatalf("empty context: err = %v, want ErrMissing", err)
	}
	if _, err := tenant.FromContext(tenant.WithID(context.Background(), tenant.ID{})); !errors.Is(err, tenant.ErrMissing) {
		t.Fatalf("zero ID: err = %v, want ErrMissing", err)
	}
	id, err := tenant.FromContext(ctxWith(t))
	if err != nil || id.String() != idA {
		t.Fatalf("got %v, %v; want %s", id, err, idA)
	}
}

func TestCacheKey(t *testing.T) {
	got, err := tenant.CacheKey(ctxWith(t), "asset", "42")
	if err != nil {
		t.Fatal(err)
	}
	if want := "t:" + idA + ":asset:42"; got != want {
		t.Fatalf("CacheKey = %q, want %q", got, want)
	}

	bad := map[string][]string{
		"no parts":         nil,
		"empty part":       {"asset", ""},
		"separator inside": {"asset:42"},
	}
	for name, parts := range bad {
		t.Run(name, func(t *testing.T) {
			if _, err := tenant.CacheKey(ctxWith(t), parts...); err == nil {
				t.Fatalf("CacheKey(%q) succeeded, want error", parts)
			}
		})
	}

	if _, err := tenant.CacheKey(context.Background(), "asset"); !errors.Is(err, tenant.ErrMissing) {
		t.Fatalf("without tenant: err = %v, want ErrMissing", err)
	}
}

func TestObjectKey(t *testing.T) {
	got, err := tenant.ObjectKey(ctxWith(t), "attachments/2026/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if want := "tenants/" + idA + "/attachments/2026/photo.jpg"; got != want {
		t.Fatalf("ObjectKey = %q, want %q", got, want)
	}

	for _, rel := range []string{"", "/abs", "../other", "a/../../b", "a//b", "a/./b", `a\b`, "a/", "."} {
		t.Run(rel, func(t *testing.T) {
			if k, err := tenant.ObjectKey(ctxWith(t), rel); err == nil {
				t.Fatalf("ObjectKey(%q) = %q, want error", rel, k)
			}
		})
	}

	if _, err := tenant.ObjectKey(context.Background(), "a.jpg"); !errors.Is(err, tenant.ErrMissing) {
		t.Fatalf("without tenant: err = %v, want ErrMissing", err)
	}
}

func TestLogHandlerAddsTenant(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(tenant.NewLogHandler(slog.NewJSONHandler(&buf, nil))).With("svc", "api")

	log.InfoContext(ctxWith(t), "with tenant")
	log.InfoContext(context.Background(), "without tenant")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	var first, second map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatal(err)
	}
	if first[tenant.LogKey] != idA || first["svc"] != "api" {
		t.Fatalf("first line = %v, want tenant_id and svc", first)
	}
	if _, ok := second[tenant.LogKey]; ok {
		t.Fatalf("second line has tenant_id without a tenant: %v", second)
	}
}

func TestLogHandlerTenantStaysTopLevelInGroups(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(tenant.NewLogHandler(slog.NewJSONHandler(&buf, nil))).
		With("svc", "api").WithGroup("req").With("path", "/x")

	log.InfoContext(ctxWith(t), "grouped", "status", 200)

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	if line[tenant.LogKey] != idA || line["svc"] != "api" {
		t.Fatalf("line = %v, want top-level tenant_id and svc", line)
	}
	req, _ := line["req"].(map[string]any)
	if req["path"] != "/x" || req["status"] != float64(200) {
		t.Fatalf("req group = %v, want path and status inside it", req)
	}
	if _, nested := req[tenant.LogKey]; nested {
		t.Fatalf("tenant_id ended up inside the group: %v", req)
	}
}

func TestJobRoundTrip(t *testing.T) {
	type args struct {
		tenant.Job
		AssetID string `json:"asset_id"`
	}

	job, err := tenant.JobFor(ctxWith(t))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(args{Job: job, AssetID: "42"})
	if err != nil {
		t.Fatal(err)
	}

	var got args
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	ctx, err := got.Context(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := tenant.FromContext(ctx); id.String() != idA {
		t.Fatalf("worker tenant = %v, want %s", id, idA)
	}
}

func TestJobRefusesMissingTenant(t *testing.T) {
	if _, err := tenant.JobFor(context.Background()); !errors.Is(err, tenant.ErrMissing) {
		t.Fatalf("JobFor without tenant: err = %v, want ErrMissing", err)
	}
	if _, err := json.Marshal(tenant.Job{}); err == nil {
		t.Fatal("marshalling a job without tenant succeeded")
	}
	var j tenant.Job
	if err := json.Unmarshal([]byte(`{"tenant_id":"00000000-0000-0000-0000-000000000000"}`), &j); err == nil {
		t.Fatal("unmarshalling the nil tenant succeeded")
	}
	if _, err := (tenant.Job{}).Context(context.Background()); !errors.Is(err, tenant.ErrMissing) {
		t.Fatalf("Context without tenant: err = %v, want ErrMissing", err)
	}
}
