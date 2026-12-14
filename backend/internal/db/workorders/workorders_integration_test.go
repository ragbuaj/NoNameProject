//go:build integration

package workorders_test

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

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/approvals"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/assets"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/jobtemplates"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/workorders"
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
	}{{&tenantA, "wo-a-" + suffix}, {&tenantB, "wo-b-" + suffix}} {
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
			for _, stmt := range []string{
				`ALTER TABLE public.wo_status_history DISABLE TRIGGER wo_status_history_append_only`,
				`ALTER TABLE public.approval_actions DISABLE TRIGGER approval_actions_append_only`,
				`ALTER TABLE public.asset_events DISABLE TRIGGER asset_events_append_only`,
				`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
				`DELETE FROM public.audit_log WHERE tenant_id = $1::uuid`,
				`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
				`UPDATE public.work_requests SET work_order_id = NULL WHERE tenant_id = $1::uuid`,
				`UPDATE public.work_orders SET current_approval_request_id = NULL WHERE tenant_id = $1::uuid`,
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
				"wo_photos", "wo_status_history", "wo_labor", "wo_tools", "wo_parts", "wo_tasks", "work_orders",
			} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.`+table+` WHERE tenant_id = $1::uuid`, id.String()); err != nil {
					return fmt.Errorf("%s: %w", table, err)
				}
			}
			for _, kind := range []string{"ACTION", "CAUSE", "SYMPTOM"} {
				if _, err := tx.Exec(ctx, `DELETE FROM public.failure_codes WHERE tenant_id = $1::uuid AND kind = $2`, id.String(), kind); err != nil {
					return fmt.Errorf("failure_codes(%s): %w", kind, err)
				}
			}
			for _, table := range []string{
				"job_template_tools", "job_template_parts", "job_template_tasks", "job_templates",
				"approval_actions", "approval_request_steps", "approval_requests",
				"approval_delegations", "approval_rule_steps", "approval_rules",
				"work_request_photos", "work_requests", "asset_events", "assets",
				"asset_categories", "locations", "asset_conditions", "vendors",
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
			for _, enable := range []string{
				`ALTER TABLE public.asset_events ENABLE TRIGGER asset_events_append_only`,
				`ALTER TABLE public.approval_actions ENABLE TRIGGER approval_actions_append_only`,
				`ALTER TABLE public.wo_status_history ENABLE TRIGGER wo_status_history_append_only`,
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
	deptID      uuid.UUID
	catID       uuid.UUID
	loc1ID      uuid.UUID
	asset1ID    uuid.UUID
	asset2ID    uuid.UUID
	plannerID   uuid.UUID
	approverID  uuid.UUID
	employeeID  uuid.UUID
	vendorID    uuid.UUID
	nonSvcVend  uuid.UUID
	inactiveEmp uuid.UUID
	condBaikID  uuid.UUID
}

func seedFixture(t *testing.T, tid tenant.ID) fixture {
	t.Helper()
	var f fixture
	tag := uuid.NewString()[:8]
	if err := asOwner(t.Context(), tid, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.companies (code, name) VALUES ($1, $2) RETURNING id`,
			"CO-"+tag, "PT WO "+tag).Scan(&f.companyID); err != nil {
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
		var loc1ID, loc2ID uuid.UUID
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.asset_categories (code, name) VALUES ($1, $2) RETURNING id`,
			"CAT-"+tag, "Pompa").Scan(&f.catID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', $3, $4) RETURNING id`,
			f.companyID, f.site1ID, "L1-"+tag, "Ruang 1").Scan(&loc1ID); err != nil {
			return err
		}
		f.loc1ID = loc1ID
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.locations (company_id, site_id, type, code, name) VALUES ($1, $2, 'RUANGAN', $3, $4) RETURNING id`,
			f.companyID, f.site2ID, "L2-"+tag, "Ruang 2").Scan(&loc2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			"AST1-"+tag, "Pompa Utama", f.catID, f.companyID, f.site1ID, loc1ID, f.deptID).Scan(&f.asset1ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			"AST2-"+tag, "Kompresor Cadangan", f.catID, f.companyID, f.site2ID, loc2ID, f.deptID).Scan(&f.asset2ID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.users (idp_issuer, idp_subject, display_name) VALUES ('https://idp.test', $1, 'Planner Budi') RETURNING id`,
			"plan-"+tag).Scan(&f.plannerID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.users (idp_issuer, idp_subject, display_name) VALUES ('https://idp.test', $1, 'Manager Siti') RETURNING id`,
			"appr-"+tag).Scan(&f.approverID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.employees (company_id, site_id, department_id, employee_no, name, position, is_active)
			 VALUES ($1, $2, $3, $4, 'Teknisi Andi', 'Technician', true) RETURNING id`,
			f.companyID, f.site1ID, f.deptID, "EMP1-"+tag).Scan(&f.employeeID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.employees (company_id, site_id, department_id, employee_no, name, position, is_active)
			 VALUES ($1, $2, $3, $4, 'Teknisi Nonaktif', 'Technician', false) RETURNING id`,
			f.companyID, f.site1ID, f.deptID, "EMP2-"+tag).Scan(&f.inactiveEmp); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.vendors (name, is_supplier, is_service, is_active)
			 VALUES ($1, false, true, true) RETURNING id`,
			"CV Service "+tag).Scan(&f.vendorID); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`INSERT INTO public.vendors (name, is_supplier, is_service, is_active)
			 VALUES ($1, true, false, true) RETURNING id`,
			"PT SupplierOnly "+tag).Scan(&f.nonSvcVend); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(),
			`SELECT id FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id() AND code = 'BAIK'`,
		).Scan(&f.condBaikID); err != nil {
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

func seedApprovalRule(t *testing.T, ctx context.Context, approvalStore *approvals.Store, actor, approverID uuid.UUID) {
	t.Helper()
	_, err := approvalStore.CreateRule(ctx, actor, approvals.RuleInput{
		Name:          "Default WO Rule",
		DocumentType:  approvals.DocWorkOrder,
		PriorityOrder: 10,
		IsActive:      true,
		Steps: []approvals.RuleStepInput{{
			StepNo:         1,
			ApproverType:   approvals.ApproverUser,
			UserID:         &approverID,
			EscalationType: approvals.EscalateNextStep,
		}},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}
}

func TestWorkOrdersLifecycleAndApprovalHooks(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantA)
	f := seedFixture(t, tenantA)

	approvalStore := approvals.NewStore(appDB, nil)
	woStore := workorders.NewStore(appDB, approvalStore, nil)
	woStore.RegisterApprovalHook()
	wrStore := workrequests.NewStore(appDB)

	seedApprovalRule(t, ctx, approvalStore, f.plannerID, f.approverID)

	assetScope1 := siteScope(authz.WOCreate, f.companyID, f.site1ID, assets.Data("a"))
	woScope1 := siteScope(authz.WOCreate, f.companyID, f.site1ID, workorders.Data("w"))
	woScope2 := siteScope(authz.WORead, f.companyID, f.site2ID, workorders.Data("w"))
	wrScope1 := siteScope(authz.WOCreate, f.companyID, f.site1ID, workrequests.Data("r"))

	// 1. Create and verify a work request, then create a work order linked to it.
	wr, err := wrStore.Create(ctx, f.plannerID, assetScope1, workrequests.CreateInput{
		AssetID: f.asset1ID,
		Title:   "Bearing berisik",
		Urgency: workrequests.UrgencyHigh,
	})
	if err != nil {
		t.Fatalf("create wr: %v", err)
	}
	// Unverified work request must be rejected.
	if _, err := woStore.Create(ctx, assetScope1, f.plannerID, workorders.CreateInput{
		WorkRequestID: &wr.ID,
		AssetID:       f.asset1ID,
		Title:         "WO dari WR belum verified",
		WOType:        workorders.TypeRepair,
	}); !errors.Is(err, workorders.ErrWorkRequestNotVerified) {
		t.Fatalf("expected ErrWorkRequestNotVerified, got %v", err)
	}

	wr, err = wrStore.Verify(ctx, f.approverID, wrScope1, wr.ID, wr.Version, "terverifikasi")
	if err != nil {
		t.Fatalf("verify wr: %v", err)
	}

	// Inactive employee / wrong-role vendor rejected.
	if _, err := woStore.Create(ctx, assetScope1, f.plannerID, workorders.CreateInput{
		AssetID:            f.asset1ID,
		Title:              "WO invalid emp",
		WOType:             workorders.TypeRepair,
		ExecutorType:       workorders.ExecutorInternal,
		AssignedEmployeeID: &f.inactiveEmp,
	}); !errors.Is(err, workorders.ErrEmployeeInactive) {
		t.Fatalf("expected ErrEmployeeInactive, got %v", err)
	}
	if _, err := woStore.Create(ctx, assetScope1, f.plannerID, workorders.CreateInput{
		AssetID:      f.asset1ID,
		Title:        "WO invalid vendor",
		WOType:       workorders.TypeRepair,
		ExecutorType: workorders.ExecutorVendor,
		VendorID:     &f.nonSvcVend,
	}); !errors.Is(err, workorders.ErrVendorWrongRole) {
		t.Fatalf("expected ErrVendorWrongRole, got %v", err)
	}

	wo, err := woStore.Create(ctx, assetScope1, f.plannerID, workorders.CreateInput{
		WorkRequestID:            &wr.ID,
		AssetID:                  f.asset1ID,
		Title:                    "Ganti Bearing Pompa Utama",
		Description:              "Penggantian bearing dan alignment",
		WOType:                   workorders.TypeRepair,
		Priority:                 workorders.PriorityHigh,
		ExecutorType:             workorders.ExecutorInternal,
		AssignedEmployeeID:       &f.employeeID,
		EstimatedDurationMinutes: 120,
		EstimatedCost:            "500000.00",
		Tasks: []workorders.TaskInput{
			{Seq: 1, Title: "LOTO & bongkar pompa"},
			{Seq: 2, Title: "Pasang bearing baru"},
		},
		Parts: []workorders.PartInput{
			{PartName: "Bearing 6205", PartCode: "BRG-6205", PlannedQty: "2", Unit: "pcs", UnitCost: "150000.00"},
		},
		Tools: []workorders.ToolInput{
			{ToolName: "Bearing Puller", PlannedQty: 1},
		},
		Labor: []workorders.LaborInput{
			{EmployeeID: &f.employeeID, RoleLabel: "Senior Tech", PlannedMinutes: 120, HourlyRate: "100000.00"},
		},
	})
	if err != nil {
		t.Fatalf("create wo: %v", err)
	}
	if wo.Status != workorders.StatusDraft || len(wo.Tasks) != 2 || len(wo.Parts) != 1 || len(wo.StatusHistory) != 1 {
		t.Fatalf("unexpected created WO: status=%s tasks=%d parts=%d history=%d", wo.Status, len(wo.Tasks), len(wo.Parts), len(wo.StatusHistory))
	}

	// Duplicate work request linkage must fail.
	if _, err := woStore.Create(ctx, assetScope1, f.plannerID, workorders.CreateInput{
		WorkRequestID: &wr.ID,
		AssetID:       f.asset1ID,
		Title:         "Duplicate WR link",
		WOType:        workorders.TypeRepair,
	}); !errors.Is(err, workorders.ErrWorkRequestAlreadyLinked) {
		t.Fatalf("expected ErrWorkRequestAlreadyLinked, got %v", err)
	}

	// Scope isolation: site2 cannot see site1's work order.
	if _, err := woStore.Get(ctx, woScope2, wo.ID); !errors.Is(err, workorders.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for site2 scope, got %v", err)
	}
	listSite1, err := woStore.List(ctx, woScope1, workorders.ListFilter{Status: workorders.StatusDraft})
	if err != nil || listSite1.Total != 1 || len(listSite1.Items) != 1 {
		t.Fatalf("list site1 = (%+v, %v), want 1 item", listSite1, err)
	}

	// Optimistic lock conflict on Submit.
	if _, err := woStore.Submit(ctx, woScope1, f.plannerID, wo.ID, wo.Version+1); !errors.Is(err, workorders.ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}

	// 2. Submit -> Reject -> returns to DRAFT -> Resubmit -> Approve -> DISETUJUI.
	wo, err = woStore.Submit(ctx, woScope1, f.plannerID, wo.ID, wo.Version)
	if err != nil {
		t.Fatalf("submit 1: %v", err)
	}
	if wo.Status != workorders.StatusMenungguApproval || wo.CurrentApprovalRequestID == nil {
		t.Fatalf("expected MENUNGGU_APPROVAL with request id, got %s %v", wo.Status, wo.CurrentApprovalRequestID)
	}

	// Direct transition out of MENUNGGU_APPROVAL must be blocked.
	if _, err := woStore.Transition(ctx, woScope1, f.approverID, wo.ID, workorders.TransitionInput{
		Version:  wo.Version,
		ToStatus: workorders.StatusDisetujui,
	}); !errors.Is(err, workorders.ErrApprovalControlled) {
		t.Fatalf("expected ErrApprovalControlled, got %v", err)
	}

	// Reject via approval engine -> hook moves WO back to DRAFT.
	if _, err := approvalStore.Reject(ctx, f.approverID, *wo.CurrentApprovalRequestID, 1, "Lengkapi rincian part"); err != nil {
		t.Fatalf("approval reject: %v", err)
	}
	wo, err = woStore.Get(ctx, woScope1, wo.ID)
	if err != nil {
		t.Fatalf("get after reject: %v", err)
	}
	if wo.Status != workorders.StatusDraft {
		t.Fatalf("expected DRAFT after reject, got %s", wo.Status)
	}

	// Resubmit and approve -> hook moves WO to DISETUJUI and snapshots approved cost/hash.
	wo, err = woStore.Submit(ctx, woScope1, f.plannerID, wo.ID, wo.Version)
	if err != nil {
		t.Fatalf("submit 2: %v", err)
	}
	if _, err := approvalStore.Approve(ctx, f.approverID, *wo.CurrentApprovalRequestID, 1, "Setuju"); err != nil {
		t.Fatalf("approval approve: %v", err)
	}
	wo, err = woStore.Get(ctx, woScope1, wo.ID)
	if err != nil {
		t.Fatalf("get after approve: %v", err)
	}
	if wo.Status != workorders.StatusDisetujui || wo.ApprovedEstimatedCost == nil || *wo.ApprovedEstimatedCost != "500000.00" || wo.ApprovedPlanHash == nil {
		t.Fatalf("unexpected approved WO state: status=%s approvedCost=%v hash=%v", wo.Status, wo.ApprovedEstimatedCost, wo.ApprovedPlanHash)
	}

	// 3. Material change after DISETUJUI automatically triggers re-approval.
	updRes, err := woStore.UpdatePlan(ctx, woScope1, f.plannerID, wo.ID, workorders.UpdatePlanInput{
		Version:                  wo.Version,
		Title:                    wo.Title,
		Description:              wo.Description,
		WOType:                   wo.WOType,
		Priority:                 wo.Priority,
		ExecutorType:             wo.ExecutorType,
		AssignedEmployeeID:       wo.AssignedEmployeeID,
		EstimatedDurationMinutes: 150,
		EstimatedCost:            "750000.00", // increased from 500000.00
		Tasks: []workorders.TaskInput{
			{Seq: 1, Title: "LOTO & bongkar pompa"},
			{Seq: 2, Title: "Pasang bearing & seal baru"},
		},
		Parts: []workorders.PartInput{
			{PartName: "Bearing 6205", PartCode: "BRG-6205", PlannedQty: "2", Unit: "pcs", UnitCost: "150000.00"},
			{PartName: "Mechanical Seal", PartCode: "SEAL-01", PlannedQty: "1", Unit: "pcs", UnitCost: "250000.00"},
		},
		Tools: []workorders.ToolInput{{ToolName: "Bearing Puller", PlannedQty: 1}},
		Labor: []workorders.LaborInput{{EmployeeID: &f.employeeID, RoleLabel: "Senior Tech", PlannedMinutes: 120, HourlyRate: "100000.00"}},
	})
	if err != nil {
		t.Fatalf("UpdatePlan material change: %v", err)
	}
	if !updRes.ReapprovalTriggered || updRes.WorkOrder.Status != workorders.StatusMenungguApproval {
		t.Fatalf("expected ReapprovalTriggered=true & MENUNGGU_APPROVAL, got %v / %s", updRes.ReapprovalTriggered, updRes.WorkOrder.Status)
	}

	// Approve round 3.
	if _, err := approvalStore.Approve(ctx, f.approverID, *updRes.WorkOrder.CurrentApprovalRequestID, 1, "Disetujui ulang"); err != nil {
		t.Fatalf("approve round 3: %v", err)
	}
	wo, err = woStore.Get(ctx, woScope1, wo.ID)
	if err != nil {
		t.Fatalf("get after re-approve: %v", err)
	}
	if wo.Status != workorders.StatusDisetujui || *wo.ApprovedEstimatedCost != "750000.00" {
		t.Fatalf("unexpected state after re-approve: %s %v", wo.Status, wo.ApprovedEstimatedCost)
	}

	// 4. DISETUJUI -> DIJADWALKAN -> DIKERJAKAN -> DITUNDA -> HoldTimeout escalation -> DIKERJAKAN -> SELESAI -> DITUTUP.
	start := time.Now().UTC().Add(time.Hour)
	end := start.Add(3 * time.Hour)
	wo, err = woStore.Transition(ctx, woScope1, f.plannerID, wo.ID, workorders.TransitionInput{
		Version:        wo.Version,
		ToStatus:       workorders.StatusDijadwalkan,
		ScheduledStart: &start,
		ScheduledEnd:   &end,
	})
	if err != nil || wo.Status != workorders.StatusDijadwalkan {
		t.Fatalf("transition DIJADWALKAN: (%s, %v)", wo.Status, err)
	}

	wo, err = woStore.Transition(ctx, woScope1, f.plannerID, wo.ID, workorders.TransitionInput{
		Version:  wo.Version,
		ToStatus: workorders.StatusDikerjakan,
	})
	if err != nil || wo.Status != workorders.StatusDikerjakan {
		t.Fatalf("transition DIKERJAKAN: (%s, %v)", wo.Status, err)
	}

	// DITUNDA without reason must fail.
	if _, err := woStore.Transition(ctx, woScope1, f.plannerID, wo.ID, workorders.TransitionInput{
		Version:  wo.Version,
		ToStatus: workorders.StatusDitunda,
	}); !errors.Is(err, workorders.ErrReasonRequired) {
		t.Fatalf("expected ErrReasonRequired, got %v", err)
	}

	wo, err = woStore.Transition(ctx, woScope1, f.plannerID, wo.ID, workorders.TransitionInput{
		Version:          wo.Version,
		ToStatus:         workorders.StatusDitunda,
		Reason:           "Menunggu pengiriman seal",
		HoldTimeoutHours: 24,
	})
	if err != nil || wo.Status != workorders.StatusDitunda || wo.HoldSeq != 1 || wo.HoldDueAt == nil {
		t.Fatalf("transition DITUNDA: status=%s seq=%d due=%v err=%v", wo.Status, wo.HoldSeq, wo.HoldDueAt, err)
	}

	// Hold timeout escalation worker runs idempotently.
	holdArgs := workorders.HoldTimeoutArgs{
		Job:         tenant.Job{TenantID: tenantA},
		WorkOrderID: wo.ID,
		HoldSeq:     wo.HoldSeq,
	}
	if err := woStore.ProcessHoldTimeout(ctx, holdArgs); err != nil {
		t.Fatalf("ProcessHoldTimeout 1: %v", err)
	}
	woAfterEsc, err := woStore.Get(ctx, woScope1, wo.ID)
	if err != nil {
		t.Fatalf("get after escalation: %v", err)
	}
	if woAfterEsc.HoldEscalatedAt == nil || woAfterEsc.Version != wo.Version+1 {
		t.Fatalf("expected hold_escalated_at set and version bumped, got %v v=%d", woAfterEsc.HoldEscalatedAt, woAfterEsc.Version)
	}
	// Second run is a no-op.
	if err := woStore.ProcessHoldTimeout(ctx, holdArgs); err != nil {
		t.Fatalf("ProcessHoldTimeout 2: %v", err)
	}
	woAfterEsc2, err := woStore.Get(ctx, woScope1, wo.ID)
	if err != nil {
		t.Fatalf("get after second escalation: %v", err)
	}
	if woAfterEsc2.Version != woAfterEsc.Version {
		t.Fatalf("expected idempotent ProcessHoldTimeout, version changed from %d to %d", woAfterEsc.Version, woAfterEsc2.Version)
	}

	// Resume -> complete tasks & set post-work condition -> SELESAI -> DITUTUP.
	wo, err = woStore.Transition(ctx, woScope1, f.plannerID, wo.ID, workorders.TransitionInput{
		Version:  woAfterEsc.Version,
		ToStatus: workorders.StatusDikerjakan,
		Reason:   "Seal tiba",
	})
	if err != nil || wo.Status != workorders.StatusDikerjakan || wo.HoldDueAt != nil || wo.StartedAt == nil {
		t.Fatalf("resume DIKERJAKAN: status=%s due=%v started=%v err=%v", wo.Status, wo.HoldDueAt, wo.StartedAt, err)
	}

	for _, task := range wo.Tasks {
		tr, err := woStore.ToggleTask(ctx, woScope1, f.plannerID, wo.ID, task.ID, true)
		if err != nil {
			t.Fatalf("ToggleTask(%s): %v", task.ID, err)
		}
		wo.Version = tr.WOVersion
	}
	wo, err = woStore.UpdateExecution(ctx, woScope1, f.plannerID, wo.ID, workorders.UpdateExecutionInput{
		Version:             wo.Version,
		PostWorkConditionID: &f.condBaikID,
		CompletionNotes:     "Bearing dan seal terpasang baik",
	})
	if err != nil {
		t.Fatalf("UpdateExecution: %v", err)
	}

	wo, err = woStore.Transition(ctx, woScope1, f.plannerID, wo.ID, workorders.TransitionInput{
		Version:  wo.Version,
		ToStatus: workorders.StatusSelesai,
	})
	if err != nil || wo.Status != workorders.StatusSelesai || wo.CompletedAt == nil {
		t.Fatalf("transition SELESAI: status=%s completed=%v err=%v", wo.Status, wo.CompletedAt, err)
	}

	wo, err = woStore.Transition(ctx, woScope1, f.approverID, wo.ID, workorders.TransitionInput{
		Version:  wo.Version,
		ToStatus: workorders.StatusDitutup,
	})
	if err != nil || wo.Status != workorders.StatusDitutup {
		t.Fatalf("transition DITUTUP: (%s, %v)", wo.Status, err)
	}

	// DITUTUP is terminal.
	if _, err := woStore.Transition(ctx, woScope1, f.approverID, wo.ID, workorders.TransitionInput{
		Version:  wo.Version,
		ToStatus: workorders.StatusDikerjakan,
	}); !errors.Is(err, workorders.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition from DITUTUP, got %v", err)
	}

	// 5. DataScopeOwn: technician sees WOs where assigned_employee_id = me OR in wo_labor.
	ownScope := func(empID uuid.UUID) authz.Scoped {
		g := authz.NewGrants([]authz.Grant{{
			Permission: authz.WORead,
			Scope: authz.Scope{
				Type:           authz.ScopeSite,
				CompanyID:      f.companyID,
				SiteID:         f.site1ID,
				DepartmentMode: authz.DeptAll,
			},
			Sites:     []uuid.UUID{f.site1ID},
			DataScope: authz.DataScopeOwn,
		}}).WithEmployee(authz.Employee{ID: empID, DepartmentID: f.deptID})
		return g.Filter(authz.WORead, workorders.Data("w"))
	}

	if got, err := woStore.Get(ctx, ownScope(f.employeeID), wo.ID); err != nil || got.ID != wo.ID {
		t.Fatalf("DataScopeOwn assigned employee Get = (%v, %v), want WO %s", got.ID, err, wo.ID)
	}
	if _, err := woStore.Get(ctx, ownScope(f.inactiveEmp), wo.ID); !errors.Is(err, workorders.ErrNotFound) {
		t.Fatalf("DataScopeOwn unassigned employee Get = %v, want ErrNotFound", err)
	}
}

func seedEmergencyApprovalRule(t *testing.T, ctx context.Context, approvalStore *approvals.Store, actor, approverID uuid.UUID) {
	t.Helper()
	_, err := approvalStore.CreateRule(ctx, actor, approvals.RuleInput{
		Name:          "Default Emergency WO Rule",
		DocumentType:  approvals.DocEmergencyWO,
		PriorityOrder: 10,
		IsActive:      true,
		Steps: []approvals.RuleStepInput{{
			StepNo:         1,
			ApproverType:   approvals.ApproverUser,
			UserID:         &approverID,
			EscalationType: approvals.EscalateNextStep,
		}},
	})
	if err != nil {
		t.Fatalf("CreateRule EMERGENCY_WO: %v", err)
	}
}

func companyScope(perm authz.Permission, companyID uuid.UUID, sites []uuid.UUID, dt authz.DataType) authz.Scoped {
	g := authz.NewGrants([]authz.Grant{{
		Permission: perm,
		Scope: authz.Scope{
			Type:           authz.ScopeCompany,
			CompanyID:      companyID,
			DepartmentMode: authz.DeptAll,
		},
		Sites:     sites,
		DataScope: authz.DataScopeAll,
	}})
	return g.Filter(perm, dt)
}

func TestEmergencyWorkOrderRetroactiveApprovalAndReport(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantB)
	f := seedFixture(t, tenantB)

	approvalStore := approvals.NewStore(appDB, nil)
	woStore := workorders.NewStore(appDB, approvalStore, nil)
	woStore.RegisterApprovalHook()

	seedApprovalRule(t, ctx, approvalStore, f.plannerID, f.approverID)
	seedEmergencyApprovalRule(t, ctx, approvalStore, f.plannerID, f.approverID)

	allSites := []uuid.UUID{f.site1ID, f.site2ID}
	assetScopeAll := companyScope(authz.WOCreate, f.companyID, allSites, assets.Data("a"))
	woScopeAll := companyScope(authz.WOCreate, f.companyID, allSites, workorders.Data("w"))
	readScopeAll := companyScope(authz.WORead, f.companyID, allSites, workorders.Data("w"))

	// 1. Emergency WO starts immediately in DIKERJAKAN with retroactive_approval_status = REQUIRED.
	emg, err := woStore.Create(ctx, assetScopeAll, f.plannerID, workorders.CreateInput{
		AssetID:         f.asset1ID,
		Title:           "Perbaikan Darurat Pompa Utama",
		WOType:          workorders.TypeRepair,
		Priority:        workorders.PriorityCritical,
		IsEmergency:     true,
		EmergencyReason: "Kebocoran seal bertekanan tinggi",
		ExecutorType:    workorders.ExecutorInternal,
		EstimatedCost:   "300000.00",
	})
	if err != nil {
		t.Fatalf("create emergency WO: %v", err)
	}
	if !emg.IsEmergency || emg.Status != workorders.StatusDikerjakan ||
		emg.RetroactiveApprovalStatus == nil || *emg.RetroactiveApprovalStatus != workorders.RetroRequired ||
		emg.EmergencyReason != "Kebocoran seal bertekanan tinggi" {
		t.Fatalf("unexpected emergency WO state: status=%s retro=%v reason=%q", emg.Status, emg.RetroactiveApprovalStatus, emg.EmergencyReason)
	}
	if len(emg.StatusHistory) != 1 || emg.StatusHistory[0].FromStatus != nil ||
		emg.StatusHistory[0].ToStatus != workorders.StatusDikerjakan ||
		emg.StatusHistory[0].Reason != "Kebocoran seal bertekanan tinggi" {
		t.Fatalf("unexpected initial status history: %+v", emg.StatusHistory)
	}

	// 2. Plan update is allowed while DIKERJAKAN + REQUIRED without changing status or triggering normal re-approval.
	updRes, err := woStore.UpdatePlan(ctx, woScopeAll, f.plannerID, emg.ID, workorders.UpdatePlanInput{
		Version:       emg.Version,
		Title:         "Perbaikan Darurat Pompa Utama (Updated)",
		WOType:        workorders.TypeRepair,
		Priority:      workorders.PriorityCritical,
		ExecutorType:  workorders.ExecutorInternal,
		EstimatedCost: "450000.00",
		Parts: []workorders.PartInput{
			{PartName: "Seal Darurat", PlannedQty: "1", UnitCost: "450000.00"},
		},
	})
	if err != nil {
		t.Fatalf("UpdatePlan emergency REQUIRED: %v", err)
	}
	if updRes.ReapprovalTriggered || updRes.WorkOrder.Status != workorders.StatusDikerjakan || !updRes.WorkOrder.IsEmergency {
		t.Fatalf("unexpected UpdatePlan result: reapproval=%v status=%s isEmergency=%v",
			updRes.ReapprovalTriggered, updRes.WorkOrder.Status, updRes.WorkOrder.IsEmergency)
	}
	emg = updRes.WorkOrder

	// 3. Can finish work (DIKERJAKAN -> SELESAI) after setting post-work condition,
	//    but closing (SELESAI -> DITUTUP) is blocked before retroactive approval.
	emg, err = woStore.UpdateExecution(ctx, woScopeAll, f.plannerID, emg.ID, workorders.UpdateExecutionInput{
		Version:             emg.Version,
		PostWorkConditionID: &f.condBaikID,
		CompletionNotes:     "Kebocoran teratasi",
	})
	if err != nil {
		t.Fatalf("UpdateExecution emergency: %v", err)
	}
	emg, err = woStore.Transition(ctx, woScopeAll, f.plannerID, emg.ID, workorders.TransitionInput{
		Version:  emg.Version,
		ToStatus: workorders.StatusSelesai,
	})
	if err != nil || emg.Status != workorders.StatusSelesai {
		t.Fatalf("transition SELESAI: (%s, %v)", emg.Status, err)
	}
	if _, err := woStore.Transition(ctx, woScopeAll, f.plannerID, emg.ID, workorders.TransitionInput{
		Version:  emg.Version,
		ToStatus: workorders.StatusDitutup,
	}); !errors.Is(err, workorders.ErrRetroactiveApprovalRequired) {
		t.Fatalf("close before retroactive approval = %v, want ErrRetroactiveApprovalRequired", err)
	}

	// 4. Submit retroactive approval (EMERGENCY_WO) -> PENDING, status stays SELESAI.
	emg, err = woStore.Submit(ctx, woScopeAll, f.plannerID, emg.ID, emg.Version)
	if err != nil {
		t.Fatalf("submit emergency WO: %v", err)
	}
	if emg.Status != workorders.StatusSelesai ||
		emg.RetroactiveApprovalStatus == nil || *emg.RetroactiveApprovalStatus != workorders.RetroPending ||
		emg.RetroactiveSubmittedAt == nil || emg.CurrentApprovalRequestID == nil {
		t.Fatalf("unexpected state after retroactive submit: status=%s retro=%v subAt=%v reqID=%v",
			emg.Status, emg.RetroactiveApprovalStatus, emg.RetroactiveSubmittedAt, emg.CurrentApprovalRequestID)
	}

	// UpdatePlan while PENDING must fail with ErrInvalidStatus.
	if _, err := woStore.UpdatePlan(ctx, woScopeAll, f.plannerID, emg.ID, workorders.UpdatePlanInput{
		Version:       emg.Version,
		Title:         emg.Title,
		WOType:        emg.WOType,
		Priority:      emg.Priority,
		ExecutorType:  emg.ExecutorType,
		EstimatedCost: "500000.00",
	}); !errors.Is(err, workorders.ErrInvalidStatus) {
		t.Fatalf("UpdatePlan while PENDING = %v, want ErrInvalidStatus", err)
	}

	// Close while PENDING must still fail with ErrRetroactiveApprovalRequired.
	if _, err := woStore.Transition(ctx, woScopeAll, f.plannerID, emg.ID, workorders.TransitionInput{
		Version:  emg.Version,
		ToStatus: workorders.StatusDitutup,
	}); !errors.Is(err, workorders.ErrRetroactiveApprovalRequired) {
		t.Fatalf("close while PENDING = %v, want ErrRetroactiveApprovalRequired", err)
	}

	// 5. Reject retroactive approval -> REJECTED -> UpdatePlan allowed -> Resubmit -> Approve -> APPROVED -> Close DITUTUP.
	if _, err := approvalStore.Reject(ctx, f.approverID, *emg.CurrentApprovalRequestID, 1, "Lengkapi biaya aktual"); err != nil {
		t.Fatalf("reject emergency WO: %v", err)
	}
	emg, err = woStore.Get(ctx, readScopeAll, emg.ID)
	if err != nil {
		t.Fatalf("get after reject: %v", err)
	}
	if emg.RetroactiveApprovalStatus == nil || *emg.RetroactiveApprovalStatus != workorders.RetroRejected {
		t.Fatalf("expected REJECTED after reject, got %v", emg.RetroactiveApprovalStatus)
	}

	updRes, err = woStore.UpdatePlan(ctx, woScopeAll, f.plannerID, emg.ID, workorders.UpdatePlanInput{
		Version:       emg.Version,
		Title:         emg.Title,
		WOType:        emg.WOType,
		Priority:      emg.Priority,
		ExecutorType:  emg.ExecutorType,
		EstimatedCost: "480000.00",
	})
	if err != nil {
		t.Fatalf("UpdatePlan after REJECTED: %v", err)
	}
	emg = updRes.WorkOrder

	emg, err = woStore.Submit(ctx, woScopeAll, f.plannerID, emg.ID, emg.Version)
	if err != nil {
		t.Fatalf("resubmit emergency WO: %v", err)
	}
	if _, err := approvalStore.Approve(ctx, f.approverID, *emg.CurrentApprovalRequestID, 1, "Disetujui retroaktif"); err != nil {
		t.Fatalf("approve emergency WO: %v", err)
	}
	emg, err = woStore.Get(ctx, readScopeAll, emg.ID)
	if err != nil {
		t.Fatalf("get after approve: %v", err)
	}
	if emg.RetroactiveApprovalStatus == nil || *emg.RetroactiveApprovalStatus != workorders.RetroApproved ||
		emg.RetroactiveApprovedAt == nil || emg.ApprovedEstimatedCost == nil || *emg.ApprovedEstimatedCost != "480000.00" ||
		emg.ApprovedPlanHash == nil {
		t.Fatalf("unexpected state after retroactive approve: retro=%v appAt=%v cost=%v hash=%v",
			emg.RetroactiveApprovalStatus, emg.RetroactiveApprovedAt, emg.ApprovedEstimatedCost, emg.ApprovedPlanHash)
	}

	// UpdatePlan while APPROVED must fail.
	if _, err := woStore.UpdatePlan(ctx, woScopeAll, f.plannerID, emg.ID, workorders.UpdatePlanInput{
		Version:       emg.Version,
		Title:         emg.Title,
		WOType:        emg.WOType,
		Priority:      emg.Priority,
		ExecutorType:  emg.ExecutorType,
		EstimatedCost: "480000.00",
	}); !errors.Is(err, workorders.ErrInvalidStatus) {
		t.Fatalf("UpdatePlan while APPROVED = %v, want ErrInvalidStatus", err)
	}

	// Close now succeeds!
	emg, err = woStore.Transition(ctx, woScopeAll, f.plannerID, emg.ID, workorders.TransitionInput{
		Version:  emg.Version,
		ToStatus: workorders.StatusDitutup,
	})
	if err != nil || emg.Status != workorders.StatusDitutup {
		t.Fatalf("close after retroactive approval: (%s, %v)", emg.Status, err)
	}

	// 6. Self-approval defense: creator cannot be resolved as sole approver (even when another user calls Submit),
	//    so Submit triggers zero-candidate escalation (ErrApprovalEscalated) and leaves the WO in REQUIRED.
	emgSelf, err := woStore.Create(ctx, assetScopeAll, f.approverID, workorders.CreateInput{
		AssetID:         f.asset1ID,
		Title:           "Emergency Self-Approval Test",
		WOType:          workorders.TypeRepair,
		Priority:        workorders.PriorityHigh,
		IsEmergency:     true,
		EmergencyReason: "Panel listrik konslet",
	})
	if err != nil {
		t.Fatalf("create self-approval emergency WO: %v", err)
	}
	if _, err := woStore.Submit(ctx, woScopeAll, f.plannerID, emgSelf.ID, emgSelf.Version); !errors.Is(err, workorders.ErrApprovalEscalated) {
		t.Fatalf("submit self-approval emergency WO = %v, want workorders.ErrApprovalEscalated", err)
	}

	// 7. Create additional WOs on site2 (1 normal + 1 emergency REQUIRED) and verify EmergencyReport aggregation.
	if _, err := woStore.Create(ctx, assetScopeAll, f.plannerID, workorders.CreateInput{
		AssetID: f.asset2ID,
		Title:   "Servis Normal Kompresor",
		WOType:  workorders.TypeMaintenance,
	}); err != nil {
		t.Fatalf("create normal WO site2: %v", err)
	}
	if _, err := woStore.Create(ctx, assetScopeAll, f.plannerID, workorders.CreateInput{
		AssetID:         f.asset2ID,
		Title:           "Darurat Kompresor",
		WOType:          workorders.TypeRepair,
		Priority:        workorders.PriorityCritical,
		IsEmergency:     true,
		EmergencyReason: "Tekanan berlebih",
	}); err != nil {
		t.Fatalf("create emergency WO site2: %v", err)
	}

	// Overall report: 4 total WOs (2 emergency on site1: 1 APPROVED, 1 REQUIRED; 1 emergency REQUIRED + 1 normal on site2).
	rep, err := woStore.EmergencyReport(ctx, readScopeAll, workorders.EmergencyReportFilter{})
	if err != nil {
		t.Fatalf("EmergencyReport: %v", err)
	}
	if rep.Summary.TotalAllWO != 4 || rep.Summary.TotalEmergency != 3 || rep.Summary.EmergencyRatioPct != 75 ||
		rep.Summary.RequiredRetroactive != 2 || rep.Summary.PendingRetroactive != 0 ||
		rep.Summary.ApprovedRetroactive != 1 || rep.Summary.RejectedRetroactive != 0 {
		t.Fatalf("unexpected report summary: %+v", rep.Summary)
	}
	if len(rep.BySite) != 2 || rep.BySite[0].SiteID != f.site1ID || rep.BySite[0].EmergencyCount != 2 ||
		rep.BySite[1].SiteID != f.site2ID || rep.BySite[1].EmergencyCount != 1 || rep.BySite[1].EmergencyRatioPct != 50 {
		t.Fatalf("unexpected report by_site: %+v", rep.BySite)
	}
	if rep.Total != 3 || len(rep.Items) != 3 {
		t.Fatalf("unexpected report items: total=%d len=%d", rep.Total, len(rep.Items))
	}

	// Filtered report by retroactive_approval_status = APPROVED.
	repApproved, err := woStore.EmergencyReport(ctx, readScopeAll, workorders.EmergencyReportFilter{
		RetroactiveApprovalStatus: workorders.RetroApproved,
	})
	if err != nil {
		t.Fatalf("EmergencyReport APPROVED: %v", err)
	}
	if repApproved.Total != 1 || len(repApproved.Items) != 1 || repApproved.Items[0].ID != emg.ID {
		t.Fatalf("unexpected filtered report items: total=%d items=%+v", repApproved.Total, repApproved.Items)
	}
}

