//go:build integration

package transfers_test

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
	"github.com/ragbuaj/NoNameProject/backend/internal/db/transfers"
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
		_, err := tx.Exec(ctx, `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, tenantA.String(), "tr-a-"+suffix)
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
			`DELETE FROM public.audit_log WHERE tenant_id = $1::uuid`,
			`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
			`UPDATE public.transfers SET current_approval_request_id = NULL WHERE tenant_id = $1::uuid`,
			`UPDATE public.users SET employee_id = NULL WHERE tenant_id = $1::uuid`,
		} {
			var err error
			if stmt[0] == 'A' {
				_, err = tx.Exec(ctx, stmt)
			} else {
				_, err = tx.Exec(ctx, stmt, tenantA.String())
			}
			if err != nil {
				return fmt.Errorf("%s: %w", stmt, err)
			}
		}
		for _, kind := range []string{"ACTION", "CAUSE", "SYMPTOM"} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.failure_codes WHERE tenant_id = $1::uuid AND kind = $2`, tenantA.String(), kind); err != nil {
				return fmt.Errorf("failure_codes(%s): %w", kind, err)
			}
		}
		for _, table := range []string{
			"transfer_lines", "transfers",
			"approval_actions", "approval_request_steps", "approval_requests",
			"approval_delegations", "approval_rule_steps", "approval_rules",
			"asset_events", "assets",
			"asset_categories", "locations", "asset_conditions",
			"user_role_assignments", "role_permissions", "roles",
			"employees", "users", "departments", "sites", "companies",
		} {
			if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = $1::uuid`, tenantA.String()); err != nil {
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
	site3ID     uuid.UUID
	loc1ID      uuid.UUID
	loc2ID      uuid.UUID
	dept1ID     uuid.UUID
	dept2ID     uuid.UUID
	catID       uuid.UUID
	emp1ID      uuid.UUID
	emp2ID      uuid.UUID
	rootAssetID uuid.UUID
	childID     uuid.UUID
	otherAsset  uuid.UUID
	condBaikID  uuid.UUID
	condRusakID uuid.UUID
	mgrRoleID   uuid.UUID
	requesterID uuid.UUID
	site1MgrID  uuid.UUID
	site2MgrID  uuid.UUID
}

