//go:build integration

package approvals

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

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
	for _, tc := range []struct {
		id   *tenant.ID
		slug string
	}{{&tenantA, "appr-a-" + suffix}, {&tenantB, "appr-b-" + suffix}} {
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
		if err := deleteTenant(ctx, id); err != nil {
			fmt.Fprintln(os.Stderr, "cleanup:", err)
		}
	}
}

func deleteTenant(ctx context.Context, id tenant.ID) error {
	return asOwner(ctx, id, func(tx pgx.Tx) error {
		for _, stmt := range []string{
			`ALTER TABLE public.approval_actions DISABLE TRIGGER approval_actions_append_only`,
			`DELETE FROM public.approval_actions WHERE tenant_id = public.current_tenant_id()`,
			`ALTER TABLE public.approval_actions ENABLE TRIGGER approval_actions_append_only`,
			`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
			`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
			`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
			`DELETE FROM public.approval_request_steps WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.approval_requests WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.approval_delegations WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.approval_rule_steps WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.approval_rules WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.user_role_assignments WHERE tenant_id = public.current_tenant_id()`,
			`UPDATE public.users SET employee_id = NULL WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.employees WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.roles WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.users WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.asset_categories WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.departments WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.sites WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.companies WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.tenants WHERE id = public.current_tenant_id()`,
		} {
			if _, err := tx.Exec(ctx, stmt); err != nil {
				return fmt.Errorf("%s: %w", stmt, err)
			}
		}
		return nil
	})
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

func ctxFor(id tenant.ID) context.Context {
	return tenant.WithID(context.Background(), id)
}

type recordedJob struct {
	args river.JobArgs
	opts *river.InsertOpts
}

type fakeEnqueuer struct {
	mu   sync.Mutex
	jobs []recordedJob
}

func (f *fakeEnqueuer) Enqueue(_ context.Context, _ db.Tx, args river.JobArgs, opts *river.InsertOpts) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var cp *river.InsertOpts
	if opts != nil {
		c := *opts
		cp = &c
	}
	f.jobs = append(f.jobs, recordedJob{args: args, opts: cp})
	return nil
}

func (f *fakeEnqueuer) list() []recordedJob {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedJob, len(f.jobs))
	copy(out, f.jobs)
	return out
}

type testOrg struct {
	companyID   uuid.UUID
	hqSiteID    uuid.UUID
	regSiteID   uuid.UUID
	branchID    uuid.UUID
	deptOpsID   uuid.UUID
	deptMaintID uuid.UUID
	catID       uuid.UUID
	adminRole   uuid.UUID
	mgrRole     uuid.UUID
	supRole     uuid.UUID
	adminUser   uuid.UUID
	requester   uuid.UUID
	supOps      uuid.UUID
	supMaint    uuid.UUID
	regMgr      uuid.UUID
	hqMgr       uuid.UUID
	delegate    uuid.UUID
}

func seedOrg(t *testing.T, tid tenant.ID) testOrg {
	t.Helper()
	ctx := context.Background()
	var o testOrg
	err := asOwner(ctx, tid, func(tx pgx.Tx) error {
		var err error
		if err = tx.QueryRow(ctx, `INSERT INTO public.companies (code, name) VALUES ($1, 'PT Test') RETURNING id`, "PT-"+uuid.NewString()[:8]).Scan(&o.companyID); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, parent_site_id, code, name) VALUES ($1, NULL, $2, 'HQ') RETURNING id`, o.companyID, "HQ-"+uuid.NewString()[:6]).Scan(&o.hqSiteID); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, parent_site_id, code, name) VALUES ($1, $2, $3, 'Region') RETURNING id`, o.companyID, o.hqSiteID, "REG-"+uuid.NewString()[:6]).Scan(&o.regSiteID); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `INSERT INTO public.sites (company_id, parent_site_id, code, name) VALUES ($1, $2, $3, 'Branch') RETURNING id`, o.companyID, o.regSiteID, "BR-"+uuid.NewString()[:6]).Scan(&o.branchID); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, $2, 'Ops') RETURNING id`, o.companyID, "OPS-"+uuid.NewString()[:6]).Scan(&o.deptOpsID); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `INSERT INTO public.departments (company_id, code, name) VALUES ($1, $2, 'Maint') RETURNING id`, o.companyID, "MNT-"+uuid.NewString()[:6]).Scan(&o.deptMaintID); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `INSERT INTO public.asset_categories (code, name) VALUES ($1, 'Heavy') RETURNING id`, "CAT-"+uuid.NewString()[:6]).Scan(&o.catID); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT id FROM public.roles WHERE tenant_id = $1::uuid AND builtin_key = 'tenant_admin'`, tid.String()).Scan(&o.adminRole); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT id FROM public.roles WHERE tenant_id = $1::uuid AND builtin_key = 'site_manager'`, tid.String()).Scan(&o.mgrRole); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `SELECT id FROM public.roles WHERE tenant_id = $1::uuid AND builtin_key = 'supervisor'`, tid.String()).Scan(&o.supRole); err != nil {
			return err
		}

		mkUser := func(name string) (uuid.UUID, error) {
			var id uuid.UUID
			sub := uuid.NewString()
			err := tx.QueryRow(ctx, `
				INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
				VALUES ('http://itest', $1, $2, $3, 'active')
				RETURNING id`, sub, name+"-"+sub[:6]+"@example.test", name).Scan(&id)
			return id, err
		}
		for _, pair := range []struct {
			dst  *uuid.UUID
			name string
		}{
			{&o.adminUser, "Admin"},
			{&o.requester, "Requester"},
			{&o.supOps, "SupOps"},
			{&o.supMaint, "SupMaint"},
			{&o.regMgr, "RegMgr"},
			{&o.hqMgr, "HqMgr"},
			{&o.delegate, "Delegate"},
		} {
			*pair.dst, err = mkUser(pair.name)
			if err != nil {
				return err
			}
		}

		// Link SupOps to an active employee in deptOps for FOLLOW_EMPLOYEE testing.
		var empOps uuid.UUID
		if err = tx.QueryRow(ctx, `
			INSERT INTO public.employees (company_id, site_id, department_id, employee_no, name)
			VALUES ($1, $2, $3, $4, 'Emp Ops')
			RETURNING id`, o.companyID, o.branchID, o.deptOpsID, "EMP-"+uuid.NewString()[:6]).Scan(&empOps); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE public.users SET employee_id = $1 WHERE id = $2`, empOps, o.supOps); err != nil {
			return err
		}

		// Role assignments:
		// Admin -> tenant_admin (TENANT / ALL)
		if _, err = tx.Exec(ctx, `
			INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, department_mode)
			VALUES ($1, $2, 'TENANT', 'ALL')`, o.adminUser, o.adminRole); err != nil {
			return err
		}
		// SupOps -> supervisor at Branch with FOLLOW_EMPLOYEE (matches deptOps)
		if _, err = tx.Exec(ctx, `
			INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, company_id, site_id, department_mode)
			VALUES ($1, $2, 'SITE', $3, $4, 'FOLLOW_EMPLOYEE')`, o.supOps, o.supRole, o.companyID, o.branchID); err != nil {
			return err
		}
		// SupMaint -> supervisor at Branch with FIXED deptMaint
		if _, err = tx.Exec(ctx, `
			INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, company_id, site_id, department_mode, department_id)
			VALUES ($1, $2, 'SITE', $3, $4, 'FIXED', $5)`, o.supMaint, o.supRole, o.companyID, o.branchID, o.deptMaintID); err != nil {
			return err
		}
		// RegMgr -> site_manager at Region (PARENT_SITE depth 1 from Branch), ALL departments
		if _, err = tx.Exec(ctx, `
			INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, company_id, site_id, department_mode)
			VALUES ($1, $2, 'SITE', $3, $4, 'ALL')`, o.regMgr, o.mgrRole, o.companyID, o.regSiteID); err != nil {
			return err
		}
		// HqMgr -> site_manager at HQ (PARENT_SITE depth 2 from Branch), ALL departments
		if _, err = tx.Exec(ctx, `
			INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, company_id, site_id, department_mode)
			VALUES ($1, $2, 'SITE', $3, $4, 'ALL')`, o.hqMgr, o.mgrRole, o.companyID, o.hqSiteID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seedOrg: %v", err)
	}
	return o
}

func TestRuleCRUDAndSnapshotImmutability(t *testing.T) {
	ctx := ctxFor(tenantA)
	o := seedOrg(t, tenantA)
	store := NewStore(appDB, nil)

	rule, err := store.CreateRule(ctx, o.adminUser, RuleInput{
		Name:          "Transfer Rule",
		DocumentType:  DocTransfer,
		SiteID:        uuidPtr(o.branchID),
		PriorityOrder: 10,
		IsActive:      true,
		Steps: []RuleStepInput{
			{
				StepNo:         1,
				ApproverType:   ApproverRole,
				RoleID:         uuidPtr(o.supRole),
				SiteMode:       siteModePtr(SiteModeDocument),
				EscalationType: EscalateNextStep,
			},
			{
				StepNo:         2,
				ApproverType:   ApproverRole,
				RoleID:         uuidPtr(o.mgrRole),
				SiteMode:       siteModePtr(SiteModeParent),
				ParentLevels:   i32Ptr(1),
				EscalationType: EscalateTenantAdmin,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}
	if rule.Version != 1 || len(rule.Steps) != 2 {
		t.Fatalf("rule = %+v, want version=1 and 2 steps", rule)
	}

	// Submit a request against this rule.
	req, err := store.Submit(ctx, SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocTransfer,
			DocumentID:      uuid.New(),
			DocumentRef:     "TRF-100",
			CompanyID:       o.companyID,
			SiteID:          o.branchID,
			DepartmentID:    uuidPtr(o.deptOpsID),
			RequesterUserID: o.requester,
		},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if req.Status != StatusPending || req.TotalSteps != 2 || req.CurrentStepNo != 1 {
		t.Fatalf("req = %+v, want PENDING step 1/2", req)
	}

	// Update rule with wrong version fails.
	if _, err := store.UpdateRule(ctx, o.adminUser, rule.ID, 99, RuleInput{
		Name:          "Stale",
		DocumentType:  DocTransfer,
		PriorityOrder: 10,
		IsActive:      true,
		Steps:         []RuleStepInput{{StepNo: 1, ApproverType: ApproverUser, UserID: uuidPtr(o.hqMgr), EscalationType: EscalateTenantAdmin}},
	}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("UpdateRule stale version = %v, want ErrVersionConflict", err)
	}

	// Update rule to 1 step, then delete it: existing request snapshot must remain 2 steps.
	updated, err := store.UpdateRule(ctx, o.adminUser, rule.ID, rule.Version, RuleInput{
		Name:          "Transfer Rule v2",
		DocumentType:  DocTransfer,
		SiteID:        uuidPtr(o.branchID),
		PriorityOrder: 10,
		IsActive:      true,
		Steps:         []RuleStepInput{{StepNo: 1, ApproverType: ApproverUser, UserID: uuidPtr(o.hqMgr), EscalationType: EscalateTenantAdmin}},
	})
	if err != nil {
		t.Fatalf("UpdateRule: %v", err)
	}
	if updated.Version != 2 || len(updated.Steps) != 1 {
		t.Fatalf("updated = %+v, want version=2 and 1 step", updated)
	}
	if err := store.DeleteRule(ctx, o.adminUser, rule.ID); err != nil {
		t.Fatalf("DeleteRule: %v", err)
	}

	// Existing request still has 2 snapshotted steps and completes normally.
	snap, err := store.GetRequest(ctx, o.adminUser, req.ID, true)
	if err != nil {
		t.Fatalf("GetRequest: %v", err)
	}
	if snap.TotalSteps != 2 || len(snap.Steps) != 2 || snap.RuleName != "Transfer Rule" {
		t.Fatalf("snapshot mutated: %+v", snap)
	}
}

func TestMultiLevelParentSiteAndDepartmentMode(t *testing.T) {
	ctx := ctxFor(tenantA)
	o := seedOrg(t, tenantA)
	store := NewStore(appDB, nil)

	_, err := store.CreateRule(ctx, o.adminUser, RuleInput{
		Name:          "3-Level WO",
		DocumentType:  DocWorkOrder,
		SiteID:        uuidPtr(o.branchID),
		MinCost:       strPtr("5000000.00"),
		PriorityOrder: 5,
		IsActive:      true,
		Steps: []RuleStepInput{
			{
				StepNo:         1,
				ApproverType:   ApproverRole,
				RoleID:         uuidPtr(o.supRole),
				SiteMode:       siteModePtr(SiteModeDocument),
				EscalationType: EscalateNextStep,
			},
			{
				StepNo:         2,
				ApproverType:   ApproverRole,
				RoleID:         uuidPtr(o.mgrRole),
				SiteMode:       siteModePtr(SiteModeParent),
				ParentLevels:   i32Ptr(1),
				EscalationType: EscalateNextStep,
			},
			{
				StepNo:         3,
				ApproverType:   ApproverRole,
				RoleID:         uuidPtr(o.mgrRole),
				SiteMode:       siteModePtr(SiteModeParent),
				ParentLevels:   i32Ptr(2),
				EscalationType: EscalateTenantAdmin,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	req, err := store.Submit(ctx, SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocWorkOrder,
			DocumentID:      uuid.New(),
			DocumentRef:     "WO-2026-001",
			CompanyID:       o.companyID,
			SiteID:          o.branchID,
			DepartmentID:    uuidPtr(o.deptOpsID),
			Cost:            strPtr("12000000.00"),
			RequesterUserID: o.requester,
		},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	// Step 1: SupMaint (FIXED deptMaint) must NOT be allowed; SupOps (FOLLOW_EMPLOYEE deptOps) MUST succeed.
	if _, err := store.Approve(ctx, o.supMaint, req.ID, req.Version, "wrong dept"); !errors.Is(err, ErrNotApprover) {
		t.Fatalf("SupMaint approve = %v, want ErrNotApprover", err)
	}
	req, err = store.Approve(ctx, o.supOps, req.ID, req.Version, "ok step 1")
	if err != nil {
		t.Fatalf("SupOps approve: %v", err)
	}
	if req.CurrentStepNo != 2 || req.Status != StatusPending {
		t.Fatalf("after step 1: step=%d status=%s, want 2 PENDING", req.CurrentStepNo, req.Status)
	}

	// Step 2: RegMgr (PARENT_SITE level 1 = Region).
	req, err = store.Approve(ctx, o.regMgr, req.ID, req.Version, "ok step 2")
	if err != nil {
		t.Fatalf("RegMgr approve: %v", err)
	}
	if req.CurrentStepNo != 3 || req.Status != StatusPending {
		t.Fatalf("after step 2: step=%d status=%s, want 3 PENDING", req.CurrentStepNo, req.Status)
	}

	// Step 3: HqMgr (PARENT_SITE level 2 = HQ).
	req, err = store.Approve(ctx, o.hqMgr, req.ID, req.Version, "final ok")
	if err != nil {
		t.Fatalf("HqMgr approve: %v", err)
	}
	if req.Status != StatusApproved || req.DecidedAt == nil {
		t.Fatalf("after step 3: status=%s decided_at=%v, want APPROVED", req.Status, req.DecidedAt)
	}
}

func TestSelfApprovalBlockedAndEscalated(t *testing.T) {
	ctx := ctxFor(tenantA)
	o := seedOrg(t, tenantA)
	store := NewStore(appDB, nil)

	// Rule where step 1 targets SupOps (who is also the requester) -> must escalate to step 2 (RegMgr), NEVER skip/auto-approve!
	_, err := store.CreateRule(ctx, o.adminUser, RuleInput{
		Name:          "Self Approval Test",
		DocumentType:  DocEmergencyWO,
		SiteID:        uuidPtr(o.branchID),
		PriorityOrder: 1,
		IsActive:      true,
		Steps: []RuleStepInput{
			{
				StepNo:         1,
				ApproverType:   ApproverUser,
				UserID:         uuidPtr(o.supOps),
				EscalationType: EscalateNextStep,
			},
			{
				StepNo:         2,
				ApproverType:   ApproverUser,
				UserID:         uuidPtr(o.regMgr),
				EscalationType: EscalateTenantAdmin,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	req, err := store.Submit(ctx, SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocEmergencyWO,
			DocumentID:      uuid.New(),
			DocumentRef:     "EWO-001",
			CompanyID:       o.companyID,
			SiteID:          o.branchID,
			RequesterUserID: o.supOps,
		},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	// Step 1 had 0 non-requester candidates, so it escalated to step 2 with an ESCALATED action logged.
	if req.Status != StatusPending || req.CurrentStepNo != 2 {
		t.Fatalf("req status=%s step=%d, want PENDING step 2", req.Status, req.CurrentStepNo)
	}
	if req.Steps[0].Status != StepEscalated {
		t.Fatalf("step 1 status = %s, want ESCALATED", req.Steps[0].Status)
	}

	// Requester attempting to approve directly on step 2 gets ErrSelfApproval.
	if _, err := store.Approve(ctx, o.supOps, req.ID, req.Version, "self"); !errors.Is(err, ErrSelfApproval) {
		t.Fatalf("requester approve = %v, want ErrSelfApproval", err)
	}
}

func TestNoCandidateEscalatesNeverAutoApproves(t *testing.T) {
	ctx := ctxFor(tenantA)
	o := seedOrg(t, tenantA)
	store := NewStore(appDB, nil)

	// Step 1 asks for PARENT_SITE 5 levels above Branch (does not exist) with NEXT_STEP escalation and no step 2.
	_, err := store.CreateRule(ctx, o.adminUser, RuleInput{
		Name:          "No Candidate Rule",
		DocumentType:  DocDisposal,
		SiteID:        uuidPtr(o.branchID),
		PriorityOrder: 1,
		IsActive:      true,
		Steps: []RuleStepInput{
			{
				StepNo:         1,
				ApproverType:   ApproverRole,
				RoleID:         uuidPtr(o.mgrRole),
				SiteMode:       siteModePtr(SiteModeParent),
				ParentLevels:   i32Ptr(5),
				EscalationType: EscalateNextStep,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	req, err := store.Submit(ctx, SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocDisposal,
			DocumentID:      uuid.New(),
			DocumentRef:     "DSP-001",
			CompanyID:       o.companyID,
			SiteID:          o.branchID,
			RequesterUserID: o.requester,
		},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if req.Status != StatusEscalated {
		t.Fatalf("status = %s, want ESCALATED (never auto-approved)", req.Status)
	}
}

func TestRejectRequiresNoteAndResubmitRestartsStep1(t *testing.T) {
	ctx := ctxFor(tenantA)
	o := seedOrg(t, tenantA)
	store := NewStore(appDB, nil)

	_, err := store.CreateRule(ctx, o.adminUser, RuleInput{
		Name:          "Stocktake Rule",
		DocumentType:  DocStocktakeAdjustment,
		SiteID:        uuidPtr(o.branchID),
		PriorityOrder: 1,
		IsActive:      true,
		Steps: []RuleStepInput{
			{StepNo: 1, ApproverType: ApproverUser, UserID: uuidPtr(o.supOps), EscalationType: EscalateNextStep},
			{StepNo: 2, ApproverType: ApproverUser, UserID: uuidPtr(o.regMgr), EscalationType: EscalateTenantAdmin},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	docID := uuid.New()
	sub := SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocStocktakeAdjustment,
			DocumentID:      docID,
			DocumentRef:     "ST-001",
			CompanyID:       o.companyID,
			SiteID:          o.branchID,
			RequesterUserID: o.requester,
		},
	}

	req1, err := store.Submit(ctx, sub)
	if err != nil {
		t.Fatalf("Submit round 1: %v", err)
	}
	// Duplicate active submission fails with ErrAlreadyPending.
	if _, err := store.Submit(ctx, sub); !errors.Is(err, ErrAlreadyPending) {
		t.Fatalf("duplicate Submit = %v, want ErrAlreadyPending", err)
	}

	// Approve step 1, then reject step 2.
	req1, err = store.Approve(ctx, o.supOps, req1.ID, req1.Version, "step 1 ok")
	if err != nil {
		t.Fatalf("Approve step 1: %v", err)
	}
	if _, err := store.Reject(ctx, o.regMgr, req1.ID, req1.Version, "   "); !errors.Is(err, ErrNoteRequired) {
		t.Fatalf("Reject blank note = %v, want ErrNoteRequired", err)
	}
	req1, err = store.Reject(ctx, o.regMgr, req1.ID, req1.Version, "quantity variance unexplained")
	if err != nil {
		t.Fatalf("Reject step 2: %v", err)
	}
	if req1.Status != StatusRejected {
		t.Fatalf("status = %s, want REJECTED", req1.Status)
	}

	// Resubmit starts round 2 from step 1.
	req2, err := store.Submit(ctx, sub)
	if err != nil {
		t.Fatalf("Submit round 2: %v", err)
	}
	if req2.Round != 2 || req2.CurrentStepNo != 1 || req2.Status != StatusPending {
		t.Fatalf("round 2 = round:%d step:%d status:%s, want 2/1/PENDING", req2.Round, req2.CurrentStepNo, req2.Status)
	}
}

func TestDelegationAndInbox(t *testing.T) {
	ctx := ctxFor(tenantA)
	o := seedOrg(t, tenantA)
	store := NewStore(appDB, nil)

	_, err := store.CreateRule(ctx, o.adminUser, RuleInput{
		Name:          "Delegation Rule",
		DocumentType:  DocTransfer,
		SiteID:        uuidPtr(o.hqSiteID),
		PriorityOrder: 1,
		IsActive:      true,
		Steps: []RuleStepInput{
			{StepNo: 1, ApproverType: ApproverUser, UserID: uuidPtr(o.hqMgr), EscalationType: EscalateTenantAdmin},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	now := time.Now().UTC()
	del, err := store.CreateDelegation(ctx, o.hqMgr, DelegationInput{
		DelegateUserID: o.delegate,
		DocumentType:   docTypePtr(DocTransfer),
		StartsAt:       now.Add(-time.Hour),
		EndsAt:         now.Add(24 * time.Hour),
		Reason:         "Annual leave",
	})
	if err != nil {
		t.Fatalf("CreateDelegation: %v", err)
	}

	req, err := store.Submit(ctx, SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocTransfer,
			DocumentID:      uuid.New(),
			DocumentRef:     "TRF-DEL-1",
			CompanyID:       o.companyID,
			SiteID:          o.hqSiteID,
			RequesterUserID: o.requester,
		},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	inbox, err := store.ListInbox(ctx, o.delegate)
	if err != nil {
		t.Fatalf("ListInbox: %v", err)
	}
	found := false
	for _, item := range inbox {
		if item.Request.ID == req.ID {
			found = true
			if item.OnBehalfOfUserID == nil || *item.OnBehalfOfUserID != o.hqMgr {
				t.Fatalf("inbox OnBehalfOfUserID = %v, want %s", item.OnBehalfOfUserID, o.hqMgr)
			}
		}
	}
	if !found {
		t.Fatalf("expected request %s in delegate inbox", req.ID)
	}

	approved, err := store.Approve(ctx, o.delegate, req.ID, req.Version, "approved as delegate")
	if err != nil {
		t.Fatalf("delegate Approve: %v", err)
	}
	if approved.Status != StatusApproved {
		t.Fatalf("status = %s, want APPROVED", approved.Status)
	}
	lastAction := approved.Actions[len(approved.Actions)-1]
	if lastAction.OnBehalfOfUserID == nil || *lastAction.OnBehalfOfUserID != o.hqMgr {
		t.Fatalf("action OnBehalfOfUserID = %v, want %s", lastAction.OnBehalfOfUserID, o.hqMgr)
	}

	// Non-delegator non-admin cannot revoke.
	if _, err := store.RevokeDelegation(ctx, o.requester, del.ID, false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-delegator RevokeDelegation = %v, want ErrForbidden", err)
	}
	revoked, err := store.RevokeDelegation(ctx, o.hqMgr, del.ID, false)
	if err != nil || revoked.Status != DelegationRevoked {
		t.Fatalf("RevokeDelegation = (%+v, %v), want REVOKED", revoked, err)
	}
}

func TestWorkersReminderAndTimeoutIdempotency(t *testing.T) {
	ctx := ctxFor(tenantA)
	o := seedOrg(t, tenantA)
	enq := &fakeEnqueuer{}
	store := NewStore(appDB, enq)

	_, err := store.CreateRule(ctx, o.adminUser, RuleInput{
		Name:          "SLA Rule",
		DocumentType:  DocWorkOrder,
		SiteID:        uuidPtr(o.regSiteID),
		PriorityOrder: 1,
		IsActive:      true,
		Steps: []RuleStepInput{
			{
				StepNo:         1,
				ApproverType:   ApproverUser,
				UserID:         uuidPtr(o.regMgr),
				ReminderHours:  i32Ptr(4),
				TimeoutHours:   i32Ptr(8),
				EscalationType: EscalateNextStep,
			},
			{
				StepNo:         2,
				ApproverType:   ApproverUser,
				UserID:         uuidPtr(o.hqMgr),
				EscalationType: EscalateTenantAdmin,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	req, err := store.Submit(ctx, SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocWorkOrder,
			DocumentID:      uuid.New(),
			DocumentRef:     "WO-SLA-1",
			CompanyID:       o.companyID,
			SiteID:          o.regSiteID,
			RequesterUserID: o.requester,
		},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	// Both reminder and timeout jobs must have been enqueued inside Submit tx.
	jobs := enq.list()
	if len(jobs) != 2 {
		t.Fatalf("enqueued %d jobs, want 2 (reminder + timeout)", len(jobs))
	}

	tj, err := tenant.JobFor(ctx)
	if err != nil {
		t.Fatalf("tenant.JobFor: %v", err)
	}
	remArgs := ReminderArgs{Job: tj, RequestID: req.ID, StepNo: 1, Round: 1}
	if err := store.ProcessReminder(ctx, remArgs); err != nil {
		t.Fatalf("ProcessReminder #1: %v", err)
	}
	if err := store.ProcessReminder(ctx, remArgs); err != nil {
		t.Fatalf("ProcessReminder #2 (idempotent): %v", err)
	}

	afterRem, err := store.GetRequest(ctx, o.adminUser, req.ID, true)
	if err != nil {
		t.Fatalf("GetRequest: %v", err)
	}
	remCount := 0
	for _, a := range afterRem.Actions {
		if a.Action == ActionReminded {
			remCount++
		}
	}
	if remCount != 1 {
		t.Fatalf("REMINDED action count = %d, want 1", remCount)
	}

	// Force due_at into the past so ProcessTimeout triggers escalation to step 2.
	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE public.approval_request_steps
			   SET due_at = now() - interval '1 minute'
			 WHERE request_id = $1 AND step_no = 1`, req.ID)
		return err
	}); err != nil {
		t.Fatalf("backdate due_at: %v", err)
	}

	toArgs := TimeoutArgs{Job: tj, RequestID: req.ID, StepNo: 1, Round: 1}
	if err := store.ProcessTimeout(ctx, toArgs); err != nil {
		t.Fatalf("ProcessTimeout #1: %v", err)
	}
	if err := store.ProcessTimeout(ctx, toArgs); err != nil {
		t.Fatalf("ProcessTimeout #2 (idempotent): %v", err)
	}

	afterTo, err := store.GetRequest(ctx, o.adminUser, req.ID, true)
	if err != nil {
		t.Fatalf("GetRequest after timeout: %v", err)
	}
	if afterTo.Status != StatusPending || afterTo.CurrentStepNo != 2 {
		t.Fatalf("after timeout: status=%s step=%d, want PENDING step 2", afterTo.Status, afterTo.CurrentStepNo)
	}
	if afterTo.Steps[0].Status != StepEscalated || afterTo.Steps[1].Status != StepPending {
		t.Fatalf("step statuses = (%s, %s), want (ESCALATED, PENDING)", afterTo.Steps[0].Status, afterTo.Steps[1].Status)
	}
}

