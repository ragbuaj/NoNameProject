//go:build integration

// Runs against the docker compose PostgreSQL with .env loaded:
//
//	make test-integration
package onboarding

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

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/config"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/users"
	"github.com/ragbuaj/NoNameProject/backend/internal/idp"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const testIssuer = "http://localhost:8180/realms/onboarding-itest"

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
	}{{&tenantA, "ob-a-" + suffix}, {&tenantB, "ob-b-" + suffix}} {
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
		if err := dropAudit(ctx, tx); err != nil {
			return err
		}
		for _, sql := range []string{
			`DELETE FROM public.onboarding_invitations WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.user_role_assignments WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.roles WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.users WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.departments WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.failure_codes WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.asset_code_counters WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.asset_code_formats WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.asset_conditions WHERE tenant_id = public.current_tenant_id()`,
		} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		for {
			tag, err := tx.Exec(ctx, `DELETE FROM public.sites s WHERE s.tenant_id = public.current_tenant_id() AND NOT EXISTS (SELECT 1 FROM public.sites c WHERE c.parent_site_id = s.id)`)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				break
			}
		}
		for _, sql := range []string{
			`DELETE FROM public.companies WHERE tenant_id = public.current_tenant_id()`,
			`DELETE FROM public.tenants WHERE id = public.current_tenant_id()`,
		} {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		return nil
	})
}

func dropAudit(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{
		`ALTER TABLE public.audit_log DISABLE TRIGGER audit_log_append_only`,
		`DELETE FROM public.audit_log WHERE tenant_id = public.current_tenant_id()`,
		`ALTER TABLE public.audit_log ENABLE TRIGGER audit_log_append_only`,
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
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

func ownerUUID(t *testing.T, id tenant.ID, sql string, args ...any) uuid.UUID {
	t.Helper()
	var out uuid.UUID
	if err := asOwner(context.Background(), id, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&out)
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func ownerExec(t *testing.T, id tenant.ID, sql string, args ...any) {
	t.Helper()
	if err := asOwner(context.Background(), id, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	}); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func createAdminUser(t *testing.T, id tenant.ID, email string) uuid.UUID {
	t.Helper()
	sub := "admin-" + uuid.NewString()
	uid := ownerUUID(t, id, `
		INSERT INTO public.users (idp_issuer, idp_subject, email, display_name)
		VALUES ($1, $2, $3, 'Admin User')
		RETURNING id`, testIssuer, sub, email)
	if err := asOwner(context.Background(), id, func(tx pgx.Tx) error {
		return db.GrantTenantAdminTx(context.Background(), tx, uuid.MustParse(id.String()), uid)
	}); err != nil {
		t.Fatalf("GrantTenantAdminTx: %v", err)
	}
	return uid
}

func builtinRoleID(t *testing.T, id tenant.ID, key string) uuid.UUID {
	t.Helper()
	return ownerUUID(t, id, `
		SELECT id FROM public.roles
		 WHERE tenant_id = public.current_tenant_id() AND builtin_key = $1`, key)
}

func createCustomRoleWithPerms(t *testing.T, id tenant.ID, name string, perms ...authz.Permission) uuid.UUID {
	t.Helper()
	rid := ownerUUID(t, id, `INSERT INTO public.roles (name) VALUES ($1) RETURNING id`, name)
	for _, p := range perms {
		ownerExec(t, id, `
			INSERT INTO public.role_permissions (role_id, permission_code, data_scope)
			VALUES ($1, $2, 'ALL')`, rid, string(p))
	}
	return rid
}

func createUserWithRole(t *testing.T, id tenant.ID, email string, roleID uuid.UUID) uuid.UUID {
	t.Helper()
	sub := "user-" + uuid.NewString()
	uid := ownerUUID(t, id, `
		INSERT INTO public.users (idp_issuer, idp_subject, email, display_name)
		VALUES ($1, $2, $3, 'Test User')
		RETURNING id`, testIssuer, sub, email)
	ownerExec(t, id, `
		INSERT INTO public.user_role_assignments (user_id, role_id, scope_type, department_mode)
		VALUES ($1, $2, 'TENANT', 'ALL')`, uid, roleID)
	return uid
}

type fakeIDP struct {
	mu              sync.Mutex
	nextSubject     string
	lastRedirectURI string
	deletedSubjects []string
	createErr       error
}

func (f *fakeIDP) Configured() bool { return true }

func (f *fakeIDP) CreateUser(_ context.Context, in idp.CreateUserInput) (idp.CreatedUser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return idp.CreatedUser{}, f.createErr
	}
	f.lastRedirectURI = in.RedirectURI
	sub := f.nextSubject
	if sub == "" {
		sub = "kc-" + uuid.NewString()
	}
	f.nextSubject = ""
	return idp.CreatedUser{Issuer: testIssuer, Subject: sub}, nil
}

func (f *fakeIDP) DeleteUser(_ context.Context, subject string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedSubjects = append(f.deletedSubjects, subject)
	return nil
}

func (f *fakeIDP) deleted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.deletedSubjects)
}

