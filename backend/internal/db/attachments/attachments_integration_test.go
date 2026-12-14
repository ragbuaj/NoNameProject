//go:build integration

// Runs against the docker compose PostgreSQL and MinIO with .env loaded:
//
//	make test-integration
//
// The store runs as the real app login (DB_USER), so grants, RLS and the
// database rules are the production ones, and files go to the real S3 API.
package attachments_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/attachments"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/disposals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/employees"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/imports"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/jobtemplates"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/locations"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/meters"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/onboarding"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/organization"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/pm"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stock"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/stocktakes"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/transfers"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/vendors"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workorders"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workrequests"
	"github.com/ragbuaj/NoNameProject/backend/internal/httpapi"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	ownerURL string
	appDB    *db.DB
	files    *storage.S3
	tenantA  tenant.ID
	tenantB  tenant.ID
)

func TestMain(m *testing.M) {
	code, err := run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "integration setup:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func run(m *testing.M) (int, error) {
	mig, err := config.LoadMigrateFrom(os.LookupEnv, os.ReadFile)
	if err != nil {
		return 0, err
	}
	if mig.Env != config.EnvDevelopment {
		return 0, errors.New("integration tests create tenants; run them only with APP_ENV=development")
	}
	full, err := config.Load()
	if err != nil {
		return 0, err
	}
	ownerURL = mig.DB.URL()
	app := mig.DB
	app.User, app.Password = mig.AppUser, mig.AppPassword

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := db.Migrate(ctx, ownerURL, db.MigrateUp, slog.New(slog.DiscardHandler)); err != nil {
		return 0, err
	}
	if err := db.EnsureDevAppLogin(ctx, ownerURL, mig.AppUser, mig.AppPassword.Reveal()); err != nil {
		return 0, err
	}
	if appDB, err = db.Open(ctx, app.URL()); err != nil {
		return 0, err
	}
	defer appDB.Close()

	s := full.Storage
	files = storage.NewS3(storage.S3Config{
		Endpoint: s.Endpoint, PublicEndpoint: s.PublicEndpoint, Region: s.Region, Bucket: s.Bucket,
		AccessKey: s.AccessKey.Reveal(), SecretKey: s.SecretKey.Reveal(), PathStyle: s.PathStyle,
	})
	// The MinIO container has no health check, so it may still be starting.
	var bucketErr error
	for range 30 {
		if bucketErr = files.EnsureBucket(ctx); bucketErr == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if bucketErr != nil {
		return 0, fmt.Errorf("object storage is not reachable (docker compose up -d --wait): %w", bucketErr)
	}

	suffix := fmt.Sprint(time.Now().UnixNano())
	for _, t := range []struct {
		id   *tenant.ID
		slug string
	}{{&tenantA, "att-a-" + suffix}, {&tenantB, "att-b-" + suffix}} {
		*t.id = tenant.MustParse(uuid.NewString())
		if err := asOwner(ctx, *t.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, t.id.String(), t.slug)
			return err
		}); err != nil {
			return 0, err
		}
	}
	defer cleanup()
	return m.Run(), nil
}