func TestAppendOnlyActionsAndTenantIsolation(t *testing.T) {
	ctxA := ctxFor(tenantA)
	ctxB := ctxFor(tenantB)
	oA := seedOrg(t, tenantA)
	store := NewStore(appDB, nil)

	rule, err := store.CreateRule(ctxA, oA.adminUser, RuleInput{
		Name:          "Tenant A Only",
		DocumentType:  DocDisposal,
		SiteID:        uuidPtr(oA.hqSiteID),
		PriorityOrder: 1,
		IsActive:      true,
		Steps: []RuleStepInput{
			{StepNo: 1, ApproverType: ApproverUser, UserID: uuidPtr(oA.hqMgr), EscalationType: EscalateTenantAdmin},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}
	req, err := store.Submit(ctxA, SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocDisposal,
			DocumentID:      uuid.New(),
			DocumentRef:     "DSP-ISO-1",
			CompanyID:       oA.companyID,
			SiteID:          oA.hqSiteID,
			RequesterUserID: oA.requester,
		},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	// Tenant B cannot see Tenant A's rule or request.
	if _, err := store.GetRule(ctxB, rule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("tenant B GetRule = %v, want ErrNotFound", err)
	}
	if _, err := store.GetRequest(ctxB, uuid.New(), req.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("tenant B GetRequest = %v, want ErrNotFound", err)
	}

	// Append-only: UPDATE and DELETE on approval_actions are refused even for the table owner.
	if err := asOwner(ctxA, tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctxA, `UPDATE public.approval_actions SET note = 'tampered' WHERE request_id = $1`, req.ID)
		return err
	}); err == nil {
		t.Fatal("expected UPDATE on approval_actions to fail")
	}
	if err := asOwner(ctxA, tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctxA, `DELETE FROM public.approval_actions WHERE request_id = $1`, req.ID)
		return err
	}); err == nil {
		t.Fatal("expected DELETE on approval_actions to fail")
	}
}