func TestOnboardTenant(t *testing.T) {
	slug := fmt.Sprintf("onboard-t-%d", time.Now().UnixNano())
	res, err := OnboardTenant(context.Background(), ownerURL, OnboardTenantInput{
		Slug: slug,
		Name: "PT Onboarding Test",
		Setup: SetupInput{
			CompanyCode:    "PTOB",
			CompanyName:    "PT Onboarding",
			SiteCode:       "HQ",
			SiteName:       "Headquarters",
			DepartmentCode: "OPS",
			DepartmentName: "Operations",
		},
		AdminIssuer:  testIssuer,
		AdminSubject: "boot-" + uuid.NewString(),
		AdminEmail:   "boot@example.test",
		AdminName:    "Bootstrap Admin",
	})
	if err != nil {
		t.Fatalf("OnboardTenant error = %v", err)
	}
	tid := tenant.MustParse(res.TenantID.String())
	t.Cleanup(func() { _ = deleteTenant(context.Background(), tid) })

	if res.CompanyID == uuid.Nil || res.SiteID == uuid.Nil || res.DepartmentID == nil || res.AdminUserID == nil {
		t.Fatalf("unexpected OnboardTenantResult = %+v", res)
	}

	store := NewStore(appDB, access.NewResolver(appDB), &fakeIDP{}, "https://app.test")
	st, err := store.GetStatus(ctxOf(tid))
	if err != nil {
		t.Fatalf("GetStatus error = %v", err)
	}
	if !st.Completed || st.CompanyCount != 1 || st.SiteCount != 1 || st.DepartmentCount != 1 || st.UserCount != 1 {
		t.Errorf("unexpected status = %+v", st)
	}
	if !st.AssetCodeFormat.Configured || st.ConditionCount == 0 || st.FailureCodeCount == 0 {
		t.Errorf("defaults not seeded: %+v", st)
	}
}

func TestCompleteSetupAndAlreadyOnboarded(t *testing.T) {
	tid := tenant.MustParse(uuid.NewString())
	slug := fmt.Sprintf("setup-t-%d", time.Now().UnixNano())
	if err := asOwner(context.Background(), tid, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, tid.String(), slug)
		return err
	}); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	t.Cleanup(func() { _ = deleteTenant(context.Background(), tid) })

	adminID := createAdminUser(t, tid, "setup-admin@example.test")
	store := NewStore(appDB, access.NewResolver(appDB), &fakeIDP{}, "https://app.test")

	res, err := store.CompleteSetup(ctxOf(tid), adminID, SetupInput{
		CompanyCode:    "CMP1",
		CompanyName:    "Company One",
		SiteCode:       "S1",
		SiteName:       "Site One",
		DepartmentCode: "ENG",
		DepartmentName: "Engineering",
	})
	if err != nil {
		t.Fatalf("CompleteSetup first call error = %v", err)
	}
	if res.CompanyID == uuid.Nil || res.SiteID == uuid.Nil || res.DepartmentID == nil || !res.AssetFormat.Configured {
		t.Fatalf("unexpected SetupResult = %+v", res)
	}

	_, err = store.CompleteSetup(ctxOf(tid), adminID, SetupInput{
		CompanyCode: "CMP2",
		CompanyName: "Company Two",
		SiteCode:    "S2",
		SiteName:    "Site Two",
	})
	if !errors.Is(err, ErrAlreadyOnboarded) {
		t.Fatalf("second CompleteSetup error = %v, want ErrAlreadyOnboarded", err)
	}
}