func cleanup() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, id := range []tenant.ID{tenantA, tenantB} {
		err := asOwner(ctx, id, func(tx pgx.Tx) error {
			for _, sql := range []string{
				// History cannot be deleted, not even by the owner: a test tenant
				// is the one place where the guard is lifted, for this transaction.
				// Disable asset_events before audit_log to match production write lock order.
				`ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`,
				`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
				`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
				`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
				`UPDATE public.users SET employee_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			} {
				if _, err := tx.Exec(ctx, sql); err != nil {
					return err
				}
			}
			for _, table := range []string{"attachments", "asset_events", "assets", "asset_code_counters", "asset_code_formats",
				"asset_categories", "vendors", "locations", "asset_conditions", "user_role_assignments", "role_permissions",
				"roles", "employees", "users", "departments", "sites", "companies"} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = public.current_tenant_id()`); err != nil {
				return err
			}
			// DDL commits with the transaction: put the guard back.
			_, err := tx.Exec(ctx, `ALTER TABLE public.asset_events ENABLE TRIGGER asset_events_append_only`)
			return err
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "cleanup:", err)
		}
	}
}

func asOwner(ctx context.Context, id tenant.ID, fn func(pgx.Tx) error) error {
	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

func ownerRow(t *testing.T, id tenant.ID, sql string, args ...any) uuid.UUID {
	t.Helper()
	var out uuid.UUID
	if err := asOwner(context.Background(), id, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&out)
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func ownerCount(t *testing.T, id tenant.ID, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := asOwner(context.Background(), id, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&n)
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// world is one tenant's fixtures: a company with two sites and two
// departments, a location in each site, a category, an actor and one asset
// in the first site and department.
type world struct {
	id          tenant.ID
	company     uuid.UUID
	site, site2 uuid.UUID
	dept, dept2 uuid.UUID
	actor       uuid.UUID
	asset       assets.Asset
}

func ctxOf(id tenant.ID) context.Context { return tenant.WithID(context.Background(), id) }

func newWorld(t *testing.T, id tenant.ID) world {
	t.Helper()
	w := world{id: id}
	tag := uuid.NewString()[:6]
	w.company = ownerRow(t, id, `INSERT INTO public.companies (code, name) VALUES ($1, $1) RETURNING id`, "C"+tag)
	w.site = ownerRow(t, id, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Jakarta') RETURNING id`, w.company, "S"+tag)
	w.site2 = ownerRow(t, id, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Surabaya') RETURNING id`, w.company, "T"+tag)
	loc := ownerRow(t, id, `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'GEDUNG', 'A', 'Gedung A') RETURNING id`, w.company, w.site)
	w.dept = ownerRow(t, id, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'IT', 'IT') RETURNING id`, w.company)
	w.dept2 = ownerRow(t, id, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, 'FIN', 'Keuangan') RETURNING id`, w.company)
	w.actor = ownerRow(t, id, `INSERT INTO public.users (idp_issuer, idp_subject, email) VALUES ('test', $1, $1) RETURNING id`, uuid.NewString())
	cat, err := categories.NewStore(appDB).CreateCategory(ctxOf(id), categories.Input{Code: "K" + tag, Name: "Perangkat", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	a, err := assets.NewStore(appDB).Create(w.as(authz.AssetManage), w.actor, assets.Input{
		Name: "Laptop", CategoryID: cat.ID, LocationID: loc, DepartmentID: w.dept, Status: assets.StatusActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.asset = a
	return w
}

func tenantGrant(perms ...authz.Permission) authz.Grants {
	var list []authz.Grant
	for _, p := range perms {
		list = append(list, authz.Grant{Permission: p, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}})
	}
	return authz.NewGrants(list)
}

// as: perms over the whole tenant.
func (w world) as(perms ...authz.Permission) context.Context {
	return authz.WithGrants(ctxOf(w.id), tenantGrant(perms...))
}

// asSite: perms limited to one site and, if dept is set, one department.
func (w world) asSite(site, dept uuid.UUID, perms ...authz.Permission) context.Context {
	mode := authz.DeptAll
	if dept != uuid.Nil {
		mode = authz.DeptFixed
	}
	var list []authz.Grant
	for _, p := range perms {
		list = append(list, authz.Grant{Permission: p, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeSite, CompanyID: w.company, SiteID: site, DepartmentMode: mode, DepartmentID: dept},
			Sites: []uuid.UUID{site}})
	}
	return authz.WithGrants(ctxOf(w.id), authz.NewGrants(list))
}

func readScope(ctx context.Context) authz.Scoped {
	return authz.Filter(ctx, authz.AssetRead, assets.Data("a"))
}

func upload(name, ctype string, size int64) attachments.Upload {
	up, errs := attachments.CheckUpload(name, ctype, size)
	if errs != nil {
		panic(fmt.Sprint(errs))
	}
	return up
}

func eventTypes(t *testing.T, w world) []string {
	t.Helper()
	ctx := w.as(authz.AssetRead)
	page, err := assets.NewStore(appDB).ListEvents(ctx, readScope(ctx), w.asset.ID, uuid.Nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for i := len(page.Items) - 1; i >= 0; i-- {
		types = append(types, page.Items[i].Type)
	}
	return types
}

func TestLifecycleWritesHistoryAndAudit(t *testing.T) {
	w := newWorld(t, tenantA)
	s := attachments.NewStore(appDB)
	ctx := w.as(authz.AssetManage, authz.AssetRead)

	a, err := s.Create(ctx, w.actor, w.asset.ID, upload("foto.png", "image/png", 100))
	if err != nil {
		t.Fatal(err)
	}
	if want := "tenants/" + tenantA.String() + "/assets/" + w.asset.ID.String() + "/attachments/" + a.ID.String(); a.Key != want {
		t.Errorf("key = %q, want %q", a.Key, want)
	}
	if strings.Contains(a.Key, "foto") {
		t.Error("file name is part of the key")
	}
	if list, _ := s.List(ctx, readScope(ctx), w.asset.ID); len(list) != 0 {
		t.Errorf("pending upload listed: %v", list)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE entity_type = 'attachment'`); n != 0 {
		t.Errorf("audit rows after a pending upload = %d", n)
	}

	if _, err := s.MarkReady(ctx, w.actor, w.asset.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	// A repeated call changes nothing and writes nothing.
	again, err := s.MarkReady(ctx, w.actor, w.asset.ID, a.ID)
	if err != nil || again.Status != attachments.StatusReady {
		t.Fatalf("second MarkReady = %+v, %v", again, err)
	}
	list, err := s.List(ctx, readScope(ctx), w.asset.ID)
	if err != nil || len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("list = %v, %v", list, err)
	}
	if got := strings.Join(eventTypes(t, w), ","); got != "CREATED,ATTACHMENT_ADDED" {
		t.Errorf("events = %s", got)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE action = 'attachment.added' AND entity_id = $1`, a.ID); n != 1 {
		t.Errorf("attachment.added rows = %d, want 1", n)
	}
	// Nothing personal in the trail: no file name.
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE entity_id = $1 AND data::text ILIKE '%foto%'`, a.ID); n != 0 {
		t.Error("file name found in audit data")
	}

	if _, err := s.Delete(ctx, w.actor, w.asset.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(eventTypes(t, w), ","); got != "CREATED,ATTACHMENT_ADDED,ATTACHMENT_REMOVED" {
		t.Errorf("events after delete = %s", got)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE action = 'attachment.removed' AND entity_id = $1`, a.ID); n != 1 {
		t.Errorf("attachment.removed rows = %d, want 1", n)
	}

	// A refused or abandoned upload leaves no history.
	p, err := s.Create(ctx, w.actor, w.asset.ID, upload("x.pdf", "application/pdf", 10))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(ctx, w.actor, w.asset.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(eventTypes(t, w), ","); got != "CREATED,ATTACHMENT_ADDED,ATTACHMENT_REMOVED" {
		t.Errorf("a pending upload left history: %s", got)
	}
	if _, err := s.Delete(ctx, w.actor, w.asset.ID, p.ID); !errors.Is(err, attachments.ErrNotFound) {
		t.Errorf("second delete = %v, want ErrNotFound", err)
	}
}

func TestCapPerAsset(t *testing.T) {
	w := newWorld(t, tenantA)
	s := attachments.NewStore(appDB)
	ctx := w.as(authz.AssetManage)
	for i := range attachments.MaxPerAsset {
		if _, err := s.Create(ctx, w.actor, w.asset.ID, upload("a.png", "image/png", 10)); err != nil {
			t.Fatalf("attachment %d: %v", i, err)
		}
	}
	if _, err := s.Create(ctx, w.actor, w.asset.ID, upload("a.png", "image/png", 10)); !errors.Is(err, attachments.ErrTooMany) {
		t.Errorf("over the cap = %v, want ErrTooMany", err)
	}
}

// Files follow the data scope of their asset: site, department and the kind
// of permission, exactly as the asset does.
func TestFilesFollowTheAssetScope(t *testing.T) {
	w := newWorld(t, tenantA)
	s := attachments.NewStore(appDB)
	a, err := s.Create(w.as(authz.AssetManage), w.actor, w.asset.ID, upload("a.png", "image/png", 10))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkReady(w.as(authz.AssetManage), w.actor, w.asset.ID, a.ID); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		ctx    context.Context
		reads  bool
		writes bool
	}{
		"tenant-wide":                {w.as(authz.AssetRead, authz.AssetManage), true, true},
		"own site":                   {w.asSite(w.site, uuid.Nil, authz.AssetRead, authz.AssetManage), true, true},
		"other site":                 {w.asSite(w.site2, uuid.Nil, authz.AssetRead, authz.AssetManage), false, false},
		"own site and department":    {w.asSite(w.site, w.dept, authz.AssetRead, authz.AssetManage), true, true},
		"own site, other department": {w.asSite(w.site, w.dept2, authz.AssetRead, authz.AssetManage), false, false},
		"read only":                  {w.as(authz.AssetRead), true, false},
		"manage only":                {w.as(authz.AssetManage), false, true},
		"no grants":                  {ctxOf(w.id), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.Get(tc.ctx, readScope(tc.ctx), w.asset.ID, a.ID)
			if reads := err == nil; reads != tc.reads {
				t.Errorf("Get: err = %v, want readable = %v", err, tc.reads)
			}
			if err != nil && !errors.Is(err, attachments.ErrNotFound) {
				t.Errorf("Get refused with %v, want ErrNotFound (the same as a missing one)", err)
			}
			if _, err = s.List(tc.ctx, readScope(tc.ctx), w.asset.ID); (err == nil) != tc.reads {
				t.Errorf("List: err = %v, want readable = %v", err, tc.reads)
			}
			created, err := s.Create(tc.ctx, w.actor, w.asset.ID, upload("b.png", "image/png", 10))
			if (err == nil) != tc.writes {
				t.Fatalf("Create: err = %v, want writable = %v", err, tc.writes)
			}
			if err != nil {
				if !errors.Is(err, attachments.ErrNotFound) {
					t.Errorf("Create refused with %v, want ErrNotFound", err)
				}
				if _, err := s.MarkReady(tc.ctx, w.actor, w.asset.ID, a.ID); !errors.Is(err, attachments.ErrNotFound) {
					t.Errorf("MarkReady = %v, want ErrNotFound", err)
				}
				if _, err := s.Delete(tc.ctx, w.actor, w.asset.ID, a.ID); !errors.Is(err, attachments.ErrNotFound) {
					t.Errorf("Delete = %v, want ErrNotFound", err)
				}
				return
			}
			if _, err := s.Delete(tc.ctx, w.actor, w.asset.ID, created.ID); err != nil {
				t.Errorf("Delete own upload: %v", err)
			}
		})
	}
	// The record the loop must not have touched.
	if got, err := s.Get(w.as(authz.AssetRead), readScope(w.as(authz.AssetRead)), w.asset.ID, a.ID); err != nil || got.Status != attachments.StatusReady {
		t.Errorf("record after the loop = %+v, %v", got, err)
	}
}

// Another tenant sees nothing, whatever it holds, and the database refuses a
// row that points across tenants.
func TestTenantIsolation(t *testing.T) {
	wa := newWorld(t, tenantA)
	wb := newWorld(t, tenantB)
	s := attachments.NewStore(appDB)
	a, err := s.Create(wa.as(authz.AssetManage), wa.actor, wa.asset.ID, upload("a.png", "image/png", 10))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkReady(wa.as(authz.AssetManage), wa.actor, wa.asset.ID, a.ID); err != nil {
		t.Fatal(err)
	}

	// B holds every permission over its whole tenant, and still sees nothing of A.
	b := wb.as(authz.AssetRead, authz.AssetManage)
	if _, err := s.Get(b, readScope(b), wa.asset.ID, a.ID); !errors.Is(err, attachments.ErrNotFound) {
		t.Errorf("Get = %v, want ErrNotFound", err)
	}
	if _, err := s.List(b, readScope(b), wa.asset.ID); !errors.Is(err, attachments.ErrNotFound) {
		t.Errorf("List = %v, want ErrNotFound", err)
	}
	if _, err := s.Create(b, wb.actor, wa.asset.ID, upload("x.png", "image/png", 10)); !errors.Is(err, attachments.ErrNotFound) {
		t.Errorf("Create = %v, want ErrNotFound", err)
	}
	if _, err := s.Delete(b, wb.actor, wa.asset.ID, a.ID); !errors.Is(err, attachments.ErrNotFound) {
		t.Errorf("Delete = %v, want ErrNotFound", err)
	}

	// Even raw SQL as the app login cannot point B's row at A's asset...
	err = appDB.InTx(ctxOf(tenantB), func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.attachments (asset_id, kind, object_key, file_name, content_type, size_bytes, uploaded_by)
			VALUES ($1, 'PHOTO', $2, 'x.png', 'image/png', 10, $3)`,
			wa.asset.ID, "tenants/"+tenantB.String()+"/assets/x/attachments/"+uuid.NewString(), wb.actor)
		return err
	})
	if code := pgCode(err); code != "23503" {
		t.Errorf("cross-tenant insert = %v (code %q), want foreign key violation 23503", err, code)
	}
	// ...or see A's rows.
	var n int
	_ = appDB.InTx(ctxOf(tenantB), func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM public.attachments`).Scan(&n)
	})
	if n != 0 {
		t.Errorf("tenant B sees %d attachment rows", n)
	}
}

