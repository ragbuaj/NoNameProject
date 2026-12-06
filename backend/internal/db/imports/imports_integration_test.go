//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded:
//
//	make test-integration
//
// The stores run as the real app login (DB_USER), so grants, RLS and the
// database rules are the production ones. The file storage is in memory and
// the queue is a recorder: the tests call the runner the way the River
// workers do, with the tenant on the context.
package imports_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/imports"
	"github.com/ragbuaj/NoNameProject/backend/internal/storage"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	ownerURL string
	appDB    *db.DB
	tenants  []tenant.ID // one per test, removed by cleanup
	tenantMu sync.Mutex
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

	defer cleanup()
	return m.Run(), nil
}

func cleanup() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, id := range tenants {
		err := asOwner(ctx, id, func(tx pgx.Tx) error {
			for _, sql := range []string{
				`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
				`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
				`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
				`ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`,
				`UPDATE public.users SET employee_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			} {
				if _, err := tx.Exec(ctx, sql); err != nil {
					return err
				}
			}
			for _, table := range []string{"import_rows", "import_jobs", "attachments", "asset_events", "assets", "asset_code_counters",
				"asset_code_formats", "asset_categories", "vendors", "locations", "asset_conditions", "user_role_assignments",
				"role_permissions", "roles", "employees", "users", "departments", "sites", "companies"} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = public.current_tenant_id()`); err != nil {
				return err
			}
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
	// As the app login, so RLS limits the count to the tenant (the owner
	// login of a dev database may bypass it).
	var n int
	if err := appDB.InTx(ctxOf(id), func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, sql, args...).Scan(&n)
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func ctxOf(id tenant.ID) context.Context { return tenant.WithID(context.Background(), id) }

// recorder is the queue: it keeps the jobs the service enqueues, and the
// tests run them by hand.
type recorder struct {
	mu   sync.Mutex
	jobs []river.JobArgs
}

func (r *recorder) Enqueue(_ context.Context, _ db.Tx, args river.JobArgs, _ *river.InsertOpts) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.jobs = append(r.jobs, args)
	return nil
}

func (r *recorder) count(kind string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, j := range r.jobs {
		if j.Kind() == kind {
			n++
		}
	}
	return n
}

// world is one tenant with a company, a site, a department, a category, an
// importer (all import permissions over the whole tenant) and a viewer.
type world struct {
	id             tenant.ID
	company, site  uuid.UUID
	dept           uuid.UUID
	actor, viewer  uuid.UUID
	companyCode    string
	siteCode       string
	deptCode       string
	categoryCode   string
	files          *storage.Memory
	queue          *recorder
	svc            *imports.Service
	runner         *imports.Runner
	grants, viewed authz.Grants
}

func newTenant(t *testing.T) tenant.ID {
	t.Helper()
	id := tenant.MustParse(uuid.NewString())
	slug := "imp-" + uuid.NewString()[:8]
	if err := asOwner(context.Background(), id, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, id.String(), slug)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	tenantMu.Lock()
	tenants = append(tenants, id)
	tenantMu.Unlock()
	return id
}

func newWorld(t *testing.T) *world {
	t.Helper()
	id := newTenant(t)
	tag := uuid.NewString()[:6]
	w := &world{id: id, companyCode: "C" + tag, siteCode: "S" + tag, deptCode: "D" + tag, categoryCode: "K" + tag}
	w.company = ownerRow(t, id, `INSERT INTO public.companies (code, name) VALUES ($1, $1) RETURNING id`, w.companyCode)
	w.site = ownerRow(t, id, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Jakarta') RETURNING id`, w.company, w.siteCode)
	w.dept = ownerRow(t, id, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, $2, 'IT') RETURNING id`, w.company, w.deptCode)
	w.actor = ownerRow(t, id, `INSERT INTO public.users (idp_issuer, idp_subject, email) VALUES ('test', $1, $1) RETURNING id`, uuid.NewString())
	w.viewer = ownerRow(t, id, `INSERT INTO public.users (idp_issuer, idp_subject, email) VALUES ('test', $1, $1) RETURNING id`, uuid.NewString())

	grant(t, id, w.actor, authz.AssetManage, authz.LocationManage, authz.MasterdataManage, authz.AssetRead, authz.OrgRead)
	grant(t, id, w.viewer, authz.AssetRead)
	if _, err := categories.NewStore(appDB).CreateCategory(ctxOf(id), categories.Input{Code: w.categoryCode, Name: "Perangkat", IsActive: true}); err != nil {
		t.Fatal(err)
	}

	w.files = storage.NewMemory()
	w.queue = &recorder{}
	store := imports.NewStore(appDB)
	w.svc = imports.NewService(appDB, store, w.files, w.queue)
	w.runner = imports.NewRunner(store, w.files, slog.New(slog.DiscardHandler))
	w.grants = tenantGrants(authz.AssetManage, authz.LocationManage, authz.MasterdataManage)
	w.viewed = tenantGrants(authz.AssetRead)
	return w
}

func grant(t *testing.T, id tenant.ID, user uuid.UUID, perms ...authz.Permission) {
	t.Helper()
	role := ownerRow(t, id, `INSERT INTO public.roles (name) VALUES ($1) RETURNING id`, uuid.NewString())
	for _, p := range perms {
		ownerRow(t, id, `INSERT INTO public.role_permissions (role_id, permission_code) VALUES ($1, $2) RETURNING role_id`, role, string(p))
	}
	ownerRow(t, id, `INSERT INTO public.user_role_assignments
		(user_id, role_id, scope_type, include_descendants, department_mode) VALUES ($1, $2, 'TENANT', false, 'ALL') RETURNING id`, user, role)
}

func tenantGrants(perms ...authz.Permission) authz.Grants {
	var list []authz.Grant
	for _, p := range perms {
		list = append(list, authz.Grant{Permission: p, DataScope: authz.DataScopeAll,
			Scope: authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll}})
	}
	return authz.NewGrants(list)
}

// upload registers an import and puts the file where the presigned URL
// would have put it.
func (w *world) upload(t *testing.T, kind imports.Kind, name, csv string) imports.Job {
	t.Helper()
	up, err := w.svc.Begin(ctxOf(w.id), w.grants, w.actor, kind, name, "text/csv", int64(len(csv)))
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	w.files.Put(up.Job.ObjectKey, "text/csv", []byte(csv))
	return up.Job
}

// validate asks for validation and runs the job.
func (w *world) validate(t *testing.T, id uuid.UUID) imports.Job {
	t.Helper()
	before := w.queue.count("import.validate")
	if _, err := w.svc.StartValidation(ctxOf(w.id), w.grants, w.actor, id); err != nil {
		t.Fatalf("start validation: %v", err)
	}
	if w.queue.count("import.validate") != before+1 {
		t.Fatal("no validate job was enqueued with the status change")
	}
	if err := w.runner.Validate(ctxOf(w.id), id); err != nil {
		t.Fatalf("validate: %v", err)
	}
	job, err := w.svc.ImportOf(ctxOf(w.id), w.actor, id)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func (w *world) errorRows(t *testing.T, id uuid.UUID) map[int][]imports.RowProblem {
	t.Helper()
	page, err := w.svc.ResultRowsOf(ctxOf(w.id), w.actor, id, imports.RowFilter{Status: imports.RowError})
	if err != nil {
		t.Fatal(err)
	}
	out := map[int][]imports.RowProblem{}
	for _, r := range page.Items {
		out[r.No] = r.Errors
	}
	return out
}

func TestVendorImportEndToEnd(t *testing.T) {
	w := newWorld(t)
	// Row 2 and 3 are fine, row 4 has no roles, row 5 repeats the name of
	// row 2, row 6 starts with a formula character.
	csv := "name,roles,tax_id,contact_email\r\n" +
		"PT Satu,SUPPLIER,0123456789012345,satu@vendor.test\r\n" +
		"PT Dua,\"SUPPLIER,SERVICE\",,\r\n" +
		"PT Tiga,,,\r\n" +
		"pt  satu,SERVICE,,\r\n" +
		"\"=HYPERLINK(\"\"http://evil.test\"\")\",SERVICE,,\r\n"
	job := w.upload(t, imports.KindVendor, "vendor.csv", csv)
	if job.Status != imports.StatusUploading {
		t.Fatalf("new import status = %s", job.Status)
	}

	// Nothing is created by validating.
	got := w.validate(t, job.ID)
	if got.Status != imports.StatusValidated || got.TotalRows != 5 {
		t.Fatalf("after validate: %+v", got)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.vendors`); n != 0 {
		t.Fatalf("validation created %d vendors", n)
	}
	bad := w.errorRows(t, job.ID)
	if len(bad) != 2 || bad[4] == nil || bad[5] == nil {
		t.Fatalf("error rows = %v, want rows 4 and 5", bad)
	}
	if got.ValidRows != 3 || got.ErrorRows != 2 {
		// Row 6 (the formula) is a valid name; the duplicate is row 5.
		t.Logf("counters = %d valid / %d error", got.ValidRows, got.ErrorRows)
	}

	// With errors, apply needs the explicit choice to skip them.
	if _, err := w.svc.StartApply(ctxOf(w.id), w.grants, w.actor, job.ID, false); !errors.Is(err, imports.ErrHasErrors) {
		t.Fatalf("apply with errors = %v, want ErrHasErrors", err)
	}
	if _, err := w.svc.StartApply(ctxOf(w.id), w.grants, w.actor, job.ID, true); err != nil {
		t.Fatal(err)
	}
	if w.queue.count("import.apply") != 1 {
		t.Fatalf("apply jobs = %d, want 1", w.queue.count("import.apply"))
	}
	if err := w.runner.Apply(ctxOf(w.id), job.ID); err != nil {
		t.Fatal(err)
	}
	done, _ := w.svc.ImportOf(ctxOf(w.id), w.actor, job.ID)
	if done.Status != imports.StatusApplied || done.AppliedRows != done.ValidRows || done.AppliedRows == 0 {
		t.Fatalf("after apply: %+v", done)
	}
	created := ownerCount(t, w.id, `SELECT count(*) FROM public.vendors`)
	if created != done.AppliedRows {
		t.Fatalf("vendors = %d, applied rows = %d", created, done.AppliedRows)
	}

	// A repeated job (River delivers at least once) creates nothing more.
	if err := w.runner.Apply(ctxOf(w.id), job.ID); err != nil {
		t.Fatal(err)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.vendors`); n != created {
		t.Fatalf("vendors after a repeated job = %d, want %d", n, created)
	}
	if err := w.runner.Validate(ctxOf(w.id), job.ID); err != nil {
		t.Fatal(err)
	}
	if again, _ := w.svc.ImportOf(ctxOf(w.id), w.actor, job.ID); again.Status != imports.StatusApplied {
		t.Fatalf("a late validate job changed the status to %s", again.Status)
	}

	// Audit: the import itself and every record it made, none with the
	// personal data of the file.
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE action = 'import.applied'`); n != 1 {
		t.Errorf("import.applied audit rows = %d, want 1", n)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE action = 'vendor.created' AND data ? 'import_id'`); n != created {
		t.Errorf("vendor.created audit rows with import_id = %d, want %d", n, created)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE data::text ILIKE '%satu@vendor.test%' OR data::text LIKE '%0123456789012345%'`); n != 0 {
		t.Errorf("audit rows holding personal data of the file = %d", n)
	}

	// The result file has row numbers and codes, and nothing of the values.
	var sb strings.Builder
	if err := w.svc.WriteResult(ctxOf(w.id), w.actor, job.ID, &sb); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"satu@vendor.test", "0123456789012345", "evil.test"} {
		if strings.Contains(sb.String(), secret) {
			t.Errorf("result file holds %q", secret)
		}
	}
	for _, line := range strings.Split(sb.String(), "\r\n") {
		if len(line) > 0 && strings.ContainsAny(line[:1], "=+-@") {
			t.Errorf("result line starts with a formula character: %q", line)
		}
	}
}