func TestCompleteSetupRejectsPartialTenant(t *testing.T) {
	tid := tenant.MustParse(uuid.NewString())
	slug := fmt.Sprintf("partial-t-%d", time.Now().UnixNano())
	if err := asOwner(context.Background(), tid, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), `INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $2)`, tid.String(), slug); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), `INSERT INTO public.companies (code, name, is_active) VALUES ('PRE', 'Pre-existing', true)`)
		return err
	}); err != nil {
		t.Fatalf("seed partial tenant: %v", err)
	}
	t.Cleanup(func() { _ = deleteTenant(context.Background(), tid) })

	adminID := createAdminUser(t, tid, "partial-admin@example.test")
	store := NewStore(appDB, access.NewResolver(appDB), &fakeIDP{}, "https://app.test")

	_, err := store.CompleteSetup(ctxOf(tid), adminID, SetupInput{
		CompanyCode: "CMP1",
		CompanyName: "Company One",
		SiteCode:    "S1",
		SiteName:    "Site One",
	})
	if !errors.Is(err, ErrAlreadyOnboarded) {
		t.Fatalf("CompleteSetup on partial tenant error = %v, want ErrAlreadyOnboarded", err)
	}
}

func TestInviteUserFlowCompensationAndAntiEscalation(t *testing.T) {
	adminID := createAdminUser(t, tenantA, "invite-admin@example.test")
	viewerRole := builtinRoleID(t, tenantA, "viewer")
	adminRole := builtinRoleID(t, tenantA, "tenant_admin")
	fake := &fakeIDP{}
	store := NewStore(appDB, access.NewResolver(appDB), fake, "https://app.test")

	// 1. Happy path invite.
	inv, err := store.InviteUser(ctxOf(tenantA), adminID, InviteInput{
		Email:       "newuser@example.test",
		DisplayName: "New User",
		RoleID:      viewerRole,
		Scope:       authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	if err != nil {
		t.Fatalf("InviteUser error = %v", err)
	}
	if inv.Status != statusPending || inv.InvitedUserID == nil {
		t.Fatalf("unexpected invitation = %+v", inv)
	}
	if fake.lastRedirectURI != "https://app.test/auth/callback" {
		t.Errorf("RedirectURI = %q, want https://app.test/auth/callback", fake.lastRedirectURI)
	}

	// 2. Duplicate pending invitation returns ErrAlreadyInvited.
	_, err = store.InviteUser(ctxOf(tenantA), adminID, InviteInput{
		Email:  "newuser@example.test",
		RoleID: viewerRole,
		Scope:  authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	if !errors.Is(err, ErrAlreadyInvited) {
		t.Fatalf("duplicate invite error = %v, want ErrAlreadyInvited", err)
	}

	// 3. Anti-escalation: user without role.manage gets ErrForbidden.
	userMgrOnlyRole := createCustomRoleWithPerms(t, tenantA, "User Manager Only "+uuid.NewString()[:8], authz.UserManage)
	userMgrOnly := createUserWithRole(t, tenantA, "umgr@example.test", userMgrOnlyRole)
	_, err = store.InviteUser(ctxOf(tenantA), userMgrOnly, InviteInput{
		Email:  "blocked1@example.test",
		RoleID: viewerRole,
		Scope:  authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("invite without role.manage error = %v, want ErrForbidden", err)
	}

	// 4. Anti-escalation: non-admin with user.manage+role.manage cannot invite tenant_admin.
	narrowMgrRole := createCustomRoleWithPerms(t, tenantA, "Narrow Mgr "+uuid.NewString()[:8], authz.UserManage, authz.RoleManage)
	narrowMgr := createUserWithRole(t, tenantA, "nmgr@example.test", narrowMgrRole)
	_, err = store.InviteUser(ctxOf(tenantA), narrowMgr, InviteInput{
		Email:  "escalate@example.test",
		RoleID: adminRole,
		Scope:  authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	var escErr *access.EscalationError
	if !errors.As(err, &escErr) {
		t.Fatalf("escalation invite error = %v, want *access.EscalationError", err)
	}

	// 5. Phase 3 DB failure triggers compensating DeleteUser in Keycloak.
	existingSub := "dup-sub-" + uuid.NewString()
	ownerExec(t, tenantA, `
		INSERT INTO public.users (idp_issuer, idp_subject, email)
		VALUES ($1, $2, 'other-existing@example.test')`, testIssuer, existingSub)
	fake.nextSubject = existingSub
	_, err = store.InviteUser(ctxOf(tenantA), adminID, InviteInput{
		Email:  "comp-test@example.test",
		RoleID: viewerRole,
		Scope:  authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	if !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("Phase 3 users_idp_key error = %v, want ErrEmailTaken", err)
	}
	if !slices.Contains(fake.deleted(), existingSub) {
		t.Errorf("expected compensating DeleteUser(%q), got deleted = %v", existingSub, fake.deleted())
	}

	// 6. Expired invitation is auto-expired on re-invite.
	ownerExec(t, tenantA, `
		UPDATE public.onboarding_invitations SET expires_at = now() - interval '1 hour' WHERE id = $1`, inv.ID)
	reinvited, err := store.InviteUser(ctxOf(tenantA), adminID, InviteInput{
		Email:       "newuser@example.test",
		DisplayName: "New User Reinvited",
		RoleID:      viewerRole,
		Scope:       authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	if err != nil {
		t.Fatalf("re-invite after expiration error = %v", err)
	}
	if reinvited.ID == inv.ID || reinvited.Status != statusPending {
		t.Errorf("unexpected reinvited record = %+v", reinvited)
	}
}

func TestRevokeInvitationAuthzAndCleanup(t *testing.T) {
	adminID := createAdminUser(t, tenantA, "revoke-admin@example.test")
	viewerRole := builtinRoleID(t, tenantA, "viewer")
	adminRole := builtinRoleID(t, tenantA, "tenant_admin")
	fake := &fakeIDP{}
	store := NewStore(appDB, access.NewResolver(appDB), fake, "https://app.test")

	subToRevoke := "revoke-sub-" + uuid.NewString()
	fake.nextSubject = subToRevoke
	inv, err := store.InviteUser(ctxOf(tenantA), adminID, InviteInput{
		Email:       "torevoke@example.test",
		DisplayName: "To Revoke",
		RoleID:      adminRole,
		Scope:       authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	if err != nil {
		t.Fatalf("InviteUser error = %v", err)
	}

	// 1. Actor without role.manage gets ErrForbidden.
	noRoleMgrRole := createCustomRoleWithPerms(t, tenantA, "NoRoleMgr "+uuid.NewString()[:8], authz.UserManage)
	noRoleMgr := createUserWithRole(t, tenantA, "norm@example.test", noRoleMgrRole)
	if _, err := store.RevokeInvitation(ctxOf(tenantA), noRoleMgr, inv.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("revoke without role.manage = %v, want ErrForbidden", err)
	}

	// 2. Non-admin with user.manage+role.manage cannot revoke a tenant_admin invitation.
	narrowMgrRole := createCustomRoleWithPerms(t, tenantA, "RevokeNarrow "+uuid.NewString()[:8], authz.UserManage, authz.RoleManage)
	narrowMgr := createUserWithRole(t, tenantA, "rnarrow@example.test", narrowMgrRole)
	var escErr *access.EscalationError
	if _, err := store.RevokeInvitation(ctxOf(tenantA), narrowMgr, inv.ID); !errors.As(err, &escErr) {
		t.Fatalf("revoke tenant_admin by narrow manager = %v, want *access.EscalationError", err)
	}

	// 3. Authorized admin revokes: removes role assignment, disables user, deletes IdP user.
	revoked, err := store.RevokeInvitation(ctxOf(tenantA), adminID, inv.ID)
	if err != nil {
		t.Fatalf("RevokeInvitation error = %v", err)
	}
	if revoked.Status != statusRevoked || revoked.RevokedAt == nil {
		t.Errorf("revoked = %+v", revoked)
	}
	var assignCount int
	var userStatus string
	if err := asOwner(context.Background(), tenantA, func(tx pgx.Tx) error {
		if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM public.user_role_assignments WHERE user_id = $1`, *inv.InvitedUserID).Scan(&assignCount); err != nil {
			return err
		}
		return tx.QueryRow(context.Background(), `SELECT status FROM public.users WHERE id = $1`, *inv.InvitedUserID).Scan(&userStatus)
	}); err != nil {
		t.Fatalf("verify cleanup: %v", err)
	}
	if assignCount != 0 {
		t.Errorf("user_role_assignments count = %d, want 0", assignCount)
	}
	if userStatus != "disabled" {
		t.Errorf("user status = %q, want disabled", userStatus)
	}
	if !slices.Contains(fake.deleted(), subToRevoke) {
		t.Errorf("expected DeleteUser(%q) after revoke, got %v", subToRevoke, fake.deleted())
	}

	// 4. First login marks invitation accepted and blocks revocation.
	loginSub := "login-sub-" + uuid.NewString()
	fake.nextSubject = loginSub
	inv2, err := store.InviteUser(ctxOf(tenantA), adminID, InviteInput{
		Email:       "accepted@example.test",
		DisplayName: "Accepted User",
		RoleID:      viewerRole,
		Scope:       authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	if err != nil {
		t.Fatalf("InviteUser(2) error = %v", err)
	}
	userStore := users.NewStore(appDB, false)
	if _, err := userStore.Resolve(ctxOf(tenantA), auth.Identity{
		Issuer:  testIssuer,
		Subject: loginSub,
		Tenant:  tenantA,
		Email:   "accepted@example.test",
		Name:    "Accepted User",
	}); err != nil {
		t.Fatalf("users.Resolve error = %v", err)
	}
	if _, err := store.RevokeInvitation(ctxOf(tenantA), adminID, inv2.ID); !errors.Is(err, ErrNotPending) {
		t.Fatalf("revoke after login error = %v, want ErrNotPending", err)
	}
}

func TestExpiredInvitationBlocksLoginAndRemainsRevocable(t *testing.T) {
	adminID := createAdminUser(t, tenantA, "exp-admin@example.test")
	viewerRole := builtinRoleID(t, tenantA, "viewer")
	fake := &fakeIDP{}
	store := NewStore(appDB, access.NewResolver(appDB), fake, "https://app.test")

	expSub := "exp-sub-" + uuid.NewString()
	fake.nextSubject = expSub
	inv, err := store.InviteUser(ctxOf(tenantA), adminID, InviteInput{
		Email:       "expired-login@example.test",
		DisplayName: "Expired Invite",
		RoleID:      viewerRole,
		Scope:       authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	if err != nil {
		t.Fatalf("InviteUser error = %v", err)
	}

	ownerExec(t, tenantA, `
		UPDATE public.onboarding_invitations
		   SET expires_at = now() - interval '1 hour'
		 WHERE id = $1`, inv.ID)

	// Expired pending invitation must be refused at login without updating last_login_at or status.
	userStore := users.NewStore(appDB, false)
	if _, err := userStore.Resolve(ctxOf(tenantA), auth.Identity{
		Issuer:  testIssuer,
		Subject: expSub,
		Tenant:  tenantA,
		Email:   "expired-login@example.test",
		Name:    "Expired Invite",
	}); !errors.Is(err, auth.ErrUserInactive) {
		t.Fatalf("Resolve on expired invitation = %v, want auth.ErrUserInactive", err)
	}

	var invStatus string
	var lastLogin *time.Time
	if err := asOwner(context.Background(), tenantA, func(tx pgx.Tx) error {
		if err := tx.QueryRow(context.Background(),
			`SELECT status FROM public.onboarding_invitations WHERE id = $1`, inv.ID,
		).Scan(&invStatus); err != nil {
			return err
		}
		return tx.QueryRow(context.Background(),
			`SELECT last_login_at FROM public.users WHERE id = $1`, *inv.InvitedUserID,
		).Scan(&lastLogin)
	}); err != nil {
		t.Fatalf("verify expired state: %v", err)
	}
	if invStatus != statusPending {
		t.Errorf("invitation status = %q, want %q", invStatus, statusPending)
	}
	if lastLogin != nil {
		t.Errorf("last_login_at = %v, want nil", lastLogin)
	}

	// An expired pending invitation that was never accepted must still be revocable.
	revoked, err := store.RevokeInvitation(ctxOf(tenantA), adminID, inv.ID)
	if err != nil {
		t.Fatalf("RevokeInvitation on expired pending invitation = %v", err)
	}
	if revoked.Status != statusRevoked {
		t.Errorf("revoked status = %q, want %q", revoked.Status, statusRevoked)
	}
	if !slices.Contains(fake.deleted(), expSub) {
		t.Errorf("expected DeleteUser(%q) after revoking expired invitation, got %v", expSub, fake.deleted())
	}
}

func TestCrossTenantIsolation(t *testing.T) {
	adminA := createAdminUser(t, tenantA, "iso-a@example.test")
	adminB := createAdminUser(t, tenantB, "iso-b@example.test")
	viewerA := builtinRoleID(t, tenantA, "viewer")
	store := NewStore(appDB, access.NewResolver(appDB), &fakeIDP{}, "https://app.test")

	invA, err := store.InviteUser(ctxOf(tenantA), adminA, InviteInput{
		Email:  "isolated-a@example.test",
		RoleID: viewerA,
		Scope:  authz.Scope{Type: authz.ScopeTenant, DepartmentMode: authz.DeptAll},
	})
	if err != nil {
		t.Fatalf("InviteUser(A) error = %v", err)
	}

	listB, err := store.ListInvitations(ctxOf(tenantB))
	if err != nil {
		t.Fatalf("ListInvitations(B) error = %v", err)
	}
	for _, item := range listB {
		if item.ID == invA.ID {
			t.Fatalf("tenant B saw tenant A's invitation %s", invA.ID)
		}
	}

	if _, err := store.RevokeInvitation(ctxOf(tenantB), adminB, invA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("tenant B revoking tenant A's invitation = %v, want ErrNotFound", err)
	}
}