func pgCode(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

// The rules that must hold whatever code writes.
func TestDatabaseGuards(t *testing.T) {
	w := newWorld(t, tenantA)
	good := func(key, ctype string, size int64) error {
		return asOwner(context.Background(), w.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), `INSERT INTO public.attachments (asset_id, kind, object_key, file_name, content_type, size_bytes, uploaded_by)
				VALUES ($1, 'PHOTO', $2, 'x.png', $3, $4, $5)`, w.asset.ID, key, ctype, size, w.actor)
			return err
		})
	}
	own := func() string { return "tenants/" + tenantA.String() + "/assets/x/attachments/" + uuid.NewString() }
	for name, tc := range map[string]struct {
		key, ctype string
		size       int64
		code       string
	}{
		"ok":                 {own(), "image/png", 10, ""},
		"another tenant key": {"tenants/" + tenantB.String() + "/assets/x/attachments/" + uuid.NewString(), "image/png", 10, "23514"},
		"no prefix":          {"attachments/" + uuid.NewString(), "image/png", 10, "23514"},
		"svg":                {own(), "image/svg+xml", 10, "23514"},
		"html":               {own(), "text/html", 10, "23514"},
		"empty":              {own(), "image/png", 0, "23514"},
		"over 25 MiB":        {own(), "image/png", 26214401, "23514"},
	} {
		if got := pgCode(good(tc.key, tc.ctype, tc.size)); got != tc.code {
			t.Errorf("%s: code = %q, want %q", name, got, tc.code)
		}
	}
	dup := own()
	if err := good(dup, "image/png", 10); err != nil {
		t.Fatal(err)
	}
	if code := pgCode(good(dup, "image/png", 10)); code != "23505" {
		t.Errorf("duplicate key code = %q, want 23505", code)
	}

	// The app login can change the status of a record and nothing else.
	id := ownerRow(t, w.id, `SELECT id FROM public.attachments WHERE object_key = $1`, dup)
	for name, sql := range map[string]string{
		"rename":     `UPDATE public.attachments SET file_name = 'evil.png' WHERE id = $1`,
		"change key": `UPDATE public.attachments SET object_key = 'tenants/x' WHERE id = $1`,
		"move asset": `UPDATE public.attachments SET asset_id = asset_id WHERE id = $1`,
	} {
		err := appDB.InTx(ctxOf(w.id), func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, sql, id)
			return err
		})
		if pgCode(err) != "42501" {
			t.Errorf("%s: code = %q, want 42501 (permission denied)", name, pgCode(err))
		}
	}
	// A ready record must say when.
	err := asOwner(context.Background(), w.id, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE public.attachments SET status = 'READY' WHERE id = $1`, id)
		return err
	})
	if pgCode(err) != "23514" {
		t.Errorf("READY without ready_at: code = %q, want 23514", pgCode(err))
	}
}

// ---- The whole path against real object storage ----------------------------

type fixedAccess struct {
	httpapi.Access // only Grants is used by the attachment routes
	grants         authz.Grants
}

func (f fixedAccess) Grants(context.Context, uuid.UUID) (authz.Grants, error) { return f.grants, nil }

type verifier struct{ id tenant.ID }

func (v verifier) Verify(context.Context, string) (auth.Identity, error) {
	return auth.Identity{Subject: "s", Tenant: v.id}, nil
}

type resolver struct{ id uuid.UUID }

func (r resolver) Resolve(context.Context, auth.Identity) (auth.User, error) {
	return auth.User{ID: r.id}, nil
}

type pinger struct{}

func (pinger) Ping(context.Context) error { return nil }

func router(w world, grants authz.Grants) http.Handler {
	quiet := slog.New(slog.DiscardHandler)
	return httpapi.NewRouter(pinger{}, auth.Middleware(verifier{w.id}, resolver{w.actor}, quiet),
		organization.NewStore(appDB), fixedAccess{grants: grants}, employees.NewStore(appDB), categories.NewStore(appDB),
		locations.NewStore(appDB), vendors.NewStore(appDB), tenantconfig.NewStore(appDB), assets.NewStore(appDB),
		attachments.NewStore(appDB), meters.NewStore(appDB), imports.NewService(appDB, imports.NewStore(appDB), files, nil), onboarding.NewStore(appDB, nil, nil, ""), approvals.NewStore(appDB, nil), workrequests.NewStore(appDB), workorders.NewStore(appDB, approvals.NewStore(appDB, nil), nil), jobtemplates.NewStore(appDB), pm.NewStore(appDB), transfers.NewStore(appDB, approvals.NewStore(appDB, nil)), disposals.NewStore(appDB, approvals.NewStore(appDB, nil)), stocktakes.NewStore(appDB, approvals.NewStore(appDB, nil)), stock.NewStore(appDB), files, "https://app.test", quiet)
}

func call(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// put sends bytes to a presigned URL the way a browser would.
func put(t *testing.T, up struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
}, body []byte, override map[string]string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), up.Method, up.URL, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range up.Headers {
		req.Header.Set(k, v)
	}
	for k, v := range override {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

type created struct {
	Attachment struct {
		ID uuid.UUID `json:"id"`
	} `json:"attachment"`
	Upload struct {
		URL     string            `json:"url"`
		Method  string            `json:"method"`
		Headers map[string]string `json:"headers"`
	} `json:"upload"`
}

func TestUploadAndDownloadThroughStorage(t *testing.T) {
	w := newWorld(t, tenantA)
	h := router(w, tenantGrant(authz.AssetRead, authz.AssetManage))
	base := "/api/v1/assets/" + w.asset.ID.String() + "/attachments"
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 200)...)

	newUpload := func(ctype string, size int) created {
		rec := call(t, h, http.MethodPost, base, fmt.Sprintf(`{"file_name":"foto meja.png","content_type":%q,"size":%d}`, ctype, size))
		if rec.Code != http.StatusCreated {
			t.Fatalf("create = %d %s", rec.Code, rec.Body)
		}
		var c created
		if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}

	// Storage itself refuses what the URL was not signed for.
	c := newUpload("image/png", len(png))
	if code := put(t, c.Upload, png, map[string]string{"Content-Type": "text/html"}); code < 400 {
		t.Errorf("upload with another content type = %d, want a refusal", code)
	}
	if code := put(t, c.Upload, append(png, 1), nil); code < 400 {
		t.Errorf("upload with another size = %d, want a refusal", code)
	}
	// Nothing was stored, so completing says so and the record stays pending.
	rec := call(t, h, http.MethodPost, base+"/"+c.Attachment.ID.String()+"/complete", "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not_uploaded") {
		t.Errorf("complete before upload = %d %s", rec.Code, rec.Body)
	}

	// The real upload.
	if code := put(t, c.Upload, png, nil); code != http.StatusOK {
		t.Fatalf("upload = %d, want 200", code)
	}
	rec = call(t, h, http.MethodPost, base+"/"+c.Attachment.ID.String()+"/complete", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("complete = %d %s", rec.Code, rec.Body)
	}
	if rec := call(t, h, http.MethodGet, base, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), c.Attachment.ID.String()) {
		t.Errorf("list = %d %s", rec.Code, rec.Body)
	}

	// The object sits under the tenant's prefix, whatever the file was called.
	att, err := attachments.NewStore(appDB).Get(w.as(authz.AssetRead), readScope(w.as(authz.AssetRead)), w.asset.ID, c.Attachment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(att.Key, "tenants/"+tenantA.String()+"/") || strings.Contains(att.Key, "meja") {
		t.Errorf("key = %q", att.Key)
	}
	if info, err := files.Stat(context.Background(), att.Key); err != nil || info.Size != int64(len(png)) || info.ContentType != "image/png" {
		t.Errorf("stored object = %+v, %v", info, err)
	}

	// Download: a short-lived URL that returns the same bytes.
	rec = call(t, h, http.MethodGet, base+"/"+c.Attachment.ID.String()+"/download", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("download = %d %s", rec.Code, rec.Body)
	}
	var dl struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dl); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(dl.URL) //nolint:noctx,gosec // presigned URL of the test storage
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !bytes.Equal(got, png) {
		t.Errorf("download = %d, %d bytes, want %d bytes", res.StatusCode, len(got), len(png))
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline") {
		t.Errorf("photo disposition = %q, want inline", cd)
	}

	// Another tenant's user, with every permission, gets nothing.
	other := newWorld(t, tenantB)
	ho := router(other, tenantGrant(authz.AssetRead, authz.AssetManage))
	for _, p := range []struct{ method, path string }{
		{http.MethodGet, base},
		{http.MethodGet, base + "/" + c.Attachment.ID.String() + "/download"},
		{http.MethodDelete, base + "/" + c.Attachment.ID.String()},
		{http.MethodGet, "/api/v1/assets/" + w.asset.ID.String() + "/label"},
	} {
		if rec := call(t, ho, p.method, p.path, ""); rec.Code != http.StatusNotFound {
			t.Errorf("tenant B %s %s = %d, want 404", p.method, p.path, rec.Code)
		}
	}

	// Delete removes record and object.
	if rec := call(t, h, http.MethodDelete, base+"/"+c.Attachment.ID.String(), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	if _, err := files.Stat(context.Background(), att.Key); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("object after delete: %v, want ErrNotFound", err)
	}
}

// A file that says "png" but is not one is refused and deleted at completion.
func TestCompleteRefusesContentThatIsNotWhatItClaims(t *testing.T) {
	w := newWorld(t, tenantA)
	h := router(w, tenantGrant(authz.AssetRead, authz.AssetManage))
	base := "/api/v1/assets/" + w.asset.ID.String() + "/attachments"
	page := []byte("<html><script>alert(1)</script></html>")

	rec := call(t, h, http.MethodPost, base, fmt.Sprintf(`{"file_name":"a.png","content_type":"image/png","size":%d}`, len(page)))
	var c created
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	if code := put(t, c.Upload, page, nil); code != http.StatusOK {
		t.Fatalf("upload = %d", code)
	}
	rec = call(t, h, http.MethodPost, base+"/"+c.Attachment.ID.String()+"/complete", "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "content_mismatch") {
		t.Errorf("complete = %d %s", rec.Code, rec.Body)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.attachments WHERE id = $1`, c.Attachment.ID); n != 0 {
		t.Error("refused upload kept its record")
	}
}

func TestLabelPageThroughTheAPI(t *testing.T) {
	w := newWorld(t, tenantA)
	h := router(w, tenantGrant(authz.AssetRead))
	rec := call(t, h, http.MethodGet, "/api/v1/assets/"+w.asset.ID.String()+"/label", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), w.asset.Code) || !strings.Contains(rec.Body.String(), "<svg") {
		t.Fatalf("label = %d %.200s", rec.Code, rec.Body)
	}
	rec = call(t, h, http.MethodPost, "/api/v1/assets/labels", `{"ids":["`+w.asset.ID.String()+`","`+uuid.NewString()+`"]}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("bulk with an unknown id = %d, want 404 (no partial sheet)", rec.Code)
	}
}
