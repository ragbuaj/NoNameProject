package onboarding

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
	"github.com/ragbuaj/NoNameProject/backend/internal/idp"
	"github.com/ragbuaj/NoNameProject/backend/internal/tenant"
)

const (
	lockTimeout   = "5s"
	invitationTTL = 7 * 24 * time.Hour
	statusPending = "pending"
	statusRevoked = "revoked"
	statusExpired = "expired"
)

// Status summarizes the tenant's onboarding readiness.
type Status struct {
	TenantID                uuid.UUID
	TenantSlug              string
	TenantName              string
	CompanyCount            int
	SiteCount               int
	DepartmentCount         int
	UserCount               int
	InvitationCount         int
	ConditionCount          int
	FailureCodeCount        int
	Completed               bool
	AssetCodeFormat         tenantconfig.FormatConfig
	KeycloakAdminConfigured bool
}

// SetupResult reports the records created during atomic initial tenant setup.
type SetupResult struct {
	CompanyID    uuid.UUID
	CompanyCode  string
	CompanyName  string
	SiteID       uuid.UUID
	SiteCode     string
	SiteName     string
	DepartmentID *uuid.UUID
	AssetFormat  tenantconfig.FormatConfig
}

// Invitation represents one user invitation record.
type Invitation struct {
	ID             uuid.UUID
	Email          string
	DisplayName    string
	RoleID         uuid.UUID
	RoleName       string
	RoleBuiltinKey string
	Scope          authz.Scope
	InvitedUserID  *uuid.UUID
	Status         string
	InvitedBy      uuid.UUID
	InvitedByName  string
	ExpiresAt      time.Time
	AcceptedAt     *time.Time
	RevokedAt      *time.Time
	CreatedAt      time.Time
}

// Store handles runtime tenant onboarding setup and user invitations through db.InTx.
type Store struct {
	db         *db.DB
	resolver   *access.Resolver
	idpAdmin   idp.IdentityAdmin
	webBaseURL string
}

// NewStore creates an onboarding Store.
func NewStore(database *db.DB, resolver *access.Resolver, idpAdmin idp.IdentityAdmin, webBaseURL string) *Store {
	return &Store{
		db:         database,
		resolver:   resolver,
		idpAdmin:   idpAdmin,
		webBaseURL: webBaseURL,
	}
}

func (s *Store) inTx(ctx context.Context, fn func(ctx context.Context, tx db.Tx) error) error {
	return s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return err
		}
		return fn(ctx, tx)
	})
}

// GetStatus returns the current tenant's onboarding progress and counts.
func (s *Store) GetStatus(ctx context.Context) (Status, error) {
	var st Status
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT id, slug, name FROM public.tenants WHERE id = public.current_tenant_id()`,
		).Scan(&st.TenantID, &st.TenantSlug, &st.TenantName); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT
				(SELECT count(*) FROM public.companies),
				(SELECT count(*) FROM public.sites),
				(SELECT count(*) FROM public.departments),
				(SELECT count(*) FROM public.users WHERE status = 'active'),
				(SELECT count(*) FROM public.onboarding_invitations),
				(SELECT count(*) FROM public.asset_conditions WHERE is_active),
				(SELECT count(*) FROM public.failure_codes WHERE is_active)`,
		).Scan(&st.CompanyCount, &st.SiteCount, &st.DepartmentCount, &st.UserCount, &st.InvitationCount, &st.ConditionCount, &st.FailureCodeCount); err != nil {
			return err
		}
		var width int16
		err := tx.QueryRow(ctx, `SELECT format, no_width, version FROM public.asset_code_formats`).
			Scan(&st.AssetCodeFormat.Format.Pattern, &width, &st.AssetCodeFormat.Version)
		if errors.Is(err, db.ErrNoRows) {
			st.AssetCodeFormat = tenantconfig.FormatConfig{Format: tenantconfig.DefaultAssetFormat()}
		} else if err != nil {
			return err
		} else {
			st.AssetCodeFormat.Format.NoWidth = int(width)
			st.AssetCodeFormat.Configured = true
		}
		st.Completed = st.CompanyCount > 0 && st.SiteCount > 0
		st.KeycloakAdminConfigured = s.idpAdmin != nil && s.idpAdmin.Configured()
		return nil
	})
	if err != nil {
		return Status{}, mapPGError(err, "get status")
	}
	return st, nil
}

