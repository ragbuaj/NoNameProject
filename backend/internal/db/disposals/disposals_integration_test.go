//go:build integration

package disposals_test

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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/disposals"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

var (
	ownerURL string
	appDB    *db.DB
	tenantA  tenant.ID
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
	tenantA = tenant.MustParse(uuid.NewString())
	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, tenantA.String(), "dsp-a-"+suffix)
		return err
	}); err != nil {
		return 0, err
	}
	defer cleanup()
	return m.Run(), nil
}

func cleanup() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		for _, stmt := range []string{
			`ALTER TABLE public.approval_actions DISABLE TRIGGER approval_actions_append_only`,
			`ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`,
			`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
			`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
			`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
			`UPDATE public.disposals SET current_approval_request_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			`UPDATE public.transfers SET current_approval_request_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			`UPDATE public.users SET employee_id = NULL WHERE tenant_id = public.current_tenant_id()`,
		} {
			if _, err := tx.Exec(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", stmt, err)
			}
		}
		for _, kind := range []string{"ACTION", "CAUSE", "SYMPTOM"} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.failure_codes WHERE tenant_id = public.current_tenant_id() AND kind = $1`, kind); err != nil {
				return fmt.Errorf("failure_codes(%s): %w", kind, err)
			}
		}
		for _, table := range []string{
			"disposals",
			"transfer_lines", "transfers",
			"approval_actions", "approval_request_steps", "approval_requests",
			"approval_delegations", "approval_rule_steps", "approval_rules",
			"asset_events", "assets",
			"asset_categories", "locations", "asset_conditions",
			"user_role_assignments", "role_permissions", "roles",
			"employees", "users", "departments", "sites", "companies",
		} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = public.current_tenant_id()`); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM public.tenants WHERE id = $1::uuid`, tenantA.String()); err != nil {
			return err
		}
		for _, enable := range []string{
			`ALTER TABLE public.asset_events ENABLE TRIGGER asset_events_append_only`,
			`ALTER TABLE public.approval_actions ENABLE TRIGGER approval_actions_append_only`,
		} {
			if _, err := tx.Exec(ctx, enable); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "cleanup:", err)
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
	companyID   uuid.UUID
	site1ID     uuid.UUID
	site2ID     uuid.UUID
	loc1ID      uuid.UUID
	dept1ID     uuid.UUID
	catID       uuid.UUID
	rootA       uuid.UUID
	childA      uuid.UUID
	rootB       uuid.UUID
	childB      uuid.UUID
	otherAsset  uuid.UUID
	mgrRoleID   uuid.UUID
	requesterID uuid.UUID
	site1MgrID  uuid.UUID
}