func seedFixture(t *testing.T, tid tenant.ID) fixture {
	t.Helper()
	var f fixture
	tag := uuid.NewString()[:8]
	ctx := t.Context()

	if err := asOwner(ctx, tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO public.companies (code, name) VALUES ($1, $2) RETURNING id`,
			"CO-"+tag, "PT Transfer "+tag).Scan(&f.companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Site Asal') RETURNING id`,
			f.companyID, "S1-"+tag).Scan(&f.site1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Site Tujuan') RETURNING id`,
			f.companyID, "S2-"+tag).Scan(&f.site2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, code, name) VALUES ($1, $2, 'Site Lain') RETURNING id`,
			f.companyID, "S3-"+tag).Scan(&f.site3ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', $3, 'Gudang Asal') RETURNING id`,
			f.companyID, f.site1ID, "L1-"+tag).Scan(&f.loc1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', $3, 'Gudang Tujuan') RETURNING id`,
			f.companyID, f.site2ID, "L2-"+tag).Scan(&f.loc2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, $2, 'Operasional') RETURNING id`,
			f.companyID, "D1-"+tag).Scan(&f.dept1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, $2, 'Produksi') RETURNING id`,
			f.companyID, "D2-"+tag).Scan(&f.dept2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.asset_categories (code, name) VALUES ($1, 'Mesin') RETURNING id`,
			"CAT-"+tag).Scan(&f.catID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.employees (company_id, site_id, department_id, employee_no, name) VALUES ($1, $2, $3, $4, 'Custodian Asal') RETURNING id`,
			f.companyID, f.site1ID, f.dept1ID, "EMP1-"+tag).Scan(&f.emp1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO public.employees (company_id, site_id, department_id, employee_no, name) VALUES ($1, $2, $3, $4, 'Custodian Tujuan') RETURNING id`,
			f.companyID, f.site2ID, f.dept2ID, "EMP2-"+tag).Scan(&f.emp2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id() AND code = 'BAIK'`).Scan(&f.condBaikID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id() AND code = 'RUSAK_RINGAN'`).Scan(&f.condRusakID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id, custodian_employee_id, condition_id)
			VALUES ($1, 'Genset Utama', $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			"AST-ROOT-"+tag, f.catID, f.companyID, f.site1ID, f.loc1ID, f.dept1ID, f.emp1ID, f.condBaikID).Scan(&f.rootAssetID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, parent_asset_id, company_id, site_id, location_id, department_id, custodian_employee_id, condition_id)
			VALUES ($1, 'Alternator Komponen', $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
			"AST-CHILD-"+tag, f.catID, f.rootAssetID, f.companyID, f.site1ID, f.loc1ID, f.dept1ID, f.emp1ID, f.condBaikID).Scan(&f.childID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id)
			VALUES ($1, 'Kompresor Cadangan', $2, $3, $4, $5, $6) RETURNING id`,
			"AST-OTHER-"+tag, f.catID, f.companyID, f.site1ID, f.loc1ID, f.dept1ID).Scan(&f.otherAsset); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM public.roles WHERE tenant_id = $1::uuid AND builtin_key = 'site_manager'`,
			tid.String()).Scan(&f.mgrRoleID); err != nil {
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
		if f.requesterID, err = mkUser("req-"+tag, "Requester Andi"); err != nil {
			return err
		}
		if f.site1MgrID, err = mkUser("mgr1-"+tag, "Manajer Asal"); err != nil {
			return err
		}
		if f.site2MgrID, err = mkUser("mgr2-"+tag, "Manajer Tujuan"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, company_id, site_id, department_mode)
			VALUES ($1, $2, 'SITE', $3, $4, 'ALL'),
			       ($5, $2, 'SITE', $3, $6, 'ALL')`,
			f.site1MgrID, f.mgrRoleID, f.companyID, f.site1ID,
			f.site2MgrID, f.site2ID); err != nil {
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

func tenantGrants(perm authz.Permission) authz.Grants {
	return authz.NewGrants([]authz.Grant{{
		Permission: perm,
		DataScope:  authz.DataScopeAll,
		Scope: authz.Scope{
			Type:           authz.ScopeTenant,
			DepartmentMode: authz.DeptAll,
		},
	}})
}

func TestTransferEndToEndAndSubtreeMove(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantA)
	f := seedFixture(t, tenantA)

	appStore := approvals.NewStore(appDB, nil)
	trStore := transfers.NewStore(appDB, appStore)
	trStore.RegisterApprovalHook()

	docMode := approvals.SiteModeDocument
	destMode := approvals.SiteModeDestination
	if _, err := appStore.CreateRule(ctx, f.requesterID, approvals.RuleInput{
		Name:          "Transfer 2-Step Origin to Destination",
		DocumentType:  approvals.DocTransfer,
		PriorityOrder: 10,
		IsActive:      true,
		Steps: []approvals.RuleStepInput{
			{
				StepNo:         1,
				ApproverType:   approvals.ApproverRole,
				RoleID:         &f.mgrRoleID,
				SiteMode:       &docMode,
				EscalationType: approvals.EscalateNextStep,
			},
			{
				StepNo:         2,
				ApproverType:   approvals.ApproverRole,
				RoleID:         &f.mgrRoleID,
				SiteMode:       &destMode,
				EscalationType: approvals.EscalateTenantAdmin,
			},
		},
	}); err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	assetScope := siteGrants(authz.AssetTransferRequest, f.companyID, f.site1ID).Filter(authz.AssetTransferRequest, assets.Data("a"))
	originScope := siteGrants(authz.AssetTransferRequest, f.companyID, f.site1ID).Filter(authz.AssetTransferRequest, transfers.OriginData("t"))
	destScope := siteGrants(authz.AssetManage, f.companyID, f.site2ID).Filter(authz.AssetManage, transfers.DestinationData("t"))

	// Installed component cannot be transferred separately.
	_, err := trStore.Create(ctx, assetScope, f.requesterID, transfers.CreateInput{
		ToSiteID:     f.site2ID,
		ToLocationID: f.loc2ID,
		Reason:       "Coba kirim komponen saja",
		Lines:        []transfers.CreateLineInput{{AssetID: f.childID}},
	})
	var ve *transfers.ValidationError
	if !errors.As(err, &ve) || ve.Fields["lines.asset_id"] != "is_component" {
		t.Fatalf("create with component err = %v, want lines.asset_id=is_component", err)
	}

	// Create DRAFT transfer for root asset (which has installed child component).
	created, err := trStore.Create(ctx, assetScope, f.requesterID, transfers.CreateInput{
		ToSiteID:              f.site2ID,
		ToLocationID:          f.loc2ID,
		ToDepartmentID:        &f.dept2ID,
		ToCustodianEmployeeID: &f.emp2ID,
		Reason:                "Relokasi genset ke Site Tujuan",
		Lines:                 []transfers.CreateLineInput{{AssetID: f.rootAssetID, Notes: "Termasuk alternator"}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Status != transfers.StatusDraft {
		t.Fatalf("status = %s, want DRAFT", created.Status)
	}
	if len(created.Lines) != 1 || created.Lines[0].ComponentCount != 1 {
		t.Fatalf("lines = %+v, want 1 line with ComponentCount=1", created.Lines)
	}

	// Same asset cannot be added to another active transfer.
	if _, err := trStore.Create(ctx, assetScope, f.requesterID, transfers.CreateInput{
		ToSiteID:     f.site2ID,
		ToLocationID: f.loc2ID,
		Reason:       "Duplikat transfer aktif",
		Lines:        []transfers.CreateLineInput{{AssetID: f.rootAssetID}},
	}); !errors.Is(err, transfers.ErrAssetInActiveTransfer) {
		t.Fatalf("duplicate active transfer err = %v, want ErrAssetInActiveTransfer", err)
	}

	// Submit -> DIAJUKAN.
	submitted, err := trStore.Submit(ctx, originScope, f.requesterID, created.ID, created.Version)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if submitted.Status != transfers.StatusDiajukan || submitted.CurrentApprovalRequestID == nil {
		t.Fatalf("submitted = %+v, want DIAJUKAN with approval request", submitted)
	}
	reqID := *submitted.CurrentApprovalRequestID

	// Step 1: destination manager cannot approve yet, origin manager can.
	if _, err := appStore.Approve(ctx, f.site2MgrID, reqID, 1, "too early"); !errors.Is(err, approvals.ErrNotApprover) {
		t.Fatalf("step 1 by dest mgr err = %v, want ErrNotApprover", err)
	}
	req1, err := appStore.Approve(ctx, f.site1MgrID, reqID, 1, "Disetujui asal")
	if err != nil {
		t.Fatalf("Approve step 1: %v", err)
	}
	if req1.Status != approvals.StatusPending || req1.CurrentStepNo != 2 {
		t.Fatalf("after step 1: status=%s step=%d, want PENDING step 2", req1.Status, req1.CurrentStepNo)
	}
	if req1.Steps[1].ResolvedSiteID == nil || *req1.Steps[1].ResolvedSiteID != f.site2ID {
		t.Fatalf("step 2 resolved_site_id = %v, want %s", req1.Steps[1].ResolvedSiteID, f.site2ID)
	}

	// Step 2: origin manager cannot approve, destination manager approves -> DISETUJUI.
	if _, err := appStore.Approve(ctx, f.site1MgrID, reqID, req1.Version, "wrong site"); !errors.Is(err, approvals.ErrNotApprover) {
		t.Fatalf("step 2 by origin mgr err = %v, want ErrNotApprover", err)
	}
	req2, err := appStore.Approve(ctx, f.site2MgrID, reqID, req1.Version, "Disetujui tujuan")
	if err != nil {
		t.Fatalf("Approve step 2: %v", err)
	}
	if req2.Status != approvals.StatusApproved {
		t.Fatalf("after step 2: status = %s, want APPROVED", req2.Status)
	}

	allReadScope := tenantGrants(authz.AssetRead).Filter(authz.AssetRead, transfers.Data("t"))
	approved, err := trStore.Get(ctx, allReadScope, created.ID)
	if err != nil {
		t.Fatalf("Get after approve: %v", err)
	}
	if approved.Status != transfers.StatusDisetujui || approved.ApprovedAt == nil {
		t.Fatalf("after approve: status=%s approved_at=%v, want DISETUJUI", approved.Status, approved.ApprovedAt)
	}

	// Ship -> DALAM_PERJALANAN; assets MUST still remain at origin site!
	shipped, err := trStore.Ship(ctx, originScope, f.site1MgrID, approved.ID, transfers.ShipInput{
		Version:     approved.Version,
		ShippingRef: "SJ-MUT-001",
		LineConditions: []transfers.ShipLineCondition{
			{AssetID: f.rootAssetID, ShippedConditionID: &f.condBaikID},
		},
	})
	if err != nil {
		t.Fatalf("Ship: %v", err)
	}
	if shipped.Status != transfers.StatusDalamPerjalanan || shipped.ShippingRef != "SJ-MUT-001" {
		t.Fatalf("shipped = %+v, want DALAM_PERJALANAN", shipped)
	}

	checkAssetPos := func(assetID uuid.UUID, wantSite, wantLoc uuid.UUID) {
		t.Helper()
		var gotSite, gotLoc uuid.UUID
		if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT site_id, location_id FROM public.assets WHERE id = $1`, assetID).Scan(&gotSite, &gotLoc)
		}); err != nil {
			t.Fatalf("query asset %s: %v", assetID, err)
		}
		if gotSite != wantSite || gotLoc != wantLoc {
			t.Fatalf("asset %s at (site=%s, loc=%s), want (site=%s, loc=%s)", assetID, gotSite, gotLoc, wantSite, wantLoc)
		}
	}
	checkAssetPos(f.rootAssetID, f.site1ID, f.loc1ID)
	checkAssetPos(f.childID, f.site1ID, f.loc1ID)

	// Receive -> DITERIMA; BOTH root asset and child component move atomically to site2 + loc2!
	received, err := trStore.Receive(ctx, destScope, f.site2MgrID, shipped.ID, transfers.ReceiveInput{
		Version:       shipped.Version,
		HandoverNotes: "Unit diterima lengkap di gudang tujuan",
		LineConditions: []transfers.ReceiveLineCondition{
			{AssetID: f.rootAssetID, ReceivedConditionID: &f.condRusakID, Notes: "Lecet ringan pengiriman"},
		},
	})
	if err != nil {
		t.Fatalf("Receive: %v", err)
	}
	if received.Status != transfers.StatusDiterima || received.ReceivedAt == nil {
		t.Fatalf("received = %+v, want DITERIMA", received)
	}

	checkAssetPos(f.rootAssetID, f.site2ID, f.loc2ID)
	checkAssetPos(f.childID, f.site2ID, f.loc2ID)

	// Verify asset_events recorded MOVED, CUSTODIAN_CHANGED, CONDITION_CHANGED on root and MOVED, CUSTODIAN_CHANGED on child.
	eventTypes := func(assetID uuid.UUID) map[string]int {
		out := map[string]int{}
		if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT type FROM public.asset_events WHERE asset_id = $1`, assetID)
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
			t.Fatalf("query asset_events: %v", err)
		}
		return out
	}
	rootEv := eventTypes(f.rootAssetID)
	if rootEv["MOVED"] != 1 || rootEv["CUSTODIAN_CHANGED"] != 1 || rootEv["CONDITION_CHANGED"] != 1 {
		t.Fatalf("root asset_events = %v, want MOVED=1, CUSTODIAN_CHANGED=1, CONDITION_CHANGED=1", rootEv)
	}
	childEv := eventTypes(f.childID)
	if childEv["MOVED"] != 1 || childEv["CUSTODIAN_CHANGED"] != 1 {
		t.Fatalf("child asset_events = %v, want MOVED=1, CUSTODIAN_CHANGED=1", childEv)
	}

	// Cross-site visibility: visible to site1 (origin) and site2 (dest), hidden from site3.
	site1Read := siteGrants(authz.AssetRead, f.companyID, f.site1ID).Filter(authz.AssetRead, transfers.Data("t"))
	site2Read := siteGrants(authz.AssetRead, f.companyID, f.site2ID).Filter(authz.AssetRead, transfers.Data("t"))
	site3Read := siteGrants(authz.AssetRead, f.companyID, f.site3ID).Filter(authz.AssetRead, transfers.Data("t"))

	list1, err := trStore.List(ctx, site1Read, transfers.ListFilter{SiteID: f.site1ID, Direction: transfers.DirectionOutgoing})
	if err != nil || list1.Total != 1 || list1.Summary.TotalReceived != 1 {
		t.Fatalf("site1 outgoing list = %+v, err=%v", list1, err)
	}
	list2, err := trStore.List(ctx, site2Read, transfers.ListFilter{SiteID: f.site2ID, Direction: transfers.DirectionIncoming})
	if err != nil || list2.Total != 1 || list2.Summary.TotalReceived != 1 {
		t.Fatalf("site2 incoming list = %+v, err=%v", list2, err)
	}
	list3, err := trStore.List(ctx, site3Read, transfers.ListFilter{})
	if err != nil || list3.Total != 0 {
		t.Fatalf("site3 list = %+v, err=%v, want 0", list3, err)
	}
	if _, err := trStore.Get(ctx, site3Read, created.ID); !errors.Is(err, transfers.ErrNotFound) {
		t.Fatalf("site3 Get err = %v, want ErrNotFound", err)
	}

	// Rejection + Cancel flow on second asset.
	tr2, err := trStore.Create(ctx, assetScope, f.requesterID, transfers.CreateInput{
		ToSiteID:     f.site2ID,
		ToLocationID: f.loc2ID,
		Reason:       "Transfer kompresor untuk uji tolak",
		Lines:        []transfers.CreateLineInput{{AssetID: f.otherAsset}},
	})
	if err != nil {
		t.Fatalf("Create tr2: %v", err)
	}
	tr2Sub, err := trStore.Submit(ctx, originScope, f.requesterID, tr2.ID, tr2.Version)
	if err != nil {
		t.Fatalf("Submit tr2: %v", err)
	}
	if _, err := appStore.Reject(ctx, f.site1MgrID, *tr2Sub.CurrentApprovalRequestID, 1, "Unit masih dipakai"); err != nil {
		t.Fatalf("Reject tr2: %v", err)
	}
	tr2Rej, err := trStore.Get(ctx, allReadScope, tr2.ID)
	if err != nil {
		t.Fatalf("Get tr2 after reject: %v", err)
	}
	if tr2Rej.Status != transfers.StatusDitolak {
		t.Fatalf("tr2 status = %s, want DITOLAK", tr2Rej.Status)
	}
	tr2Can, err := trStore.Cancel(ctx, originScope, f.requesterID, tr2Rej.ID, tr2Rej.Version)
	if err != nil {
		t.Fatalf("Cancel tr2: %v", err)
	}
	if tr2Can.Status != transfers.StatusDibatalkan {
		t.Fatalf("tr2 status = %s, want DIBATALKAN", tr2Can.Status)
	}
}
