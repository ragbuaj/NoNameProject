package onboarding

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/db"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/access"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/audit"
	"github.com/ragbuaj/NoNameProject/backend/internal/db/tenantconfig"
)

// OnboardTenantResult holds the IDs created by OnboardTenant.
type OnboardTenantResult struct {
	TenantID     uuid.UUID
	TenantSlug   string
	CompanyID    uuid.UUID
	SiteID       uuid.UUID
	DepartmentID *uuid.UUID
	AdminUserID  *uuid.UUID
}

// OnboardTenant creates a brand-new tenant together with its initial company,
// root site, optional department, built-in roles (via DB trigger), default
// tenant configuration catalog (asset code format, default conditions, starter
// failure codes), and first Admin Tenant user in a SINGLE atomic transaction.
//
// It connects as the table owner (DB_MIGRATE_USER) because creating rows in
// public.tenants is a platform operation not granted to app_runtime.
func OnboardTenant(ctx context.Context, ownerURL string, in OnboardTenantInput) (OnboardTenantResult, error) {
	in = in.Normalize()
	if errs := in.Validate(); len(errs) > 0 {
		return OnboardTenantResult{}, &ValidationError{Fields: errs}
	}

	tenantID := in.TenantID
	if tenantID == uuid.Nil {
		tenantID = uuid.New()
	}

	conn, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		return OnboardTenantResult{}, fmt.Errorf("onboarding: connect: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()

	var res OnboardTenantResult
	err = pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_catalog.set_config('app.tenant_id', $1, true)", tenantID.String()); err != nil {
			return err
		}

		// 1. Create tenant. Triggers automatically seed the 7 built-in roles
		//    (00004_access_control.sql) and default asset conditions (00009_tenant_config.sql).
		if _, err := tx.Exec(ctx,
			`INSERT INTO public.tenants (id, slug, name) VALUES ($1, $2, $3)`,
			tenantID, in.Slug, in.Name); err != nil {
			return err
		}

		// 2. Seed asset code format, default conditions (idempotent), and starter failure codes.
		if err := tenantconfig.SeedDefaultsTx(ctx, tx, in.Setup.AssetFormat); err != nil {
			return err
		}

		// 3. Create initial company, root site, and optional department.
		var companyID, siteID uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO public.companies (code, name, is_active)
			VALUES ($1, $2, true)
			RETURNING id`, in.Setup.CompanyCode, in.Setup.CompanyName).Scan(&companyID); err != nil {
			return err
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO public.sites (company_id, parent_site_id, code, name, is_active)
			VALUES ($1, NULL, $2, $3, true)
			RETURNING id`, companyID, in.Setup.SiteCode, in.Setup.SiteName).Scan(&siteID); err != nil {
			return err
		}

		var deptID *uuid.UUID
		if in.Setup.DepartmentCode != "" && in.Setup.DepartmentName != "" {
			var id uuid.UUID
			if err := tx.QueryRow(ctx, `
				INSERT INTO public.departments (company_id, code, name, is_active)
				VALUES ($1, $2, $3, true)
				RETURNING id`, companyID, in.Setup.DepartmentCode, in.Setup.DepartmentName).Scan(&id); err != nil {
				return err
			}
			deptID = &id
		}

		// 4. Create first admin user (if specified) and grant Admin Tenant role in the same tx.
		var adminUserID *uuid.UUID
		if in.AdminIssuer != "" && in.AdminSubject != "" {
			var uid uuid.UUID
			if err := tx.QueryRow(ctx, `
				INSERT INTO public.users (idp_issuer, idp_subject, email, display_name)
				VALUES ($1, $2, $3, $4)
				RETURNING id`,
				in.AdminIssuer, in.AdminSubject, nullableStr(in.AdminEmail), nullableStr(in.AdminName)).Scan(&uid); err != nil {
				return err
			}
			if err := db.GrantTenantAdminTx(ctx, tx, tenantID, uid); err != nil {
				return err
			}
			adminUserID = &uid
		}

		// 5. Append-only audit event (zero PII/sensitive keys).
		auditData := map[string]any{
			"slug":         in.Slug,
			"company_id":   companyID.String(),
			"company_code": in.Setup.CompanyCode,
			"site_id":      siteID.String(),
			"site_code":    in.Setup.SiteCode,
			"bootstrap":    true,
		}
		if deptID != nil {
			auditData["department_id"] = deptID.String()
			auditData["department_code"] = in.Setup.DepartmentCode
		}
		if adminUserID != nil {
			auditData["admin_user_id"] = adminUserID.String()
		}
		if err := audit.Record(ctx, tx, audit.Entry{
			Actor:      uuid.Nil,
			Action:     "tenant.onboarded",
			EntityType: "tenant",
			EntityID:   tenantID,
			Data:       auditData,
		}); err != nil {
			return err
		}

		res = OnboardTenantResult{
			TenantID:     tenantID,
			TenantSlug:   in.Slug,
			CompanyID:    companyID,
			SiteID:       siteID,
			DepartmentID: deptID,
			AdminUserID:  adminUserID,
		}
		return nil
	})
	if err != nil {
		return OnboardTenantResult{}, mapPGError(err, "onboard tenant")
	}
	return res, nil
}

func nullableStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func mapPGError(err error, op string) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch {
		case pg.ConstraintName == "tenants_slug_key":
			return ErrSlugTaken
		case pg.ConstraintName == "companies_code_key",
			pg.ConstraintName == "sites_code_key",
			pg.ConstraintName == "departments_code_key":
			return ErrCodeTaken
		case pg.ConstraintName == "onboarding_invitations_pending_email_key":
			return ErrAlreadyInvited
		case pg.ConstraintName == "users_idp_key":
			return ErrEmailTaken
		case pg.ConstraintName == "tenant_needs_admin":
			return access.ErrLastAdmin
		case pg.ConstraintName == "sensitive_needs_tenant_scope":
			return access.ErrSensitiveScope
		case pg.ConstraintName == "ura_assignment_key":
			return access.ErrDuplicate
		case pg.ConstraintName == "ura_user_fk":
			return &ValidationError{Fields: FieldErrors{"user_id": "not_found"}}
		case pg.ConstraintName == "ura_role_fk",
			pg.ConstraintName == "onboarding_invitations_role_fk":
			return &ValidationError{Fields: FieldErrors{"role_id": "not_found"}}
		case pg.ConstraintName == "ura_company_fk",
			pg.ConstraintName == "ura_site_fk",
			pg.ConstraintName == "onboarding_invitations_company_fk",
			pg.ConstraintName == "onboarding_invitations_site_fk":
			return &ValidationError{Fields: FieldErrors{"scope_id": "not_found"}}
		case pg.ConstraintName == "ura_department_fk",
			pg.ConstraintName == "onboarding_invitations_department_fk":
			return &ValidationError{Fields: FieldErrors{"department_id": "not_found"}}
		case pg.Code == "55P03" || pg.Code == "40P01":
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
	}
	return fmt.Errorf("onboarding: %s: %w", op, err)
}