func TestDepartmentlessDocumentRequiresAllDepartmentMode(t *testing.T) {
	ctx := ctxFor(tenantA)
	o := seedOrg(t, tenantA)
	store := NewStore(appDB, nil)

	// Add an active supervisor at Branch with department_mode = 'ALL'.
	var supAll uuid.UUID
	if err := asOwner(ctx, tenantA, func(tx pgx.Tx) error {
		sub := uuid.NewString()
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, status)
			VALUES ('http://itest', $1, $2, 'SupAll', 'active')
			RETURNING id`, sub, "supall-"+sub[:6]+"@example.test").Scan(&supAll); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, company_id, site_id, department_mode)
			VALUES ($1, $2, 'SITE', $3, $4, 'ALL')`, supAll, o.supRole, o.companyID, o.branchID)
		return err
	}); err != nil {
		t.Fatalf("seed SupAll: %v", err)
	}

	_, err := store.CreateRule(ctx, o.adminUser, RuleInput{
		Name:          "Deptless Transfer Rule",
		DocumentType:  DocTransfer,
		SiteID:        uuidPtr(o.branchID),
		PriorityOrder: 1,
		IsActive:      true,
		Steps: []RuleStepInput{
			{
				StepNo:         1,
				ApproverType:   ApproverRole,
				RoleID:         uuidPtr(o.supRole),
				SiteMode:       siteModePtr(SiteModeDocument),
				EscalationType: EscalateTenantAdmin,
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateRule: %v", err)
	}

	// Submit document with DepartmentID == nil.
	req, err := store.Submit(ctx, SubmitInput{
		DocumentContext: DocumentContext{
			DocumentType:    DocTransfer,
			DocumentID:      uuid.New(),
			DocumentRef:     "TRF-NODEPT-1",
			CompanyID:       o.companyID,
			SiteID:          o.branchID,
			DepartmentID:    nil,
			RequesterUserID: o.requester,
		},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	// SupOps (FOLLOW_EMPLOYEE) and SupMaint (FIXED) must be excluded.
	if _, err := store.Approve(ctx, o.supOps, req.ID, req.Version, "follow_emp"); !errors.Is(err, ErrNotApprover) {
		t.Fatalf("SupOps approve = %v, want ErrNotApprover", err)
	}
	if _, err := store.Approve(ctx, o.supMaint, req.ID, req.Version, "fixed_dept"); !errors.Is(err, ErrNotApprover) {
		t.Fatalf("SupMaint approve = %v, want ErrNotApprover", err)
	}

	// SupAll (department_mode = 'ALL') must be allowed to approve.
	approved, err := store.Approve(ctx, supAll, req.ID, req.Version, "all_dept ok")
	if err != nil {
		t.Fatalf("SupAll approve: %v", err)
	}
	if approved.Status != StatusApproved {
		t.Fatalf("status = %s, want APPROVED", approved.Status)
	}
}