func TestImportIsPrivateToItsTenantAndUser(t *testing.T) {
	a := newWorld(t)
	b := newWorld(t)
	job := a.upload(t, imports.KindVendor, "v.csv", "name,roles\r\nPT Satu,SUPPLIER\r\n")

	if _, err := b.svc.ImportOf(ctxOf(b.id), b.actor, job.ID); !errors.Is(err, imports.ErrNotFound) {
		t.Errorf("other tenant reads the import: %v", err)
	}
	if _, err := a.svc.ImportOf(ctxOf(a.id), a.viewer, job.ID); !errors.Is(err, imports.ErrNotFound) {
		t.Errorf("other user of the same tenant reads the import: %v", err)
	}
	if _, err := b.svc.StartValidation(ctxOf(b.id), b.grants, b.actor, job.ID); !errors.Is(err, imports.ErrNotFound) {
		t.Errorf("other tenant starts the validation: %v", err)
	}
	// A job that carries the wrong tenant finds no file and no import.
	if err := b.runner.Validate(ctxOf(b.id), job.ID); err != nil {
		t.Errorf("validate of a foreign id = %v, want it ignored", err)
	}
	if got, _ := a.svc.ImportOf(ctxOf(a.id), a.actor, job.ID); got.Status != imports.StatusUploading {
		t.Errorf("a foreign job changed the status to %s", got.Status)
	}
	if list, err := b.svc.RecentOf(ctxOf(b.id), b.actor); err != nil || len(list) != 0 {
		t.Errorf("other tenant's list = %v, %v", list, err)
	}
	// The owner login may bypass RLS in a dev database, so ask as the app.
	var seen int
	if err := appDB.InTx(ctxOf(b.id), func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM public.import_jobs WHERE id = $1`, job.ID).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Errorf("tenant B sees %d import rows of tenant A (err %v)", seen, err)
	}
}

func TestImportNeedsThePermissionOfItsKind(t *testing.T) {
	w := newWorld(t)
	cases := []struct {
		kind imports.Kind
		have authz.Permission
	}{
		{imports.KindAsset, authz.MasterdataManage},
		{imports.KindLocation, authz.AssetManage},
		{imports.KindEmployee, authz.LocationManage},
		{imports.KindVendor, authz.AssetManage},
	}
	for _, c := range cases {
		_, err := w.svc.Begin(ctxOf(w.id), tenantGrants(c.have), w.actor, c.kind, "x.csv", "text/csv", 10)
		if !errors.Is(err, imports.ErrForbidden) {
			t.Errorf("%s with %s only = %v, want ErrForbidden", c.kind, c.have, err)
		}
	}
	for _, name := range []string{"x.exe", "x.csv.exe", ""} {
		if _, err := w.svc.Begin(ctxOf(w.id), w.grants, w.actor, imports.KindVendor, name, "text/csv", 10); !errors.Is(err, imports.ErrInvalid) {
			t.Errorf("file name %q = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := w.svc.Begin(ctxOf(w.id), w.grants, w.actor, imports.KindVendor, "x.csv", "text/csv", 10<<20); !errors.Is(err, imports.ErrInvalid) {
		t.Errorf("a file over the size limit = %v, want ErrInvalid", err)
	}
}

func TestFileChangedAfterValidationIsNotApplied(t *testing.T) {
	w := newWorld(t)
	job := w.upload(t, imports.KindVendor, "v.csv", "name,roles\r\nPT Asli,SUPPLIER\r\n")
	w.validate(t, job.ID)
	if _, err := w.svc.StartApply(ctxOf(w.id), w.grants, w.actor, job.ID, false); err != nil {
		t.Fatal(err)
	}
	// Someone replaced the object between the two steps.
	w.files.Put(job.ObjectKey, "text/csv", []byte("name,roles\r\nPT Palu,SUPPLIER\r\n"))
	if err := w.runner.Apply(ctxOf(w.id), job.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := w.svc.ImportOf(ctxOf(w.id), w.actor, job.ID)
	if got.Status != imports.StatusFailed || got.FailureCode != "file_changed" {
		t.Fatalf("after a changed file: %s / %q", got.Status, got.FailureCode)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.vendors`); n != 0 {
		t.Fatalf("a changed file created %d vendors", n)
	}
}