func seedFixture(t *testing.T, tid tenant.ID) fixture {
	t.Helper()
	var f fixture
	tag := uuid.NewString()[:8]
	ctx := t.Context()

	if err := asOwner(ctx, tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO public.companies (code, name) VALUES ($1, $2) RETURNING id`,
			"CO-"+tag, "PT Disposal "+tag).Scan(&f.companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Site Utama') RETURNING id`,
			f.companyID, "S1-"+tag).Scan(&f.site1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Site Lain') RETURNING id`,
			f.companyID, "S2-"+tag).Scan(&f.site2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', $3, 'Gudang A') RETURNING id`,
			f.companyID, f.site1ID, "L1-"+tag).Scan(&f.loc1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, $2, 'Operasional') RETURNING id`,
			f.companyID, "D1-"+tag).Scan(&f.dept1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.asset_categories (code, name) VALUES ($1, 'Mesin') RETURNING id`,
			"CAT-"+tag).Scan(&f.catID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, acquisition_cost)
			VALUES ($1, 'Genset A', $2, $3, $4, $5, $6, 25000000.00) RETURNING id`,
			"AST-RA-"+tag, f.catID, f.companyID, f.site1ID, f.loc1ID, f.dept1ID).Scan(&f.rootA); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, parent_asset_id, company_id, site_id, location_id, department_id)
			VALUES ($1, 'Alternator A', $2, $3, $4, $5, $6, $7) RETURNING id`,
			"AST-CA-"+tag, f.catID, f.rootA, f.companyID, f.site1ID, f.loc1ID, f.dept1ID).Scan(&f.childA); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, acquisition_cost)
			VALUES ($1, 'Pompa B', $2, $3, $4, $5, $6, 15000000.00) RETURNING id`,
			"AST-RB-"+tag, f.catID, f.companyID, f.site1ID, f.loc1ID, f.dept1ID).Scan(&f.rootB); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, parent_asset_id, company_id, site_id, location_id, department_id)
			VALUES ($1, 'Motor B', $2, $3, $4, $5, $6, $7) RETURNING id`,
			"AST-CB-"+tag, f.catID, f.rootB, f.companyID, f.site1ID, f.loc1ID, f.dept1ID).Scan(&f.childB); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id)
			VALUES ($1, 'Kompresor C', $2, $3, $4, $5, $6) RETURNING id`,
			"AST-OC-"+tag, f.catID, f.companyID, f.site1ID, f.loc1ID, f.dept1ID).Scan(&f.otherAsset); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM public.roles WHERE tenant_id = public.current_tenant_id() AND builtin_key = 'site_manager'`).Scan(&f.mgrRoleID); err != nil {
			return err
		}
		mkUser := func(sub, name string) (uuid.UUID, error) {
			var id uuid.UUID
			err := tx.QueryRow(ctx, `
				INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
				VALUES ('http://itest', $1, $2, $3, 'active') RETURNING id`,
				sub, sub+"@example.test", name).Scan(&id)
			return id, err
		}
		var err error
		if f.requesterID, err = mkUser("req-"+tag, "Requester Budi"); err != nil {
			return err
		}
		if f.site1MgrID, err = mkUser("mgr1-"+tag, "Manajer Site Utama"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, company_id, site_id, department_mode)
			VALUES ($1, $2, 'SITE', $3, $4, 'ALL')`,
			f.site1MgrID, f.mgrRoleID, f.companyID, f.site1ID); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("seedFixture: %v", err)
	}
	return f
}

func siteGrants(perm authz.Permission, companyID, siteID uuid.UUID) authz.Grants {
	return authz.NewGrants([]authz.Grant{{
		Permission: perm,
		DataScope:  authz.DataScopeAll,
		Scope: authz.Scope{
			Type:           authz.ScopeSite,
			CompanyID:      companyID,
			SiteID:         siteID,
			DepartmentMode: authz.DeptAll,
		},
		Sites: []uuid.UUID{siteID},
	}})
}

func TestDisposalLifecycleAndComponents(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantA)
	f := seedFixture(t, tenantA)

	appStore := approvals.NewStore(appDB, nil)
	dspStore := disposals.NewStore(appDB, appStore)
	dspStore.RegisterApprovalHook()

	docMode := approvals.SiteModeDocument
	if _, err := appStore.CreateRule(ctx, f.requesterID, approvals.RuleInput{
		Name:          "Disposal Site Manager",
		DocumentType:  approvals.DocDisposal,
		PriorityOrder: 10,
		IsActive:      true,
		Steps: []approvals.RuleStepInput{
			{
				StepNo:         1,
				ApproverType:   approvals.ApproverRole,
				RoleID:         &f.mgrRoleID,
				SiteMode:       &docMode,
				EscalationType: approvals.EscalateTenantAdmin,
			},
		},
	}); err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	assetScope := siteGrants(authz.AssetDisposalRequest, f.companyID, f.site1ID).Filter(authz.AssetDisposalRequest, assets.Data("a"))
	site1Scope := siteGrants(authz.AssetDisposalRequest, f.companyID, f.site1ID).Filter(authz.AssetDisposalRequest, disposals.Data("d"))
	site2Scope := siteGrants(authz.AssetRead, f.companyID, f.site2ID).Filter(authz.AssetRead, disposals.Data("d"))

	queryAsset := func(assetID uuid.UUID) (status string, parentID *uuid.UUID) {
		t.Helper()
		if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				SELECT status, parent_asset_id
				  FROM public.assets
				 WHERE tenant_id = public.current_tenant_id() AND id = $1`, assetID).Scan(&status, &parentID)
		}); err != nil {
			t.Fatalf("query asset %s: %v", assetID, err)
		}
		return status, parentID
	}

	eventTypes := func(assetID uuid.UUID) map[string]int {
		t.Helper()
		out := map[string]int{}
		if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `
				SELECT type
				  FROM public.asset_events
				 WHERE tenant_id = public.current_tenant_id() AND asset_id = $1`, assetID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var typ string
				if err := rows.Scan(&typ); err != nil {
					return err
				}
				out[typ]++
			}
			return rows.Err()
		}); err != nil {
			t.Fatalf("query asset_events %s: %v", assetID, err)
		}
		return out
	}

	// 1. DISPOSE_WITH_PARENT: both rootA and childA become DIHAPUSKAN with STATUS_CHANGED events.
	proceeds := "2000000.00"
	dspDate := "2026-12-20"
	d1, err := dspStore.Create(ctx, assetScope, f.requesterID, disposals.CreateInput{
		AssetID:         f.rootA,
		Method:          disposals.MethodSold,
		ComponentAction: disposals.ComponentDisposeWithParent,
		Reason:          "Unit genset sudah habis umur ekonomis",
		ProceedsAmount:  &proceeds,
		RecipientName:   "PT Pembeli Scrap",
		DisposalDate:    &dspDate,
	})
	if err != nil {
		t.Fatalf("Create d1: %v", err)
	}
	if d1.Status != disposals.StatusDraft || d1.ComponentCount != 1 {
		t.Fatalf("d1 = %+v, want DRAFT with ComponentCount=1", d1)
	}

	// Duplicate active disposal guard.
	if _, err := dspStore.Create(ctx, assetScope, f.requesterID, disposals.CreateInput{
		AssetID: f.rootA,
		Method:  disposals.MethodScrapped,
		Reason:  "Duplikat pengajuan penghapusan",
	}); !errors.Is(err, disposals.ErrAssetInActiveDisposal) {
		t.Fatalf("duplicate active disposal err = %v, want ErrAssetInActiveDisposal", err)
	}

	d1Sub, err := dspStore.Submit(ctx, site1Scope, f.requesterID, d1.ID, d1.Version)
	if err != nil {
		t.Fatalf("Submit d1: %v", err)
	}
	if d1Sub.Status != disposals.StatusDiajukan || d1Sub.CurrentApprovalRequestID == nil {
		t.Fatalf("d1Sub = %+v, want DIAJUKAN with approval request", d1Sub)
	}

	req1, err := appStore.Approve(ctx, f.site1MgrID, *d1Sub.CurrentApprovalRequestID, 1, "Disetujui penghapusan")
	if err != nil {
		t.Fatalf("Approve d1: %v", err)
	}
	if req1.Status != approvals.StatusApproved {
		t.Fatalf("req1 status = %s, want APPROVED", req1.Status)
	}

	d1Done, err := dspStore.Get(ctx, site1Scope, d1.ID)
	if err != nil {
		t.Fatalf("Get d1 after approve: %v", err)
	}
	if d1Done.Status != disposals.StatusDisetujui || d1Done.ApprovedAt == nil || d1Done.CompletedAt == nil {
		t.Fatalf("d1Done = %+v, want DISETUJUI with approved_at and completed_at", d1Done)
	}

	if st, _ := queryAsset(f.rootA); st != assets.StatusWrittenOff {
		t.Fatalf("rootA status = %s, want DIHAPUSKAN", st)
	}
	if st, _ := queryAsset(f.childA); st != assets.StatusWrittenOff {
		t.Fatalf("childA status = %s, want DIHAPUSKAN", st)
	}
	if ev := eventTypes(f.rootA); ev[assets.EventStatusChanged] != 1 {
		t.Fatalf("rootA events = %v, want STATUS_CHANGED=1", ev)
	}
	if ev := eventTypes(f.childA); ev[assets.EventStatusChanged] != 1 {
		t.Fatalf("childA events = %v, want STATUS_CHANGED=1", ev)
	}

	// Already disposed asset cannot be disposed again.
	if _, err := dspStore.Create(ctx, assetScope, f.requesterID, disposals.CreateInput{
		AssetID: f.rootA,
		Method:  disposals.MethodScrapped,
		Reason:  "Coba hapus ulang",
	}); !errors.Is(err, disposals.ErrAssetAlreadyDisposed) {
		t.Fatalf("disposed asset create err = %v, want ErrAssetAlreadyDisposed", err)
	}

	// 2. DETACH_IDLE: rootB becomes DIHAPUSKAN, childB becomes IDLE with parent_asset_id IS NULL and REMOVED + STATUS_CHANGED events.
	d2, err := dspStore.Create(ctx, assetScope, f.requesterID, disposals.CreateInput{
		AssetID:         f.rootB,
		Method:          disposals.MethodScrapped,
		ComponentAction: disposals.ComponentDetachIdle,
		Reason:          "Housing pompa retak, motor masih bisa dipakai",
	})
	if err != nil {
		t.Fatalf("Create d2: %v", err)
	}
	d2Sub, err := dspStore.Submit(ctx, site1Scope, f.requesterID, d2.ID, d2.Version)
	if err != nil {
		t.Fatalf("Submit d2: %v", err)
	}
	if _, err := appStore.Approve(ctx, f.site1MgrID, *d2Sub.CurrentApprovalRequestID, 1, "OK detach motor"); err != nil {
		t.Fatalf("Approve d2: %v", err)
	}

	if st, _ := queryAsset(f.rootB); st != assets.StatusWrittenOff {
		t.Fatalf("rootB status = %s, want DIHAPUSKAN", st)
	}
	if st, parentID := queryAsset(f.childB); st != assets.StatusIdle || parentID != nil {
		t.Fatalf("childB = (status=%s, parent=%v), want (IDLE, nil)", st, parentID)
	}
	if ev := eventTypes(f.rootB); ev[assets.EventStatusChanged] != 1 {
		t.Fatalf("rootB events = %v, want STATUS_CHANGED=1", ev)
	}
	if ev := eventTypes(f.childB); ev[assets.EventRemoved] != 1 || ev[assets.EventStatusChanged] != 1 {
		t.Fatalf("childB events = %v, want REMOVED=1, STATUS_CHANGED=1", ev)
	}

	// 3. Rejection (DITOLAK) + Cancel (DIBATALKAN).
	d3, err := dspStore.Create(ctx, assetScope, f.requesterID, disposals.CreateInput{
		AssetID: f.otherAsset,
		Method:  disposals.MethodDonated,
		Reason:  "Rencana donasi kompresor cadangan",
	})
	if err != nil {
		t.Fatalf("Create d3: %v", err)
	}
	d3Sub, err := dspStore.Submit(ctx, site1Scope, f.requesterID, d3.ID, d3.Version)
	if err != nil {
		t.Fatalf("Submit d3: %v", err)
	}
	if _, err := appStore.Reject(ctx, f.site1MgrID, *d3Sub.CurrentApprovalRequestID, 1, "Masih dibutuhkan sebagai cadangan"); err != nil {
		t.Fatalf("Reject d3: %v", err)
	}
	d3Rej, err := dspStore.Get(ctx, site1Scope, d3.ID)
	if err != nil {
		t.Fatalf("Get d3 after reject: %v", err)
	}
	if d3Rej.Status != disposals.StatusDitolak {
		t.Fatalf("d3 status = %s, want DITOLAK", d3Rej.Status)
	}
	d3Can, err := dspStore.Cancel(ctx, site1Scope, f.requesterID, d3Rej.ID, d3Rej.Version)
	if err != nil {
		t.Fatalf("Cancel d3: %v", err)
	}
	if d3Can.Status != disposals.StatusDibatalkan {
		t.Fatalf("d3 status = %s, want DIBATALKAN", d3Can.Status)
	}

	// 4. Site scope isolation: site1 sees all 3 disposals, site2 sees 0 and gets ErrNotFound on Get.
	list1, err := dspStore.List(ctx, site1Scope, disposals.ListFilter{})
	if err != nil {
		t.Fatalf("List site1: %v", err)
	}
	if list1.Total != 3 || list1.Summary.TotalApproved != 2 {
		t.Fatalf("site1 list = (total=%d, summary=%+v), want total=3, approved=2", list1.Total, list1.Summary)
	}

	list2, err := dspStore.List(ctx, site2Scope, disposals.ListFilter{})
	if err != nil {
		t.Fatalf("List site2: %v", err)
	}
	if list2.Total != 0 {
		t.Fatalf("site2 list total = %d, want 0", list2.Total)
	}
	if _, err := dspStore.Get(ctx, site2Scope, d1.ID); !errors.Is(err, disposals.ErrNotFound) {
		t.Fatalf("site2 Get err = %v, want ErrNotFound", err)
	}
}
