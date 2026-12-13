//go:build integration

package workrequests_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workrequests"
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
	for _, tc := range []struct {
		id   *tenant.ID
		slug string
	}{{&tenantA, "wr-a-" + suffix}, {&tenantB, "wr-b-" + suffix}} {
		*tc.id = tenant.MustParse(uuid.NewString())
		if err := asOwner(ctx, *tc.id, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, tc.id.String(), tc.slug)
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
			// Disable asset_events before audit_log to match production write lock order.
			for _, stmt := range []string{
				`ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`,
				`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
				`DELETE FROM public.audit_log WHERE tenant_id = $1::uuid`,
				`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
				`UPDATE public.users SET employee_id = NULL WHERE tenant_id = $1::uuid`,
			} {
				var err error
				if stmt[0] == 'A' {
					_, err = tx.Exec(ctx, stmt)
				} else {
					_, err = tx.Exec(ctx, stmt, id.String())
				}
				if err != nil {
					return fmt.Errorf("%s: %w", stmt, err)
				}
			}
			for _, table := range []string{
				"work_request_photos", "work_requests", "asset_events", "assets",
				"asset_categories", "locations", "asset_conditions",
				"user_role_assignments", "role_permissions", "roles",
				"employees", "users", "departments", "sites", "companies",
			} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = $1::uuid`, id.String()); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = $1::uuid`, id.String()); err != nil {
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

type fixture struct {
	companyID  uuid.UUID
	site1ID    uuid.UUID
	site2ID    uuid.UUID
	deptID     uuid.UUID
	asset1ID   uuid.UUID
	asset2ID   uuid.UUID
	reporterID uuid.UUID
	supID      uuid.UUID
}

func seedFixture(t *testing.T, tid tenant.ID) fixture {
	t.Helper()
	var f fixture
	tag := uuid.NewString()[:8]
	if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.companies (code, name) VALUES ($1, $2) RETURNING id`,
			"CO-"+tag, "PT Test "+tag).Scan(&f.companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, $3) RETURNING id`,
			f.companyID, "S1-"+tag, "Site Satu").Scan(&f.site1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, $3) RETURNING id`,
			f.companyID, "S2-"+tag, "Site Dua").Scan(&f.site2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.departments (company_id, code, name) VALUES ($1, $2, $3) RETURNING id`,
			f.companyID, "D-"+tag, "Maintenance").Scan(&f.deptID); err != nil {
			return err
		}
		var catID, loc1ID, loc2ID uuid.UUID
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.asset_categories (code, name) VALUES ($1, $2) RETURNING id`,
			"CAT-"+tag, "Pompa").Scan(&catID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', $3, $4) RETURNING id`,
			f.companyID, f.site1ID, "L1-"+tag, "Ruang Pompa 1").Scan(&loc1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', $3, $4) RETURNING id`,
			f.companyID, f.site2ID, "L2-"+tag, "Ruang Pompa 2").Scan(&loc2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			"AST1-"+tag, "Pompa Sentrifugal", catID, f.companyID, f.site1ID, loc1ID, f.deptID).Scan(&f.asset1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			"AST2-"+tag, "Kompresor Utama", catID, f.companyID, f.site2ID, loc2ID, f.deptID).Scan(&f.asset2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.users (idp_issuer, idp_subject, display_name) VALUES ('https://idp.test', $1, 'Budi Pelapor') RETURNING id`,
			"rep-"+tag).Scan(&f.reporterID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.users (idp_issuer, idp_subject, display_name) VALUES ('https://idp.test', $1, 'Siti Supervisor') RETURNING id`,
			"sup-"+tag).Scan(&f.supID); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("seedFixture: %v", err)
	}
	return f
}

func siteScope(perm authz.Permission, companyID, siteID uuid.UUID, dt authz.DataType) authz.Scoped {
	g := authz.NewGrants([]authz.Grant{{
		Permission: perm,
		Scope: authz.Scope{
			Type:           authz.ScopeSite,
			CompanyID:      companyID,
			SiteID:         siteID,
			DepartmentMode: authz.DeptAll,
		},
		Sites:     []uuid.UUID{siteID},
		DataScope: authz.DataScopeAll,
	}})
	return g.Filter(perm, dt)
}

func tenantScope(perm authz.Permission, dt authz.DataType) authz.Scoped {
	g := authz.NewGrants([]authz.Grant{{
		Permission: perm,
		Scope: authz.Scope{
			Type:           authz.ScopeTenant,
			DepartmentMode: authz.DeptAll,
		},
		DataScope: authz.DataScopeAll,
	}})
	return g.Filter(perm, dt)
}

