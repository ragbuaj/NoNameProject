//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded:
//
//	make test-integration
//
// The store runs as the real app login (DB_USER), so grants, RLS and the
// database rules are the production ones.
package meters_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/categories"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/meters"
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
	}{{&tenantA, "met-a-" + suffix}, {&tenantB, "met-b-" + suffix}} {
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
			// History cannot be deleted, not even by the owner: a test tenant
			// is the one place where the guards are lifted, for this transaction.
			for _, sql := range []string{
				`ALTER TABLE public.meter_readings DISABLE TRIGGER meter_readings_append_only`,
				`ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`,
				`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
				`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
				`DELETE FROM public.meter_readings WHERE tenant_id = public.current_tenant_id()`,
				`UPDATE public.users SET employee_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			} {
				if _, err := tx.Exec(ctx, sql); err != nil {
					return err
				}
			}
			for _, table := range []string{"asset_meters", "asset_events", "assets", "asset_code_counters", "asset_code_formats",
				"asset_categories", "locations", "asset_conditions", "user_role_assignments", "role_permissions",
				"roles", "employees", "users", "departments", "sites", "companies"} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = public.current_tenant_id()`); err != nil {
				return err
			}
			// DDL commits with the transaction: put the guards back.
			for _, sql := range []string{
				`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
				`ALTER TABLE public.asset_events ENABLE TRIGGER asset_events_append_only`,
				`ALTER TABLE public.meter_readings ENABLE TRIGGER meter_readings_append_only`,
			} {
				if _, err := tx.Exec(ctx, sql); err != nil {
					return err
				}
			}
			return nil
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
// departments, a user, and one asset in the first site and department.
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
	cat, err := categories.NewStore(appDB).CreateCategory(ctxOf(id), categories.Input{Code: "K" + tag, Name: "Alat berat", IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	a, err := assets.NewStore(appDB).Create(w.as(authz.AssetManage), w.actor, assets.Input{
		Name: "Excavator", CategoryID: cat.ID, LocationID: loc, DepartmentID: w.dept, Status: assets.StatusActive,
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

// newMeter makes a meter on the world's asset, with a first reading unless
// initial is empty.
func newMeter(t *testing.T, w world, name, unit, initial string) meters.Meter {
	t.Helper()
	m, err := meters.NewStore(appDB).Create(w.as(authz.AssetManage), w.actor, w.asset.ID, meters.Input{Name: name, Unit: unit, InitialValue: initial})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func assetEvents(t *testing.T, w world) string {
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
	return strings.Join(types, ",")
}

func fieldCode(err error, field string) string {
	var fe *meters.FieldsError
	if errors.As(err, &fe) {
		return fe.Fields[field]
	}
	return ""
}

func pgCode(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

type logRow struct {
	Seq              int
	Kind, Value, Dlt string
}

// chain reads a meter's log as the owner, in order.
func chain(t *testing.T, w world, meterID uuid.UUID) []logRow {
	t.Helper()
	var out []logRow
	err := asOwner(context.Background(), w.id, func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), `SELECT seq, kind, value::text, delta::text FROM public.meter_readings WHERE meter_id = $1 ORDER BY seq`, meterID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r logRow
			if err := rows.Scan(&r.Seq, &r.Kind, &r.Value, &r.Dlt); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// assertSound checks, from the raw rows, that the log is a gap-free chain
// where only RESETs go down and each delta is the step from the row before.
func assertSound(t *testing.T, w world, meterID uuid.UUID) []logRow {
	t.Helper()
	rows := chain(t, w, meterID)
	for i, r := range rows {
		if r.Seq != i+1 {
			t.Fatalf("row %d has seq %d: the log has a gap or a branch: %+v", i, r.Seq, rows)
		}
		if i == 0 {
			continue
		}
		var ok bool
		err := asOwner(context.Background(), w.id, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), `
				SELECT CASE WHEN $3 = 'RESET' THEN $4::numeric = 0
				            ELSE $1::numeric >= $2::numeric AND $4::numeric = $1::numeric - $2::numeric END`,
				r.Value, rows[i-1].Value, r.Kind, r.Dlt).Scan(&ok)
		})
		if err != nil || !ok {
			t.Fatalf("row %d is not a legal step from row %d (%v): %+v", i, i-1, err, rows)
		}
	}
	return rows
}

func TestLifecycleAndHistory(t *testing.T) {
	w := newWorld(t, tenantA)
	s := meters.NewStore(appDB)
	ctx := w.as(authz.AssetManage, authz.AssetRead)

	m := newMeter(t, w, "Jam operasi", "jam", "1000.00")
	if m.Latest == nil || m.Latest.Value != "1000.00" || m.Latest.Delta != "0.00" || m.Latest.Seq != 1 {
		t.Fatalf("first reading = %+v", m.Latest)
	}
	// A meter's name is unique on the asset, case aside.
	if _, err := s.Create(ctx, w.actor, w.asset.ID, meters.Input{Name: "JAM OPERASI", Unit: "jam"}); !errors.Is(err, meters.ErrNameTaken) {
		t.Errorf("same name twice = %v, want ErrNameTaken", err)
	}
	// A second meter with its own unit, no reading yet.
	km, err := s.Create(ctx, w.actor, w.asset.ID, meters.Input{Name: "Odometer", Unit: "km"})
	if err != nil || km.Latest != nil {
		t.Fatalf("odometer = %+v, %v", km, err)
	}

	for _, v := range []string{"1000.00", "1012.50", "1012.50", "1100"} {
		if _, err := s.Record(ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: v}); err != nil {
			t.Fatalf("record %s: %v", v, err)
		}
	}
	// Going down is refused, and leaves nothing behind.
	before := len(chain(t, w, m.ID))
	_, err = s.Record(ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: "1099.99"})
	if fieldCode(err, "value") != "backwards" {
		t.Fatalf("a lower reading = %v, want value=backwards", err)
	}
	if after := len(chain(t, w, m.ID)); after != before {
		t.Errorf("a refused reading was stored: %d -> %d rows", before, after)
	}

	// A reset needs a reason, and a meter with a log.
	if _, err := s.Reset(ctx, w.actor, w.asset.ID, m.ID, meters.ResetInput{Value: "0"}); fieldCode(err, "reason") != "required" {
		t.Errorf("reset without a reason = %v", err)
	}
	if _, err := s.Reset(ctx, w.actor, w.asset.ID, m.ID, meters.ResetInput{Value: "0", Reason: "  "}); fieldCode(err, "reason") != "required" {
		t.Errorf("reset with a blank reason = %v", err)
	}
	if _, err := s.Reset(ctx, w.actor, w.asset.ID, km.ID, meters.ResetInput{Value: "0", Reason: "meter diganti"}); fieldCode(err, "value") != "no_baseline" {
		t.Errorf("reset of an empty meter = %v", err)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE action = 'meter.reset'`); n != 0 {
		t.Errorf("audit rows for refused resets = %d", n)
	}

	rs, err := s.Reset(ctx, w.actor, w.asset.ID, m.ID, meters.ResetInput{Value: "0", Reason: "Hour meter diganti baru"})
	if err != nil || rs.Kind != meters.KindReset || rs.Delta != "0.00" || rs.Reason == nil {
		t.Fatalf("reset = %+v, %v", rs, err)
	}
	// After the reset the new baseline rules: lower than it is refused again.
	if _, err := s.Record(ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: "5"}); err != nil {
		t.Fatalf("5 after reset to 0: %v", err)
	}
	if _, err := s.Record(ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: "4.99"}); fieldCode(err, "value") != "backwards" {
		t.Errorf("lower than the post-reset reading = %v", err)
	}
	assertSound(t, w, m.ID)

	// History: the meters and the reset are in the asset's timeline, plain
	// readings are not. The audit trail has the same, without the reason.
	if got := assetEvents(t, w); got != "CREATED,METER_ADDED,METER_ADDED,METER_RESET" {
		t.Errorf("events = %s", got)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE action = 'meter.created' AND data->>'asset_id' = $1`, w.asset.ID.String()); n != 2 {
		t.Errorf("meter.created rows = %d, want 2", n)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE action = 'meter.reset' AND entity_id = $1 AND data->>'from' = '1100.00' AND data->>'to' = '0.00'`, m.ID); n != 1 {
		t.Errorf("meter.reset rows = %d, want 1", n)
	}
	if n := ownerCount(t, w.id, `SELECT count(*) FROM public.audit_log WHERE entity_id = $1 AND data::text ILIKE '%diganti%'`, m.ID); n != 0 {
		t.Error("the reset reason leaked into the audit data")
	}

	list, err := s.List(ctx, readScope(ctx), w.asset.ID)
	if err != nil || len(list) != 2 || list[0].Name != "Jam operasi" || list[0].Latest == nil || list[0].Latest.Value != "5.00" || list[1].Latest != nil {
		t.Fatalf("list = %+v, %v", list, err)
	}

	// The log pages newest first: 1 initial + 4 readings + reset + 1 = 7.
	p1, err := s.Readings(ctx, readScope(ctx), w.asset.ID, m.ID, 0, 3)
	if err != nil || len(p1.Items) != 3 || p1.Next == nil || p1.Items[0].Value != "5.00" {
		t.Fatalf("page 1 = %+v, %v", p1, err)
	}
	p2, err := s.Readings(ctx, readScope(ctx), w.asset.ID, m.ID, *p1.Next, 100)
	if err != nil || len(p2.Items) != 4 || p2.Next != nil || p2.Items[len(p2.Items)-1].Seq != 1 {
		t.Fatalf("page 2 = %+v, %v", p2, err)
	}
}

func TestDecimalsAreExact(t *testing.T) {
	w := newWorld(t, tenantA)
	s := meters.NewStore(appDB)
	ctx := w.as(authz.AssetManage)
	m := newMeter(t, w, "Tangki", "liter", "0.10")
	r, err := s.Record(ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: "0.30"})
	if err != nil || r.Delta != "0.20" {
		t.Fatalf("0.30 after 0.10: delta = %q, %v (a float would give 0.19999999999999998)", r.Delta, err)
	}
	if r, err = s.Record(ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: "999999999999.99"}); err != nil || r.Value != "999999999999.99" {
		t.Errorf("largest value = %+v, %v", r, err)
	}
	for _, bad := range []string{"", " ", "-1", "1e3", "1,5", "1.234", "NaN", "Infinity", "0x10", "1000000000000", "1.", ".5", "12 3"} {
		if _, err := s.Record(ctx, w.actor, w.asset.ID, m.ID, meters.ReadInput{Value: bad}); fieldCode(err, "value") != "invalid" {
			t.Errorf("%q = %v, want value=invalid", bad, err)
		}
	}
}