// CompleteSetup atomically creates the tenant's first company, root site,
// optional department, seeds default asset code format / conditions / starter
// failure codes, and records an append-only audit event.
func (s *Store) CompleteSetup(ctx context.Context, actor uuid.UUID, in SetupInput) (SetupResult, error) {
	in = in.Normalize()
	if errs := in.Validate(); len(errs) > 0 {
		return SetupResult{}, &ValidationError{Fields: errs}
	}

	var tid tenant.ID
	var res SetupResult
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		tid, err = tenant.FromContext(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT public.lock_tenant_authz($1::uuid)`, tid.String()); err != nil {
			return err
		}
		g, err := access.LoadGrants(ctx, tx, actor)
		if err != nil {
			return err
		}
		if !g.HasTenantWide(authz.TenantSettingsManage, authz.DataScopeAll) ||
			!g.HasTenantWide(authz.OrgManage, authz.DataScopeAll) {
			return ErrForbidden
		}

		var companyCount, siteCount int
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM public.companies), (SELECT count(*) FROM public.sites)`,
		).Scan(&companyCount, &siteCount); err != nil {
			return err
		}
		if companyCount > 0 && siteCount > 0 {
			return ErrAlreadyOnboarded
		}

		// 1. Insert initial company.
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.companies (code, name, is_active)
			VALUES ($1, $2, true)
			RETURNING id`, in.CompanyCode, in.CompanyName).Scan(&res.CompanyID); err != nil {
			return err
		}
		res.CompanyCode = in.CompanyCode
		res.CompanyName = in.CompanyName

		// 2. Insert initial root site (triggers populate site_paths).
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.sites (company_id, parent_site_id, code, name, is_active)
			VALUES ($1, NULL, $2, $3, true)
			RETURNING id`, res.CompanyID, in.SiteCode, in.SiteName).Scan(&res.SiteID); err != nil {
			return err
		}
		res.SiteCode = in.SiteCode
		res.SiteName = in.SiteName

		// 3. Optional initial department.
		if in.DepartmentCode != "" && in.DepartmentName != "" {
			var deptID uuid.UUID
			if err := tx.QueryRow(ctx, `
				INSERT INTO public.departments (company_id, code, name, is_active)
				VALUES ($1, $2, $3, true)
				RETURNING id`, res.CompanyID, in.DepartmentCode, in.DepartmentName).Scan(&deptID); err != nil {
				return err
			}
			res.DepartmentID = &deptID
		}

		// 4. Seed asset code format, default conditions, and starter failure codes.
		if err := tenantconfig.SeedDefaultsTx(ctx, tx, in.AssetFormat); err != nil {
			return err
		}

		var width int16
		if err := tx.QueryRow(ctx, `SELECT format, no_width, version FROM public.asset_code_formats`).
			Scan(&res.AssetFormat.Format.Pattern, &width, &res.AssetFormat.Version); err != nil {
			return err
		}
		res.AssetFormat.Format.NoWidth = int(width)
		res.AssetFormat.Configured = true

		// 5. Append-only audit log entry (no PII/sensitive keys).
		auditData := map[string]any{
			"company_id":   res.CompanyID.String(),
			"company_code": res.CompanyCode,
			"site_id":      res.SiteID.String(),
			"site_code":    res.SiteCode,
			"format":       res.AssetFormat.Format.Pattern,
		}
		if res.DepartmentID != nil {
			auditData["department_id"] = res.DepartmentID.String()
			auditData["department_code"] = in.DepartmentCode
		}
		tenantUUID, _ := uuid.Parse(tid.String())
		return audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "tenant.onboarded",
			EntityType: "tenant",
			EntityID:   tenantUUID,
			Data:       auditData,
		})
	})
	if err != nil {
		if errors.Is(err, ErrForbidden) || errors.Is(err, ErrAlreadyOnboarded) {
			return SetupResult{}, err
		}
		return SetupResult{}, mapPGError(err, "complete setup")
	}
	s.resolver.InvalidateTenant(tid)
	return res, nil
}

const invitationSelect = `
SELECT i.id, i.email, i.display_name, i.role_id, r.name, coalesce(r.builtin_key, ''),
       i.scope_type, i.company_id, i.site_id, i.include_descendants,
       i.department_mode, i.department_id, i.invited_user_id,
       CASE WHEN i.status = 'pending' AND i.expires_at < now() THEN 'expired' ELSE i.status END,
       i.invited_by, coalesce(u.display_name, u.email, ''),
       i.expires_at, i.accepted_at, i.revoked_at, i.created_at
  FROM public.onboarding_invitations i
  JOIN public.roles r ON r.id = i.role_id
  JOIN public.users u ON u.id = i.invited_by`