func TestWorkOrderFromJobTemplate(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantA)
	f := seedFixture(t, tenantA)

	jtStore := jobtemplates.NewStore(appDB)
	woStore := workorders.NewStore(appDB, approvals.NewStore(appDB, nil), nil)

	assetScopeAll := siteScope(authz.WOCreate, f.companyID, f.site1ID, assets.Data("a"))
	readScopeAll := siteScope(authz.WORead, f.companyID, f.site1ID, workorders.Data("w"))

	tmpl, err := jtStore.CreateTemplate(ctx, f.plannerID, jobtemplates.CreateInput{
		Code:                     "PM-PUMP-" + uuid.NewString()[:6],
		Name:                     "Servis Pompa Berkala",
		Description:              "Checklist servis rutin pompa air",
		CategoryID:               &f.catID,
		WOType:                   jobtemplates.TypeMaintenance,
		DefaultPriority:          jobtemplates.PriorityHigh,
		EstimatedDurationMinutes: 90,
		Tasks: []jobtemplates.TaskInput{
			{Title: "Cek kebocoran seal"},
			{Title: "Lumasi bearing pompa"},
		},
		Parts: []jobtemplates.PartInput{
			{PartName: "Mechanical Seal", PartCode: "SEAL-01", PlannedQty: "2", Unit: "pcs", UnitCost: "150000"},
			{PartName: "Grease Bearing", PartCode: "GRS-01", PlannedQty: "0.5", Unit: "kg", UnitCost: "100000"},
		},
		Tools: []jobtemplates.ToolInput{
			{ToolName: "Kunci Ring Pas", PlannedQty: 2},
			{ToolName: "Grease Gun", PlannedQty: 1},
		},
	})
	if err != nil {
		t.Fatalf("CreateTemplate: %v", err)
	}

	// Create WO from active template with defaults.
	wo, err := woStore.Create(ctx, assetScopeAll, f.plannerID, workorders.CreateInput{
		AssetID:       f.asset1ID,
		JobTemplateID: &tmpl.ID,
		Title:         "PM Pompa Utama Q1",
	})
	if err != nil {
		t.Fatalf("Create WO from template: %v", err)
	}
	if wo.JobTemplateID == nil || *wo.JobTemplateID != tmpl.ID {
		t.Fatalf("JobTemplateID = %v, want %v", wo.JobTemplateID, tmpl.ID)
	}
	if wo.JobTemplateCode != tmpl.Code || wo.JobTemplateName != tmpl.Name {
		t.Fatalf("template code/name = (%q, %q), want (%q, %q)", wo.JobTemplateCode, wo.JobTemplateName, tmpl.Code, tmpl.Name)
	}
	if wo.WOType != workorders.TypeMaintenance || wo.Priority != workorders.PriorityHigh ||
		wo.Description != tmpl.Description || wo.EstimatedDurationMinutes != 90 {
		t.Fatalf("template defaults not applied: type=%s prio=%s desc=%q dur=%d",
			wo.WOType, wo.Priority, wo.Description, wo.EstimatedDurationMinutes)
	}
	// Expected cost: 2 * 150000 + 0.5 * 100000 = 350000.00
	if wo.EstimatedCost != "350000.00" {
		t.Fatalf("EstimatedCost = %q, want 350000.00", wo.EstimatedCost)
	}
	if len(wo.Tasks) != 2 || len(wo.Parts) != 2 || len(wo.Tools) != 2 {
		t.Fatalf("copied plan counts: tasks=%d parts=%d tools=%d", len(wo.Tasks), len(wo.Parts), len(wo.Tools))
	}

	// Verify Get returns template code/name too.
	fetched, err := woStore.Get(ctx, readScopeAll, wo.ID)
	if err != nil {
		t.Fatalf("Get WO: %v", err)
	}
	if fetched.JobTemplateCode != tmpl.Code || fetched.JobTemplateName != tmpl.Name {
		t.Fatalf("Get template code/name = (%q, %q)", fetched.JobTemplateCode, fetched.JobTemplateName)
	}

	// Deactivate template -> creating a new WO from it must fail with ErrTemplateInactive.
	if _, err := jtStore.SetActive(ctx, f.plannerID, tmpl.ID, tmpl.Version, false); err != nil {
		t.Fatalf("SetActive(false): %v", err)
	}
	if _, err := woStore.Create(ctx, assetScopeAll, f.plannerID, workorders.CreateInput{
		AssetID:       f.asset1ID,
		JobTemplateID: &tmpl.ID,
		Title:         "PM Dari Template Nonaktif",
	}); !errors.Is(err, workorders.ErrTemplateInactive) {
		t.Fatalf("Create from inactive template = %v, want ErrTemplateInactive", err)
	}

	// Unknown template ID -> ErrTemplateNotFound.
	missingID := uuid.New()
	if _, err := woStore.Create(ctx, assetScopeAll, f.plannerID, workorders.CreateInput{
		AssetID:       f.asset1ID,
		JobTemplateID: &missingID,
		Title:         "PM Dari Template Hilang",
	}); !errors.Is(err, workorders.ErrTemplateNotFound) {
		t.Fatalf("Create from missing template = %v, want ErrTemplateNotFound", err)
	}
}