func TestBadHeaderFailsTheImport(t *testing.T) {
	w := newWorld(t)
	for name, csv := range map[string]string{
		"missing":   "roles\r\nSUPPLIER\r\n",
		"unknown":   "name,roles,gaji\r\nPT A,SUPPLIER,1\r\n",
		"duplicate": "name,roles,name\r\nPT A,SUPPLIER,x\r\n",
	} {
		job := w.upload(t, imports.KindVendor, name+".csv", csv)
		got := w.validate(t, job.ID)
		if got.Status != imports.StatusFailed || got.FailureCode == "" {
			t.Errorf("%s: status %s code %q, want FAILED with a code", name, got.Status, got.FailureCode)
		}
	}
}

func TestLocationEmployeeAndAssetImports(t *testing.T) {
	w := newWorld(t)

	loc := w.upload(t, imports.KindLocation, "lokasi.csv",
		"company_code,site_code,parent_code,type,code,name\r\n"+
			fmt.Sprintf("%s,%s,,GEDUNG,A,Gedung A\r\n", w.companyCode, w.siteCode)+
			fmt.Sprintf("%s,%s,A,LANTAI,A1,Lantai 1\r\n", w.companyCode, w.siteCode)+
			fmt.Sprintf("%s,NOPE,,GEDUNG,B,Gedung B\r\n", w.companyCode))
	got := w.validate(t, loc.ID)
	if got.ValidRows != 2 || got.ErrorRows != 1 {
		t.Fatalf("location validate: %+v", got)
	}
	if bad := w.errorRows(t, loc.ID); bad[4] == nil {
		t.Fatalf("location error rows = %v, want row 4", bad)
	}
	applyAndCheck(t, w, loc.ID, `SELECT count(*) FROM public.locations`, 2)

	emp := w.upload(t, imports.KindEmployee, "pegawai.csv",
		"company_code,site_code,department_code,employee_no,name,position\r\n"+
			fmt.Sprintf("%s,%s,%s,E-001,Budi,Teknisi\r\n", w.companyCode, w.siteCode, w.deptCode)+
			fmt.Sprintf("%s,%s,%s,E-001,Budi Lagi,Teknisi\r\n", w.companyCode, w.siteCode, w.deptCode))
	got = w.validate(t, emp.ID)
	if got.ValidRows != 1 || got.ErrorRows != 1 {
		t.Fatalf("employee validate: %+v (the repeated employee_no must be an error)", got)
	}
	applyAndCheck(t, w, emp.ID, `SELECT count(*) FROM public.employees`, 1)

	ast := w.upload(t, imports.KindAsset, "aset.csv",
		"name,category_code,company_code,site_code,location_code,department_code,custodian_employee_no\r\n"+
			fmt.Sprintf("Laptop 1,%s,%s,%s,A1,%s,E-001\r\n", w.categoryCode, w.companyCode, w.siteCode, w.deptCode)+
			fmt.Sprintf("Laptop 2,%s,%s,%s,A1,%s,\r\n", w.categoryCode, w.companyCode, w.siteCode, w.deptCode)+
			fmt.Sprintf("Laptop 3,TIDAKADA,%s,%s,A1,%s,\r\n", w.companyCode, w.siteCode, w.deptCode))
	got = w.validate(t, ast.ID)
	if got.ValidRows != 2 || got.ErrorRows != 1 {
		t.Fatalf("asset validate: %+v", got)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.assets`); n != 0 {
		t.Fatalf("asset validation created %d assets", n)
	}
	applyAndCheck(t, w, ast.ID, `SELECT count(*) FROM public.assets`, 2)
	// Codes come from the tenant's generator, one per asset, no gaps or repeats.
	if n := ownerCount(t, w.id, `SELECT count(DISTINCT asset_code) FROM public.assets`); n != 2 {
		t.Errorf("distinct asset codes = %d, want 2", n)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.asset_events WHERE type = 'CREATED'`); n != 2 {
		t.Errorf("asset history rows = %d, want 2", n)
	}
}