func scanInvitation(row pgx.Row) (Invitation, error) {
	var (
		inv                 Invitation
		scopeType, deptMode string
		company, site, dept *uuid.UUID
	)
	err := row.Scan(
		&inv.ID, &inv.Email, &inv.DisplayName, &inv.RoleID, &inv.RoleName, &inv.RoleBuiltinKey,
		&scopeType, &company, &site, &inv.Scope.IncludeDescendants,
		&deptMode, &dept, &inv.InvitedUserID, &inv.Status,
		&inv.InvitedBy, &inv.InvitedByName,
		&inv.ExpiresAt, &inv.AcceptedAt, &inv.RevokedAt, &inv.CreatedAt,
	)
	inv.Scope.Type = authz.ScopeType(scopeType)
	inv.Scope.CompanyID = derefUUID(company)
	inv.Scope.SiteID = derefUUID(site)
	inv.Scope.DepartmentMode = authz.DepartmentMode(deptMode)
	inv.Scope.DepartmentID = derefUUID(dept)
	return inv, err
}

// ListInvitations returns all invitations for the current tenant, newest first.
func (s *Store) ListInvitations(ctx context.Context) ([]Invitation, error) {
	out := []Invitation{}
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, invitationSelect+` ORDER BY i.created_at DESC, i.id DESC`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invitation, error) {
			return scanInvitation(r)
		})
		return err
	})
	if err != nil {
		return nil, mapPGError(err, "list invitations")
	}
	return out, nil
}

