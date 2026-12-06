//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded
// (make test-integration). The store runs as the real app login, so grants
// and RLS are the production ones.
package tenantconfig

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	ownerURL string
	appDB    *db.DB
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
	cfg, err := config.LoadMigrateFrom(os.LookupEnv, os.ReadFile)
	if err != nil {
		return 0, err
	}
	if cfg.Env != config.EnvDevelopment {
		return 0, errors.New("integration tests create tenants; run them only with APP_ENV=development")
	}
	ownerURL = cfg.DB.URL()
	app := cfg.DB
	app.User, app.Password = cfg.AppUser, cfg.AppPassword

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := db.Migrate(ctx, ownerURL, db.MigrateUp, slog.New(slog.DiscardHandler)); err != nil {
		return 0, err
	}
	if err := db.EnsureDevAppLogin(ctx, ownerURL, cfg.AppUser, cfg.AppPassword.Reveal()); err != nil {
		return 0, err
	}
	if appDB, err = db.Open(ctx, app.URL()); err != nil {
		return 0, err
	}
	defer appDB.Close()

	suffix := fmt.Sprint(time.Now().UnixNano())
	for _, t := range []struct {
		id   *tenant.ID
		slug string
	}{{&tenantA, "cfg-a-" + suffix}, {&tenantB, "cfg-b-" + suffix}} {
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
			// roles are seeded with every tenant.
			for _, table := range []string{"failure_codes", "asset_code_counters", "asset_code_formats", "asset_conditions", "user_role_assignments", "roles"} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = public.current_tenant_id()`)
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

func ctxOf(id tenant.ID) context.Context { return tenant.WithID(context.Background(), id) }

func TestNewTenantGetsDefaultConditions(t *testing.T) {
	s := NewStore(appDB)
	got, err := s.ListConditions(ctxOf(tenantA), nil)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, c := range got {
		codes = append(codes, c.Code)
	}
	if !slices.Equal(codes, []string{"BAIK", "RUSAK_RINGAN", "RUSAK_BERAT"}) {
		t.Fatalf("default conditions = %v", codes)
	}
}

func TestConditionsCRUD(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxOf(tenantA)
	c, err := s.CreateCondition(ctx, ConditionInput{Code: "PERLU_CEK", Name: "Perlu cek", Severity: 1, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCondition(ctx, ConditionInput{Code: "PERLU_CEK", Name: "Lain", IsActive: true}); !errors.Is(err, ErrCodeTaken) {
		t.Errorf("duplicate code = %v, want ErrCodeTaken", err)
	}
	// The same code in another tenant is fine.
	if _, err := s.CreateCondition(ctxOf(tenantB), ConditionInput{Code: "PERLU_CEK", Name: "Perlu cek", IsActive: true}); err != nil {
		t.Errorf("same code in another tenant: %v", err)
	}
	u, err := s.UpdateCondition(ctx, c.ID, c.Version, ConditionInput{Name: "Perlu dicek", Severity: 2, IsActive: false})
	if err != nil || u.Version != c.Version+1 || u.Name != "Perlu dicek" || u.IsActive || u.Code != "PERLU_CEK" {
		t.Fatalf("update = %+v, %v", u, err)
	}
	if _, err := s.UpdateCondition(ctx, c.ID, c.Version, ConditionInput{Name: "x", IsActive: true}); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("stale update = %v, want ErrVersionConflict", err)
	}
	if _, err := s.UpdateCondition(ctx, uuid.New(), 1, ConditionInput{Name: "x", IsActive: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update unknown = %v, want ErrNotFound", err)
	}
	// Tenant B cannot see or touch tenant A's row.
	if _, err := s.GetCondition(ctxOf(tenantB), c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("cross-tenant get = %v, want ErrNotFound", err)
	}
	if err := s.DeleteCondition(ctxOf(tenantB), c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("cross-tenant delete = %v, want ErrNotFound", err)
	}
	inactive := false
	if got, err := s.ListConditions(ctx, &inactive); err != nil || len(got) != 1 || got[0].ID != c.ID {
		t.Errorf("inactive list = %+v, %v", got, err)
	}
	if err := s.DeleteCondition(ctx, c.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

func TestConditionConstraints(t *testing.T) {
	ctx := ctxOf(tenantA)
	for name, sql := range map[string]string{
		"lowercase code": `INSERT INTO public.asset_conditions (code, name, severity) VALUES ('baik2', 'X', 0)`,
		"double space":   `INSERT INTO public.asset_conditions (code, name, severity) VALUES ('X1', 'A  B', 0)`,
		"severity":       `INSERT INTO public.asset_conditions (code, name, severity) VALUES ('X2', 'A', 101)`,
	} {
		err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, sql)
			return err
		})
		if err == nil {
			t.Errorf("%s: database accepted it", name)
		}
	}
}

func TestLockConditionForUse(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxOf(tenantA)
	c, err := s.CreateCondition(ctx, ConditionInput{Code: "LOCK_ME", Name: "Lock me", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	use := func(id uuid.UUID) error {
		return appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error { return LockConditionForUse(ctx, tx, id) })
	}
	if err := use(c.ID); err != nil {
		t.Errorf("active: %v", err)
	}
	if _, err := s.UpdateCondition(ctx, c.ID, c.Version, ConditionInput{Name: "Lock me", IsActive: false}); err != nil {
		t.Fatal(err)
	}
	if err := use(c.ID); !errors.Is(err, ErrInactive) {
		t.Errorf("inactive = %v, want ErrInactive", err)
	}
	if err := use(uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown = %v, want ErrNotFound", err)
	}
}

func TestFailureCodeHierarchy(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxOf(tenantA)
	sym, err := s.CreateFailureCode(ctx, FailureCodeInput{Kind: KindSymptom, Code: "G01", Name: "Mati total", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	cause, err := s.CreateFailureCode(ctx, FailureCodeInput{Kind: KindCause, ParentID: &sym.ID, Code: "C01", Name: "Kabel putus", IsActive: true})
	if err != nil || cause.ParentID == nil || *cause.ParentID != sym.ID {
		t.Fatalf("cause = %+v, %v", cause, err)
	}
	action, err := s.CreateFailureCode(ctx, FailureCodeInput{Kind: KindAction, ParentID: &cause.ID, Code: "A01", Name: "Ganti kabel", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}

	// The level of the parent is enforced by the database.
	bad := map[string]FailureCodeInput{
		"action under symptom": {Kind: KindAction, ParentID: &sym.ID, Code: "A02", Name: "x", IsActive: true},
		"cause under cause":    {Kind: KindCause, ParentID: &cause.ID, Code: "C02", Name: "x", IsActive: true},
		"symptom under cause":  {Kind: KindSymptom, ParentID: &cause.ID, Code: "G02", Name: "x", IsActive: true},
		"unknown parent":       {Kind: KindCause, ParentID: ptr(uuid.New()), Code: "C03", Name: "x", IsActive: true},
	}
	for name, in := range bad {
		if _, err := s.CreateFailureCode(ctx, in); !errors.Is(err, ErrBadParent) && err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A parent in another tenant is as good as unknown.
	if _, err := s.CreateFailureCode(ctxOf(tenantB), FailureCodeInput{Kind: KindCause, ParentID: &sym.ID, Code: "C01", Name: "x", IsActive: true}); err == nil {
		t.Error("cause under another tenant's symptom accepted")
	}

	// A code is unique among its siblings only.
	if _, err := s.CreateFailureCode(ctx, FailureCodeInput{Kind: KindSymptom, Code: "G01", Name: "Lain", IsActive: true}); !errors.Is(err, ErrCodeTaken) {
		t.Errorf("duplicate symptom code = %v, want ErrCodeTaken", err)
	}
	sym2, err := s.CreateFailureCode(ctx, FailureCodeInput{Kind: KindSymptom, Code: "G02", Name: "Bunyi", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFailureCode(ctx, FailureCodeInput{Kind: KindCause, ParentID: &sym2.ID, Code: "C01", Name: "Kabel putus", IsActive: true}); err != nil {
		t.Errorf("same cause code under another symptom: %v", err)
	}

	causes, err := s.ListFailureCodes(ctx, FailureCodeFilter{Kind: KindCause, ParentID: &sym.ID})
	if err != nil || len(causes) != 1 || causes[0].ID != cause.ID {
		t.Errorf("causes of the symptom = %+v, %v", causes, err)
	}
	all, err := s.ListFailureCodes(ctx, FailureCodeFilter{})
	if err != nil || len(all) < 5 || all[0].Kind != KindSymptom || all[len(all)-1].Kind != KindAction {
		t.Errorf("list order = %+v, %v", all, err)
	}

	// Kind and parent never change; code and name do.
	u, err := s.UpdateFailureCode(ctx, action.ID, action.Version, FailureCodeInput{Code: "A09", Name: "Ganti kabel baru", IsActive: false})
	if err != nil || u.Kind != KindAction || u.ParentID == nil || *u.ParentID != cause.ID || u.Code != "A09" || u.IsActive {
		t.Fatalf("update = %+v, %v", u, err)
	}

	// Children block the delete; deleting bottom-up works.
	if err := s.DeleteFailureCode(ctx, sym.ID); !errors.Is(err, ErrInUse) {
		t.Errorf("delete symptom with causes = %v, want ErrInUse", err)
	}
	if err := s.DeleteFailureCode(ctx, cause.ID); !errors.Is(err, ErrInUse) {
		t.Errorf("delete cause with actions = %v, want ErrInUse", err)
	}
	for _, id := range []uuid.UUID{action.ID, cause.ID, sym.ID} {
		if err := s.DeleteFailureCode(ctx, id); err != nil {
			t.Errorf("delete %s bottom-up: %v", id, err)
		}
	}
	if _, err := s.GetFailureCode(ctxOf(tenantB), sym2.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("cross-tenant get = %v, want ErrNotFound", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestAssetCodeFormatConfig(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxOf(tenantA)
	c, err := s.GetAssetCodeFormat(ctx)
	if err != nil || c.Configured || c.Version != 0 || c.Format != DefaultAssetFormat() {
		t.Fatalf("default = %+v, %v", c, err)
	}
	// Version 0 creates; a second create from 0 is a conflict.
	f1 := Format{Pattern: "{KATEGORI}/{NO}", NoWidth: 5}
	c, err = s.PutAssetCodeFormat(ctx, 0, f1)
	if err != nil || !c.Configured || c.Version != 1 || c.Format != f1 {
		t.Fatalf("first put = %+v, %v", c, err)
	}
	if _, err := s.PutAssetCodeFormat(ctx, 0, f1); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("second create = %v, want ErrVersionConflict", err)
	}
	c, err = s.PutAssetCodeFormat(ctx, 1, Format{Pattern: "{SITE}-{NO}", NoWidth: 3})
	if err != nil || c.Version != 2 {
		t.Fatalf("update = %+v, %v", c, err)
	}
	if _, err := s.PutAssetCodeFormat(ctx, 1, f1); !errors.Is(err, ErrVersionConflict) {
		t.Errorf("stale update = %v, want ErrVersionConflict", err)
	}
	// Another tenant still has the default.
	if c, err := s.GetAssetCodeFormat(ctxOf(tenantB)); err != nil || c.Configured {
		t.Errorf("tenant B = %+v, %v; want the default", c, err)
	}
	// The database refuses a format Validate would refuse.
	for _, f := range []string{"{SITE}", "{NO}{NO}", "A B-{NO}", ""} {
		err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE public.asset_code_formats SET format = $1`, f)
			return err
		})
		if err == nil {
			t.Errorf("database accepted format %q", f)
		}
	}
}