func TestWorkRequestLifecycleAndIsolation(t *testing.T) {
	store := workrequests.NewStore(appDB)
	fA := seedFixture(t, tenantA)
	ctxA := tenant.WithID(t.Context(), tenantA)
	ctxB := tenant.WithID(t.Context(), tenantB)

	assetScopeS1 := siteScope(authz.DamageReportCreate, fA.companyID, fA.site1ID, assets.Data("a"))
	reqScopeS1 := siteScope(authz.WOCreate, fA.companyID, fA.site1ID, workrequests.Data("r"))
	reqScopeS2 := siteScope(authz.WOCreate, fA.companyID, fA.site2ID, workrequests.Data("r"))
	reqScopeAll := tenantScope(authz.WOCreate, workrequests.Data("r"))

	// Out-of-scope asset must fail with ErrNotFound (IDOR protection).
	if _, err := store.Create(ctxA, fA.reporterID, assetScopeS1, workrequests.CreateInput{
		AssetID: fA.asset2ID,
		Title:   "Kompresor berisik",
		Urgency: workrequests.UrgencyHigh,
	}); !errors.Is(err, workrequests.ErrNotFound) {
		t.Fatalf("Create out-of-scope asset = %v, want ErrNotFound", err)
	}

	// Create in-scope work request.
	wr, err := store.Create(ctxA, fA.reporterID, assetScopeS1, workrequests.CreateInput{
		AssetID:     fA.asset1ID,
		Title:       "Seal pompa bocor",
		Description: "Terlihat rembesan oli sejak pagi",
		Urgency:     workrequests.UrgencyCritical,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if wr.Status != workrequests.StatusOpen || wr.Version != 1 {
		t.Fatalf("unexpected initial state: status=%s version=%d", wr.Status, wr.Version)
	}
	if wr.SiteID != fA.site1ID || wr.CompanyID != fA.companyID || wr.ReporterName != "Budi Pelapor" {
		t.Fatalf("unexpected joined/copied fields: %+v", wr)
	}

	// Verify asset_events and audit_log rows were written in the same transaction.
	var eventCount, auditCount int
	if err := asOwner(t.Context(), tenantA, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(),
			`SELECT count(*) FROM public.asset_events WHERE asset_id = $1 AND type = 'DAMAGE_REPORTED'`,
			fA.asset1ID).Scan(&eventCount); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(),
			`SELECT count(*) FROM public.audit_log WHERE entity_type = 'work_request' AND entity_id = $1 AND action = 'work_request.created'`,
			wr.ID).Scan(&auditCount)
	}); err != nil {
		t.Fatalf("check events/audit: %v", err)
	}
	if eventCount != 1 || auditCount != 1 {
		t.Fatalf("eventCount=%d auditCount=%d, want 1 and 1", eventCount, auditCount)
	}

	// Tenant isolation: tenant B cannot see tenant A's request even with tenant-wide scope.
	if _, err := store.Get(ctxB, fA.supID, reqScopeAll, false, wr.ID); !errors.Is(err, workrequests.ErrNotFound) {
		t.Fatalf("cross-tenant Get = %v, want ErrNotFound", err)
	}

	// Reporter can see own request with empty scope + includeOwn=true.
	gotOwn, err := store.Get(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID)
	if err != nil || gotOwn.ID != wr.ID {
		t.Fatalf("Get own = (%v, %v)", gotOwn.ID, err)
	}

	// Supervisor in site 2 cannot see site 1 request.
	if _, err := store.Get(ctxA, fA.supID, reqScopeS2, false, wr.ID); !errors.Is(err, workrequests.ErrNotFound) {
		t.Fatalf("Get out-of-scope = %v, want ErrNotFound", err)
	}

	// Photo lifecycle: pending -> ready, delete pending, max 5 limit.
	p1, err := store.CreatePhoto(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID, "bocor-1.jpg", "image/jpeg", 2048)
	if err != nil {
		t.Fatalf("CreatePhoto p1: %v", err)
	}
	p2, err := store.CreatePhoto(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID, "bocor-2.png", "image/png", 4096)
	if err != nil {
		t.Fatalf("CreatePhoto p2: %v", err)
	}
	if _, err := store.MarkPhotoReady(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID, p1.ID); err != nil {
		t.Fatalf("MarkPhotoReady p1: %v", err)
	}
	// Idempotent second call.
	if _, err := store.MarkPhotoReady(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID, p1.ID); err != nil {
		t.Fatalf("MarkPhotoReady p1 repeat: %v", err)
	}

	// List should return only READY photos (p1, not pending p2).
	list, err := store.List(ctxA, fA.supID, reqScopeS1, false, workrequests.ListFilter{
		Status:  workrequests.StatusOpen,
		Urgency: workrequests.UrgencyCritical,
		Query:   "Seal pompa",
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || len(list[0].Photos) != 1 || list[0].Photos[0].ID != p1.ID {
		t.Fatalf("List photos = %+v, want 1 ready photo (%s)", list, p1.ID)
	}

	// DeletePendingPhoto removes p2 (PENDING) but never touches p1 (READY).
	delReady, err := store.DeletePendingPhoto(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID, p1.ID)
	if err != nil || delReady {
		t.Fatalf("DeletePendingPhoto(READY) = (%v, %v), want (false, nil)", delReady, err)
	}
	delPending, err := store.DeletePendingPhoto(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID, p2.ID)
	if err != nil || !delPending {
		t.Fatalf("DeletePendingPhoto(PENDING) = (%v, %v), want (true, nil)", delPending, err)
	}

	// Fill up to MaxPhotosPerRequest and verify 6th fails with ErrTooManyPhotos.
	for i := 1; i < workrequests.MaxPhotosPerRequest; i++ {
		if _, err := store.CreatePhoto(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID, fmt.Sprintf("extra-%d.jpg", i), "image/jpeg", 1024); err != nil {
			t.Fatalf("CreatePhoto extra %d: %v", i, err)
		}
	}
	if _, err := store.CreatePhoto(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID, "overflow.jpg", "image/jpeg", 1024); !errors.Is(err, workrequests.ErrTooManyPhotos) {
		t.Fatalf("CreatePhoto 6th = %v, want ErrTooManyPhotos", err)
	}

	// Out-of-scope supervisor cannot verify.
	if _, err := store.Verify(ctxA, fA.supID, reqScopeS2, wr.ID, wr.Version, "ok"); !errors.Is(err, workrequests.ErrNotFound) {
		t.Fatalf("Verify out-of-scope = %v, want ErrNotFound", err)
	}

	// Version mismatch fails with ErrVersionConflict.
	if _, err := store.Verify(ctxA, fA.supID, reqScopeS1, wr.ID, wr.Version+1, "ok"); !errors.Is(err, workrequests.ErrVersionConflict) {
		t.Fatalf("Verify stale version = %v, want ErrVersionConflict", err)
	}

	// Verify succeeds.
	verified, err := store.Verify(ctxA, fA.supID, reqScopeS1, wr.ID, wr.Version, "Valid, lanjutkan ke WO")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if verified.Status != workrequests.StatusVerified || verified.Version != 2 || verified.VerifierName != "Siti Supervisor" {
		t.Fatalf("verified = %+v", verified)
	}

	// Re-verifying with current version fails with ErrAlreadyDecided.
	if _, err := store.Verify(ctxA, fA.supID, reqScopeS1, wr.ID, verified.Version, "ulang"); !errors.Is(err, workrequests.ErrAlreadyDecided) {
		t.Fatalf("Verify already decided = %v, want ErrAlreadyDecided", err)
	}

	// Uploading photo to already-verified request fails with ErrAlreadyDecided.
	if _, err := store.CreatePhoto(ctxA, fA.reporterID, authz.Scoped{}, true, wr.ID, "late.jpg", "image/jpeg", 1024); !errors.Is(err, workrequests.ErrAlreadyDecided) {
		t.Fatalf("CreatePhoto on verified = %v, want ErrAlreadyDecided", err)
	}

	// Reject flow: create second request and reject it.
	wr2, err := store.Create(ctxA, fA.reporterID, assetScopeS1, workrequests.CreateInput{
		AssetID: fA.asset1ID,
		Title:   "Laporan duplikat",
	})
	if err != nil {
		t.Fatalf("Create wr2: %v", err)
	}
	if _, err := store.Reject(ctxA, fA.supID, reqScopeS1, wr2.ID, wr2.Version, "  "); !errors.Is(err, workrequests.ErrReasonRequired) {
		t.Fatalf("Reject blank reason = %v, want ErrReasonRequired", err)
	}
	rejected, err := store.Reject(ctxA, fA.supID, reqScopeS1, wr2.ID, wr2.Version, "Sudah dicatat di laporan sebelumnya")
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if rejected.Status != workrequests.StatusRejected || rejected.Version != 2 || rejected.RejectionReason != "Sudah dicatat di laporan sebelumnya" {
		t.Fatalf("rejected = %+v", rejected)
	}
}