// InviteUser provisions a new user in Keycloak and atomically creates their
// public.users row, initial role assignment, invitation record, and audit entry.
//
// Security: checks tenant-wide user.manage + role.manage and authz.Grants.CanGrant
// both before calling Keycloak and again under lock_tenant_authz before committing.
func (s *Store) InviteUser(ctx context.Context, actor uuid.UUID, in InviteInput) (Invitation, error) {
	in = in.Normalize()
	if errs := in.Validate(); len(errs) > 0 {
		return Invitation{}, &ValidationError{Fields: errs}
	}
	if s.idpAdmin == nil || !s.idpAdmin.Configured() {
		return Invitation{}, ErrIdentityNotConfigured
	}

	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Invitation{}, err
	}

	// Phase 1: pre-check permissions, anti-escalation, scope validity, and duplicates
	// before making any external call to Keycloak.
	var expiredSubjects []string
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT public.lock_tenant_authz($1::uuid)`, tid.String()); err != nil {
			return err
		}
		g, err := access.LoadGrants(ctx, tx, actor)
		if err != nil {
			return err
		}
		if !g.HasTenantWide(authz.UserManage, authz.DataScopeAll) ||
			!g.HasTenantWide(authz.RoleManage, authz.DataScopeAll) {
			return ErrForbidden
		}
		if _, err := access.CheckAssignmentTx(ctx, tx, g, in.RoleID, in.Scope); err != nil {
			return err
		}
		// Auto-expire stale pending invitations so expired addresses can be re-invited.
		expRows, err := tx.Query(ctx, `
			UPDATE public.onboarding_invitations
			   SET status = $1, updated_at = now()
			 WHERE email = $2 AND status = 'pending' AND expires_at <= now()
			RETURNING invited_user_id, idp_subject`,
			statusExpired, in.Email)
		if err != nil {
			return err
		}
		type expiredRow struct {
			userID  *uuid.UUID
			subject *string
		}
		expired, err := pgx.CollectRows(expRows, func(r pgx.CollectableRow) (expiredRow, error) {
			var er expiredRow
			err := r.Scan(&er.userID, &er.subject)
			return er, err
		})
		if err != nil {
			return err
		}
		for _, er := range expired {
			if er.userID == nil {
				continue
			}
			var loggedIn bool
			if err := tx.QueryRow(ctx, `
				SELECT last_login_at IS NOT NULL FROM public.users WHERE id = $1`, *er.userID,
			).Scan(&loggedIn); err != nil && !errors.Is(err, db.ErrNoRows) {
				return err
			}
			if loggedIn {
				continue
			}
			if _, err := tx.Exec(ctx, `DELETE FROM public.user_role_assignments WHERE user_id = $1`, *er.userID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.users
				   SET status = 'disabled', updated_at = now()
				 WHERE id = $1 AND last_login_at IS NULL`, *er.userID); err != nil {
				return err
			}
			if er.subject != nil && *er.subject != "" {
				expiredSubjects = append(expiredSubjects, *er.subject)
			}
		}
		var dup bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM public.onboarding_invitations
				 WHERE email = $1 AND status = 'pending'
			)`, in.Email).Scan(&dup); err != nil {
			return err
		}
		if dup {
			return ErrAlreadyInvited
		}
		var existingUser bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM public.users
				 WHERE lower(email) = $1 AND status = 'active'
			)`, in.Email).Scan(&existingUser); err != nil {
			return err
		}
		if existingUser {
			return ErrEmailTaken
		}
		return nil
	})
	if err != nil {
		return Invitation{}, translateAccessOrPGError(err, "precheck invite")
	}
	for _, sub := range expiredSubjects {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		if delErr := s.idpAdmin.DeleteUser(cleanupCtx, sub); delErr != nil {
			slog.WarnContext(ctx, "onboarding: failed to delete expired idp user before re-invite",
				slog.String("subject", sub), slog.Any("error", delErr))
		}
		cancel()
	}

	// Phase 2: provision account in Keycloak outside any DB transaction.
	redirectURI := ""
	if base := strings.TrimRight(strings.TrimSpace(s.webBaseURL), "/"); base != "" {
		redirectURI = base + "/auth/callback"
	}
	created, err := s.idpAdmin.CreateUser(ctx, idp.CreateUserInput{
		TenantID:    tid,
		Email:       in.Email,
		DisplayName: in.DisplayName,
		RedirectURI: redirectURI,
	})
	if err != nil {
		switch {
		case errors.Is(err, idp.ErrNotConfigured):
			return Invitation{}, ErrIdentityNotConfigured
		case errors.Is(err, idp.ErrEmailAlreadyExists):
			return Invitation{}, ErrEmailTaken
		default:
			return Invitation{}, fmt.Errorf("%w: %w", ErrIdentityUnavailable, err)
		}
	}

	// Phase 3: atomic DB write under lock_tenant_authz.
	var inv Invitation
	err = s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT public.lock_tenant_authz($1::uuid)`, tid.String()); err != nil {
			return err
		}
		g, err := access.LoadGrants(ctx, tx, actor)
		if err != nil {
			return err
		}
		if !g.HasTenantWide(authz.UserManage, authz.DataScopeAll) ||
			!g.HasTenantWide(authz.RoleManage, authz.DataScopeAll) {
			return ErrForbidden
		}

		var userID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.users (idp_issuer, idp_subject, email, display_name)
			VALUES ($1, $2, $3, $4)
			RETURNING id`,
			created.Issuer, created.Subject, in.Email, nullableStr(in.DisplayName)).Scan(&userID); err != nil {
			return err
		}

		assignment, err := access.CreateAssignmentTx(ctx, tx, actor, userID, in.RoleID, g, in.Scope)
		if err != nil {
			return err
		}

		expiresAt := time.Now().UTC().Add(invitationTTL)
		var invID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.onboarding_invitations (
				email, display_name, role_id, scope_type, company_id, site_id,
				include_descendants, department_mode, department_id,
				invited_user_id, idp_subject, status, invited_by, expires_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			RETURNING id`,
			in.Email, in.DisplayName, in.RoleID,
			string(assignment.Scope.Type), nullUUID(assignment.Scope.CompanyID), nullUUID(assignment.Scope.SiteID),
			assignment.Scope.IncludeDescendants, string(assignment.Scope.DepartmentMode), nullUUID(assignment.Scope.DepartmentID),
			userID, created.Subject, statusPending, actor, expiresAt,
		).Scan(&invID); err != nil {
			return err
		}

		// Audit log: record IDs and scope only — never email or PII.
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "user.invited",
			EntityType: "invitation",
			EntityID:   invID,
			Data: map[string]any{
				"user_id":       userID.String(),
				"role_id":       in.RoleID.String(),
				"assignment_id": assignment.ID.String(),
				"scope_type":    string(assignment.Scope.Type),
			},
		}); err != nil {
			return err
		}

		inv, err = scanInvitation(tx.QueryRow(ctx, invitationSelect+` WHERE i.id = $1`, invID))
		return err
	})
	if err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if delErr := s.idpAdmin.DeleteUser(cleanupCtx, created.Subject); delErr != nil {
			slog.WarnContext(ctx, "onboarding: failed to delete orphan idp user after db failure",
				slog.String("subject", created.Subject), slog.Any("error", delErr))
		}
		return Invitation{}, translateAccessOrPGError(err, "invite user")
	}
	s.resolver.InvalidateTenant(tid)
	return inv, nil
}

// RevokeInvitation revokes a pending invitation, removes pre-created role
// assignments, disables the pre-created user account if they have never signed
// in, and best-effort deletes the unaccepted Keycloak account after commit.
func (s *Store) RevokeInvitation(ctx context.Context, actor, id uuid.UUID) (Invitation, error) {
	var tid tenant.ID
	var inv Invitation
	var idpSubject string
	err := s.inTx(ctx, func(ctx context.Context, tx db.Tx) error {
		var err error
		tid, err = tenant.FromContext(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT public.lock_tenant_authz($1::uuid)`, tid.String()); err != nil {
			return err
		}
		g, err := access.LoadGrants(ctx, tx, actor)
		if err != nil {
			return err
		}
		if !g.HasTenantWide(authz.UserManage, authz.DataScopeAll) ||
			!g.HasTenantWide(authz.RoleManage, authz.DataScopeAll) {
			return ErrForbidden
		}

		var (
			curStatus           string
			roleID              uuid.UUID
			scopeType, deptMode string
			company, site, dept *uuid.UUID
			includeDesc         bool
			invitedUserID       *uuid.UUID
			subject             *string
		)
		err = tx.QueryRow(ctx, `
			SELECT status, role_id, scope_type, company_id, site_id,
			       include_descendants, department_mode, department_id,
			       invited_user_id, idp_subject
			  FROM public.onboarding_invitations
			 WHERE id = $1
			   FOR UPDATE`, id,
		).Scan(&curStatus, &roleID, &scopeType, &company, &site,
			&includeDesc, &deptMode, &dept, &invitedUserID, &subject)
		if errors.Is(err, db.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if curStatus != statusPending {
			return ErrNotPending
		}

		invScope := authz.Scope{
			Type:               authz.ScopeType(scopeType),
			CompanyID:          derefUUID(company),
			SiteID:             derefUUID(site),
			IncludeDescendants: includeDesc,
			DepartmentMode:     authz.DepartmentMode(deptMode),
			DepartmentID:       derefUUID(dept),
		}
		if _, err := access.CheckAssignmentTx(ctx, tx, g, roleID, invScope); err != nil {
			return err
		}

		if invitedUserID != nil {
			var lastLogin *time.Time
			if err := tx.QueryRow(ctx, `
				SELECT last_login_at FROM public.users WHERE id = $1 FOR UPDATE`, *invitedUserID,
			).Scan(&lastLogin); err != nil && !errors.Is(err, db.ErrNoRows) {
				return err
			}
			if lastLogin != nil {
				return ErrNotPending
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE public.onboarding_invitations
			   SET status = $1, revoked_at = now(), revoked_by = $2, updated_at = now()
			 WHERE id = $3`, statusRevoked, actor, id); err != nil {
			return err
		}

		// Remove pre-created role assignments and disable the unaccepted user.
		if invitedUserID != nil {
			if _, err := tx.Exec(ctx, `
				DELETE FROM public.user_role_assignments WHERE user_id = $1`, *invitedUserID); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `
				UPDATE public.users
				   SET status = 'disabled', updated_at = now()
				 WHERE id = $1 AND last_login_at IS NULL`, *invitedUserID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrNotPending
			}
		}
		if subject != nil {
			idpSubject = *subject
		}

		auditData := map[string]any{"status": statusRevoked}
		if invitedUserID != nil {
			auditData["user_id"] = invitedUserID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      actor,
			Action:     "invitation.revoked",
			EntityType: "invitation",
			EntityID:   id,
			Data:       auditData,
		}); err != nil {
			return err
		}

		inv, err = scanInvitation(tx.QueryRow(ctx, invitationSelect+` WHERE i.id = $1`, id))
		return err
	})
	if err != nil {
		return Invitation{}, translateAccessOrPGError(err, "revoke invitation")
	}
	s.resolver.InvalidateTenant(tid)
	if s.idpAdmin != nil && s.idpAdmin.Configured() && idpSubject != "" {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if delErr := s.idpAdmin.DeleteUser(cleanupCtx, idpSubject); delErr != nil {
			slog.WarnContext(ctx, "onboarding: failed to delete revoked idp user",
				slog.String("subject", idpSubject), slog.Any("error", delErr))
		}
	}
	return inv, nil
}

func translateAccessOrPGError(err error, op string) error {
	switch {
	case errors.Is(err, ErrForbidden),
		errors.Is(err, ErrNotFound),
		errors.Is(err, ErrAlreadyInvited),
		errors.Is(err, ErrEmailTaken),
		errors.Is(err, ErrAlreadyOnboarded),
		errors.Is(err, ErrNotPending),
		errors.Is(err, access.ErrEscalation),
		errors.Is(err, access.ErrSensitiveScope),
		errors.Is(err, access.ErrInvalid),
		errors.Is(err, access.ErrLastAdmin),
		errors.Is(err, access.ErrDuplicate):
		return err
	}
	return mapPGError(err, op)
}

func derefUUID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

func nullUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