func TestWorkOrderExecution(t *testing.T) {
	ctx := tenant.WithID(t.Context(), tenantA)
	f := seedFixture(t, tenantA)

	// Seed a serialized component asset in site1, failure code hierarchy, and an inactive condition.
	tag := uuid.NewString()[:8]
	var (
		compAssetID    uuid.UUID
		symptomID      uuid.UUID
		causeID        uuid.UUID
		otherCauseID   uuid.UUID
		actionID       uuid.UUID
		inactiveSymID  uuid.UUID
		inactiveCondID uuid.UUID
		condRusakID    uuid.UUID
	)
	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO public.assets (asset_code, name, category_id, company_id, site_id, location_id, department_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			"COMP-"+tag, "Motor Pompa Cadangan", f.catID, f.companyID, f.site1ID, f.loc1ID, f.deptID,
		).Scan(&compAssetID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO public.failure_codes (kind, code, name, is_active) VALUES ('SYMPTOM', $1, 'Getaran Tinggi', true) RETURNING id`,
			"SYM-"+tag,
		).Scan(&symptomID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO public.failure_codes (kind, parent_id, parent_kind, code, name, is_active) VALUES ('CAUSE', $1, 'SYMPTOM', $2, 'Bearing Aus', true) RETURNING id`,
			symptomID, "CAU-"+tag,
		).Scan(&causeID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO public.failure_codes (kind, parent_id, parent_kind, code, name, is_active) VALUES ('CAUSE', $1, 'SYMPTOM', $2, 'Poros Bengkok', true) RETURNING id`,
			symptomID, "CAU2-"+tag,
		).Scan(&otherCauseID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO public.failure_codes (kind, parent_id, parent_kind, code, name, is_active) VALUES ('ACTION', $1, 'CAUSE', $2, 'Ganti Bearing', true) RETURNING id`,
			causeID, "ACT-"+tag,
		).Scan(&actionID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO public.failure_codes (kind, code, name, is_active) VALUES ('SYMPTOM', $1, 'Nonaktif', false) RETURNING id`,
			"INACT-"+tag,
		).Scan(&inactiveSymID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO public.asset_conditions (code, name, severity, is_active) VALUES ($1, 'Kondisi Nonaktif', 9, false) RETURNING id`,
			"INACT_"+strings.ToUpper(tag),
		).Scan(&inactiveCondID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT id FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id() AND code = 'RUSAK_RINGAN'`,
		).Scan(&condRusakID); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("seed execution fixtures: %v", err)
	}

	woStore := workorders.NewStore(appDB, approvals.NewStore(appDB, nil), nil)
	assetScope := siteScope(authz.WOCreate, f.companyID, f.site1ID, assets.Data("a"))
	woScope := siteScope(authz.WOExecute, f.companyID, f.site1ID, workorders.Data("w"))

	// Create an emergency WO so it starts immediately in DIKERJAKAN.
	wo, err := woStore.Create(ctx, assetScope, f.plannerID, workorders.CreateInput{
		AssetID:         f.asset1ID,
		Title:           "Eksekusi Perbaikan Pompa",
		WOType:          workorders.TypeRepair,
		Priority:        workorders.PriorityHigh,
		IsEmergency:     true,
		EmergencyReason: "Getaran ekstrem",
		Tasks: []workorders.TaskInput{
			{Seq: 1, Title: "Matikan daya & LOTO"},
			{Seq: 2, Title: "Ganti motor & uji jalan"},
		},
		Parts: []workorders.PartInput{
			{PartName: "Bearing 6205", PartCode: "BRG-6205", PlannedQty: "2", Unit: "pcs", UnitCost: "100000.00"},
		},
		Labor: []workorders.LaborInput{
			{EmployeeID: &f.employeeID, RoleLabel: "Teknisi", PlannedMinutes: 60, HourlyRate: "50000.00"},
		},
	})
	if err != nil {
		t.Fatalf("Create emergency WO: %v", err)
	}
	if wo.StartedAt == nil {
		t.Fatal("expected StartedAt to be set on emergency WO creation")
	}

	// 1. ToggleTask: complete task 1, then toggle back to false, then complete task 1 again.
	tr1, err := woStore.ToggleTask(ctx, woScope, f.plannerID, wo.ID, wo.Tasks[0].ID, true)
	if err != nil || !tr1.Task.IsCompleted || tr1.Task.CompletedBy == nil || *tr1.Task.CompletedBy != f.plannerID || tr1.Task.CompletedAt == nil {
		t.Fatalf("ToggleTask(true) = (%+v, %v)", tr1, err)
	}
	tr1Undo, err := woStore.ToggleTask(ctx, woScope, f.plannerID, wo.ID, wo.Tasks[0].ID, false)
	if err != nil || tr1Undo.Task.IsCompleted || tr1Undo.Task.CompletedBy != nil || tr1Undo.Task.CompletedAt != nil {
		t.Fatalf("ToggleTask(false) = (%+v, %v)", tr1Undo, err)
	}
	if _, err := woStore.ToggleTask(ctx, woScope, f.plannerID, wo.ID, uuid.New(), true); !errors.Is(err, workorders.ErrTaskNotFound) {
		t.Fatalf("ToggleTask(missing) = %v, want ErrTaskNotFound", err)
	}

	// 2. RecordActualPart: update planned part, insert unplanned part with INSTALL, then REMOVE.
	pr1, err := woStore.RecordActualPart(ctx, woScope, f.plannerID, wo.ID, workorders.RecordActualPartInput{
		PartID:    &wo.Parts[0].ID,
		ActualQty: "3",
		Notes:     "1 cadangan",
	})
	if err != nil || pr1.Part.ActualQty != "3.000" {
		t.Fatalf("RecordActualPart(planned) = (%+v, %v)", pr1, err)
	}

	prInstall, err := woStore.RecordActualPart(ctx, woScope, f.plannerID, wo.ID, workorders.RecordActualPartInput{
		PartName:         "Motor Pompa Cadangan",
		AssetComponentID: &compAssetID,
		ActualQty:        "1",
		ComponentAction:  workorders.ComponentActionInstall,
	})
	if err != nil || !prInstall.Part.ComponentEventRecorded || prInstall.Part.ComponentAction == nil || *prInstall.Part.ComponentAction != "INSTALL" {
		t.Fatalf("RecordActualPart(INSTALL) = (%+v, %v)", prInstall, err)
	}

	// Verify component parent_asset_id updated to wo.AssetID and INSTALLED events exist.
	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		var parentID *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT parent_asset_id FROM public.assets WHERE id = $1`, compAssetID).Scan(&parentID); err != nil {
			return err
		}
		if parentID == nil || *parentID != f.asset1ID {
			t.Fatalf("after INSTALL: component parent_asset_id = %v, want %s", parentID, f.asset1ID)
		}
		var installedCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.asset_events WHERE asset_id IN ($1, $2) AND type = 'INSTALLED'`, compAssetID, f.asset1ID).Scan(&installedCount); err != nil {
			return err
		}
		if installedCount != 2 {
			t.Fatalf("expected 2 INSTALLED events (component + parent), got %d", installedCount)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify INSTALL: %v", err)
	}

	prRemove, err := woStore.RecordActualPart(ctx, woScope, f.plannerID, wo.ID, workorders.RecordActualPartInput{
		PartName:         "Lepas Motor Cadangan",
		AssetComponentID: &compAssetID,
		ActualQty:        "1",
		ComponentAction:  workorders.ComponentActionRemove,
	})
	if err != nil || !prRemove.Part.ComponentEventRecorded {
		t.Fatalf("RecordActualPart(REMOVE) = (%+v, %v)", prRemove, err)
	}
	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		var parentID *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT parent_asset_id FROM public.assets WHERE id = $1`, compAssetID).Scan(&parentID); err != nil {
			return err
		}
		if parentID != nil {
			t.Fatalf("after REMOVE: component parent_asset_id = %v, want nil", parentID)
		}
		var removedCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.asset_events WHERE asset_id IN ($1, $2) AND type = 'REMOVED'`, compAssetID, f.asset1ID).Scan(&removedCount); err != nil {
			return err
		}
		if removedCount != 2 {
			t.Fatalf("expected 2 REMOVED events (component + parent), got %d", removedCount)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify REMOVE: %v", err)
	}

	// 3. RecordActualLabor & ControlLaborTimer.
	lrManual, err := woStore.RecordActualLabor(ctx, woScope, f.plannerID, wo.ID, workorders.RecordActualLaborInput{
		LaborID:       &wo.Labor[0].ID,
		ActualMinutes: 30,
		Notes:         "Inspeksi awal",
	})
	if err != nil || lrManual.Labor.ActualMinutes != 30 {
		t.Fatalf("RecordActualLabor = (%+v, %v)", lrManual, err)
	}
	if _, err := woStore.RecordActualLabor(ctx, woScope, f.plannerID, wo.ID, workorders.RecordActualLaborInput{
		EmployeeID:    &f.inactiveEmp,
		ActualMinutes: 15,
	}); !errors.Is(err, workorders.ErrEmployeeInactive) {
		t.Fatalf("RecordActualLabor(inactive) = %v, want ErrEmployeeInactive", err)
	}

	// Start timer -> double start rejected.
	lrStart, err := woStore.ControlLaborTimer(ctx, woScope, f.plannerID, wo.ID, workorders.LaborTimerInput{
		Action:  workorders.TimerActionStart,
		LaborID: &wo.Labor[0].ID,
	})
	if err != nil || lrStart.Labor.TimerStartedAt == nil {
		t.Fatalf("ControlLaborTimer(START) = (%+v, %v)", lrStart, err)
	}
	if _, err := woStore.ControlLaborTimer(ctx, woScope, f.plannerID, wo.ID, workorders.LaborTimerInput{
		Action:  workorders.TimerActionStart,
		LaborID: &wo.Labor[0].ID,
	}); !errors.Is(err, workorders.ErrTimerAlreadyRunning) {
		t.Fatalf("double START = %v, want ErrTimerAlreadyRunning", err)
	}

	// 4. Completion gate: tasks_incomplete + timer_running + condition_required all block SELESAI.
	curWO, err := woStore.Get(ctx, woScope, wo.ID)
	if err != nil {
		t.Fatalf("Get before completion gate: %v", err)
	}
	_, err = woStore.Transition(ctx, woScope, f.plannerID, wo.ID, workorders.TransitionInput{
		Version:  curWO.Version,
		ToStatus: workorders.StatusSelesai,
	})
	var compErr *workorders.CompletionError
	if !errors.Is(err, workorders.ErrCompletionUnmet) || !errors.As(err, &compErr) {
		t.Fatalf("Transition(SELESAI) with unmet reqs = %v, want *CompletionError", err)
	}
	if len(compErr.Reasons) != 3 {
		t.Fatalf("CompletionError.Reasons = %v, want 3 reasons (tasks_incomplete, timer_running, condition_required)", compErr.Reasons)
	}

	// Pause timer -> adds >= 1 minute -> double pause rejected.
	lrPause, err := woStore.ControlLaborTimer(ctx, woScope, f.plannerID, wo.ID, workorders.LaborTimerInput{
		Action:  workorders.TimerActionPause,
		LaborID: &wo.Labor[0].ID,
	})
	if err != nil || lrPause.Labor.TimerStartedAt != nil || lrPause.Labor.ActualMinutes < 31 {
		t.Fatalf("ControlLaborTimer(PAUSE) = (%+v, %v)", lrPause, err)
	}
	if _, err := woStore.ControlLaborTimer(ctx, woScope, f.plannerID, wo.ID, workorders.LaborTimerInput{
		Action:  workorders.TimerActionPause,
		LaborID: &wo.Labor[0].ID,
	}); !errors.Is(err, workorders.ErrTimerNotRunning) {
		t.Fatalf("double PAUSE = %v, want ErrTimerNotRunning", err)
	}

	// 5. Photos: CreatePendingPhoto -> GetPhoto -> MarkPhotoReady -> DeletePendingPhoto -> ErrPhotoLimit.
	pBefore, err := woStore.CreatePendingPhoto(ctx, woScope, f.plannerID, wo.ID, workorders.CreatePhotoInput{
		Phase:       workorders.PhotoPhaseBefore,
		FileName:    "sebelum.jpg",
		ContentType: "image/jpeg",
		SizeBytes:   2048,
	})
	if err != nil || pBefore.Status != workorders.PhotoStatusPending || pBefore.Phase != workorders.PhotoPhaseBefore {
		t.Fatalf("CreatePendingPhoto = (%+v, %v)", pBefore, err)
	}
	gotPhoto, err := woStore.GetPhoto(ctx, woScope, wo.ID, pBefore.ID)
	if err != nil || gotPhoto.ID != pBefore.ID {
		t.Fatalf("GetPhoto = (%+v, %v)", gotPhoto, err)
	}
	pBeforeReady, err := woStore.MarkPhotoReady(ctx, woScope, f.plannerID, wo.ID, pBefore.ID)
	if err != nil || pBeforeReady.Photo.Status != workorders.PhotoStatusReady || pBeforeReady.WOVersion < 1 {
		t.Fatalf("MarkPhotoReady = (%+v, %v)", pBeforeReady, err)
	}
	// DeletePendingPhoto must not delete READY photo.
	if err := woStore.DeletePendingPhoto(ctx, woScope, wo.ID, pBefore.ID); err != nil {
		t.Fatalf("DeletePendingPhoto(ready): %v", err)
	}
	if _, err := woStore.GetPhoto(ctx, woScope, wo.ID, pBefore.ID); err != nil {
		t.Fatalf("READY photo should still exist: %v", err)
	}
	// Pending photo can be deleted.
	pTemp, err := woStore.CreatePendingPhoto(ctx, woScope, f.plannerID, wo.ID, workorders.CreatePhotoInput{
		Phase:       workorders.PhotoPhaseAfter,
		FileName:    "batal.png",
		ContentType: "image/png",
		SizeBytes:   1024,
	})
	if err != nil {
		t.Fatalf("CreatePendingPhoto(temp): %v", err)
	}
	if err := woStore.DeletePendingPhoto(ctx, woScope, wo.ID, pTemp.ID); err != nil {
		t.Fatalf("DeletePendingPhoto(temp): %v", err)
	}
	if _, err := woStore.GetPhoto(ctx, woScope, wo.ID, pTemp.ID); !errors.Is(err, workorders.ErrPhotoNotFound) {
		t.Fatalf("deleted pending photo GetPhoto = %v, want ErrPhotoNotFound", err)
	}

	// Fill up to MaxPhotosPerWO (1 already exists, add 9 more), then 11th must return ErrPhotoLimit.
	for i := 1; i < workorders.MaxPhotosPerWO; i++ {
		if _, err := woStore.CreatePendingPhoto(ctx, woScope, f.plannerID, wo.ID, workorders.CreatePhotoInput{
			Phase:       workorders.PhotoPhaseAfter,
			FileName:    fmt.Sprintf("after-%d.webp", i),
			ContentType: "image/webp",
			SizeBytes:   512,
		}); err != nil {
			t.Fatalf("CreatePendingPhoto %d: %v", i, err)
		}
	}
	if _, err := woStore.CreatePendingPhoto(ctx, woScope, f.plannerID, wo.ID, workorders.CreatePhotoInput{
		Phase:       workorders.PhotoPhaseAfter,
		FileName:    "overflow.jpg",
		ContentType: "image/jpeg",
		SizeBytes:   512,
	}); !errors.Is(err, workorders.ErrPhotoLimit) {
		t.Fatalf("11th photo = %v, want ErrPhotoLimit", err)
	}

	// Detail Photos only returns READY photos (1 READY out of 10 total).
	curWO, err = woStore.Get(ctx, woScope, wo.ID)
	if err != nil {
		t.Fatalf("Get after photos: %v", err)
	}
	if len(curWO.Photos) != 1 || curWO.Photos[0].ID != pBefore.ID {
		t.Fatalf("expected 1 READY photo in detail, got %+v", curWO.Photos)
	}

	// 6. UpdateExecution: failure code hierarchy and condition checks.
	if _, err := woStore.UpdateExecution(ctx, woScope, f.plannerID, wo.ID, workorders.UpdateExecutionInput{
		Version:          curWO.Version,
		FailureSymptomID: &inactiveSymID,
	}); !errors.Is(err, workorders.ErrInvalidFailureHierarchy) {
		t.Fatalf("inactive symptom = %v, want ErrInvalidFailureHierarchy", err)
	}
	if _, err := woStore.UpdateExecution(ctx, woScope, f.plannerID, wo.ID, workorders.UpdateExecutionInput{
		Version:          curWO.Version,
		FailureSymptomID: &symptomID,
		FailureCauseID:   &otherCauseID,
		FailureActionID:  &actionID, // belongs to causeID, not otherCauseID
	}); !errors.Is(err, workorders.ErrInvalidFailureHierarchy) {
		t.Fatalf("mismatched action parent = %v, want ErrInvalidFailureHierarchy", err)
	}
	if _, err := woStore.UpdateExecution(ctx, woScope, f.plannerID, wo.ID, workorders.UpdateExecutionInput{
		Version:             curWO.Version,
		PostWorkConditionID: &inactiveCondID,
	}); !errors.Is(err, workorders.ErrConditionInactive) {
		t.Fatalf("inactive condition = %v, want ErrConditionInactive", err)
	}

	updated, err := woStore.UpdateExecution(ctx, woScope, f.plannerID, wo.ID, workorders.UpdateExecutionInput{
		Version:             curWO.Version,
		FailureSymptomID:    &symptomID,
		FailureCauseID:      &causeID,
		FailureActionID:     &actionID,
		PostWorkConditionID: &condRusakID,
		CompletionNotes:     "Perlu pemantauan getaran 1 minggu",
	})
	if err != nil {
		t.Fatalf("UpdateExecution(valid): %v", err)
	}
	if updated.FailureSymptomName != "Getaran Tinggi" || updated.FailureCauseName != "Bearing Aus" ||
		updated.FailureActionName != "Ganti Bearing" || updated.PostWorkConditionCode != "RUSAK_RINGAN" ||
		updated.CompletionNotes != "Perlu pemantauan getaran 1 minggu" {
		t.Fatalf("unexpected execution fields: %+v", updated.WorkOrder)
	}

	// 7. Complete all tasks and transition to SELESAI -> updates asset condition & records CONDITION_CHANGED.
	ver := updated.Version
	for _, task := range updated.Tasks {
		tr, err := woStore.ToggleTask(ctx, woScope, f.plannerID, wo.ID, task.ID, true)
		if err != nil {
			t.Fatalf("ToggleTask(%s): %v", task.ID, err)
		}
		ver = tr.WOVersion
	}

	doneWO, err := woStore.Transition(ctx, woScope, f.plannerID, wo.ID, workorders.TransitionInput{
		Version:  ver,
		ToStatus: workorders.StatusSelesai,
	})
	if err != nil || doneWO.Status != workorders.StatusSelesai || doneWO.CompletedAt == nil {
		t.Fatalf("Transition(SELESAI) = (status=%s completed=%v err=%v)", doneWO.Status, doneWO.CompletedAt, err)
	}

	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		var assetCondID *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT condition_id FROM public.assets WHERE id = $1`, f.asset1ID).Scan(&assetCondID); err != nil {
			return err
		}
		if assetCondID == nil || *assetCondID != condRusakID {
			t.Fatalf("asset condition_id = %v, want %s", assetCondID, condRusakID)
		}
		var condEventCount int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.asset_events WHERE asset_id = $1 AND type = 'CONDITION_CHANGED'`, f.asset1ID).Scan(&condEventCount); err != nil {
			return err
		}
		if condEventCount != 1 {
			t.Fatalf("expected 1 CONDITION_CHANGED event on asset, got %d", condEventCount)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify asset condition update: %v", err)
	}
}