func nextCode(ctx context.Context, site, category string) (string, error) {
	var code string
	err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		code, err = NextAssetCode(ctx, tx, site, category)
		return err
	})
	return code, err
}

func TestNextAssetCode(t *testing.T) {
	ctx := ctxOf(tenantB) // still on the default format
	for i, want := range []string{"HQ-IT-0001", "HQ-IT-0002"} {
		if got, err := nextCode(ctx, "HQ", "IT"); err != nil || got != want {
			t.Fatalf("call %d = %q, %v; want %q", i+1, got, err, want)
		}
	}
	// A counter per prefix.
	if got, err := nextCode(ctx, "HQ", "AC"); err != nil || got != "HQ-AC-0001" {
		t.Errorf("other category = %q, %v", got, err)
	}
	// Tenants count apart.
	if got, err := nextCode(ctxOf(tenantA), "HQ", "IT"); err != nil || got == "" {
		t.Errorf("tenant A = %q, %v", got, err)
	}
	// A rolled back asset gives its number back.
	boom := errors.New("asset insert failed")
	err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := NextAssetCode(ctx, tx, "HQ", "IT"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if got, err := nextCode(ctx, "HQ", "IT"); err != nil || got != "HQ-IT-0003" {
		t.Errorf("after rollback = %q, %v; want HQ-IT-0003", got, err)
	}
	// Site and category must fit the code.
	for _, bad := range [][2]string{{"", "IT"}, {"H Q", "IT"}, {"HQ", "{NO}"}} {
		if _, err := nextCode(ctx, bad[0], bad[1]); !errors.Is(err, ErrBadCodePart) {
			t.Errorf("%q = %v, want ErrBadCodePart", bad, err)
		}
	}
}

func TestNextAssetCodeIsUniqueUnderConcurrency(t *testing.T) {
	ctx := ctxOf(tenantB)
	const n = 20
	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, err := nextCode(ctx, "CC", "UQ")
			if err != nil {
				errs <- err
				return
			}
			mu.Lock()
			seen[code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if len(seen) != n {
		t.Errorf("%d distinct codes for %d calls: %v", len(seen), n, seen)
	}
	if seen["CC-UQ-0001"] != 1 || seen["CC-UQ-0020"] != 1 {
		t.Errorf("codes are not 1..%d: %v", n, seen)
	}
}

// Changing the format starts the numbers of the new prefix at 1 and leaves
// the old prefix where it was.
func TestNextAssetCodeFollowsFormat(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxOf(tenantA)
	if _, err := s.PutAssetCodeFormat(ctx, 2, Format{Pattern: "AST-{SITE}-{NO}", NoWidth: 3}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"AST-JKT-001", "AST-JKT-002"} {
		if got, err := nextCode(ctx, "JKT", "ANY"); err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	}
	// Two categories share a counter when the format has no {KATEGORI}.
	if got, err := nextCode(ctx, "JKT", "OTHER"); err != nil || got != "AST-JKT-003" {
		t.Errorf("shared prefix = %q, %v", got, err)
	}
}

func TestNextAssetCodeTooLong(t *testing.T) {
	s := NewStore(appDB)
	ctx := ctxOf(tenantA)
	long := "A"
	for len(long) < 49 {
		long += "B"
	}
	if _, err := s.PutAssetCodeFormat(ctx, 3, Format{Pattern: "{SITE}-{KATEGORI}-{SITE}-{NO}", NoWidth: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := nextCode(ctx, long, long); !errors.Is(err, ErrCodeTooLong) {
		t.Errorf("too long = %v, want ErrCodeTooLong", err)
	}
}

func TestConfigTablesAreTenantIsolated(t *testing.T) {
	ctx := ctxOf(tenantB)
	for _, table := range []string{"asset_code_formats", "asset_code_counters", "asset_conditions", "failure_codes"} {
		var other int
		err := appDB.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM public.`+table+` WHERE tenant_id <> $1`, tenantB.String()).Scan(&other)
		})
		if err != nil || other != 0 {
			t.Errorf("%s: tenant B sees %d foreign rows (%v)", table, other, err)
		}
	}
}