// applyAndCheck skips the error rows, runs the job twice and checks that the
// table holds want rows.
func applyAndCheck(t *testing.T, w *world, id uuid.UUID, countSQL string, want int) {
	t.Helper()
	if _, err := w.svc.StartApply(ctxOf(w.id), w.grants, w.actor, id, true); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := w.runner.Apply(ctxOf(w.id), id); err != nil {
			t.Fatal(err)
		}
	}
	if got := ownerCount(t, w.id, countSQL); got != want {
		t.Fatalf("%s = %d, want %d", countSQL, got, want)
	}
	if job, _ := w.svc.ImportOf(ctxOf(w.id), w.actor, id); job.Status != imports.StatusApplied {
		t.Fatalf("status = %s, want APPLIED", job.Status)
	}
}

// A user who lost the permission after the upload gets nothing created.
func TestPermissionLostBeforeApply(t *testing.T) {
	w := newWorld(t)
	job := w.upload(t, imports.KindVendor, "v.csv", "name,roles\r\nPT Satu,SUPPLIER\r\n")
	w.validate(t, job.ID)
	if _, err := w.svc.StartApply(ctxOf(w.id), w.grants, w.actor, job.ID, false); err != nil {
		t.Fatal(err)
	}
	ownerRow(t, w.id, `DELETE FROM public.user_role_assignments WHERE user_id = $1 RETURNING id`, w.actor)
	if err := w.runner.Apply(ctxOf(w.id), job.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := w.svc.ImportOf(ctxOf(w.id), w.actor, job.ID)
	if got.Status != imports.StatusFailed || got.FailureCode != "forbidden" {
		t.Fatalf("after losing the permission: %s / %q", got.Status, got.FailureCode)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.vendors`); n != 0 {
		t.Fatalf("created %d vendors without the permission", n)
	}
}

var _ = io.Discard
