// Package users keeps the application account behind each Keycloak login
// (table users). It lives under internal/db so its SQL sits next to the only
// database path, db.InTx.
package users

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/db"
)

// loginBumpInterval: last_login_at is rewritten at most this often, so
// ordinary API calls stay read-only.
const (
	loginBumpInterval = 5 * time.Minute
	lockTimeout       = "5s"
)

// Store resolves tokens to users. It implements auth.Resolver.
type Store struct {
	db *db.DB
	// autoCreate creates the account on first login. Until invitations
	// exist (#4) this is how development gets users; production keeps it
	// off, so only pre-created accounts can sign in.
	autoCreate bool
}

// NewStore returns a Store. See Store.autoCreate.
func NewStore(database *db.DB, autoCreate bool) *Store {
	return &Store{db: database, autoCreate: autoCreate}
}

// Resolve finds the user for id in the tenant carried by ctx (set by the
// auth middleware from the same token) and records the login.
//
// Errors: auth.ErrUnknownTenant (no such tenant), auth.ErrTenantInactive,
// auth.ErrTenantMismatch (this login already belongs to another tenant),
// auth.ErrUserInactive (disabled, or not created and autoCreate is off).
func (s *Store) Resolve(ctx context.Context, id auth.Identity) (auth.User, error) {
	email := truncate(id.Email, 320)
	name := truncate(id.Name, 200)

	var u auth.User
	err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('lock_timeout', $1, true)`, lockTimeout); err != nil {
			return fmt.Errorf("users: lock timeout: %w", err)
		}
		row, err := lookup(ctx, tx, id)
		if err != nil {
			return err
		}
		if row.tenantStatus != "active" {
			return auth.ErrTenantInactive
		}

		if !row.hasUser {
			if !s.autoCreate {
				// Deliberately the same answer whether the login has no
				// account at all or belongs to another tenant (invisible
				// under RLS): both mean "not invited here".
				return fmt.Errorf("%w: no account in this tenant", auth.ErrUserInactive)
			}
			if u, err = create(ctx, tx, id, email, name); err != nil {
				return err
			}
			return nil
		}

		if row.status != "active" {
			return fmt.Errorf("%w: account is %s", auth.ErrUserInactive, row.status)
		}
		if err := touch(ctx, tx, row, email, name); err != nil {
			return err
		}
		u = row.user
		if email != "" {
			u.Email = email
		}
		if name != "" {
			u.DisplayName = name
		}
		return nil
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "40P01") {
			return auth.User{}, fmt.Errorf("users: resolve: %w: %w", auth.ErrUnavailable, err)
		}
		return auth.User{}, err
	}
	return u, nil
}

type loginRow struct {
	tenantStatus string
	hasUser      bool
	user         auth.User
	status       string
	lastLogin    *time.Time
	dbNow        time.Time
}

// lookup reads the tenant and the user in one round trip. RLS shows only
// the tenant in ctx, so "no row" means the token names a tenant that does
// not exist.
func lookup(ctx context.Context, tx db.Tx, id auth.Identity) (loginRow, error) {
	var r loginRow
	var userID *uuid.UUID
	var email, name, status *string
	err := tx.QueryRow(ctx, `
		SELECT t.status, u.id, u.employee_id, u.email, u.display_name, u.status, u.last_login_at, now()
		  FROM public.tenants t
		  LEFT JOIN public.users u
		         ON u.tenant_id = t.id AND u.idp_issuer = $1 AND u.idp_subject = $2
		 WHERE t.id = public.current_tenant_id()`,
		id.Issuer, id.Subject,
	).Scan(&r.tenantStatus, &userID, &r.user.EmployeeID, &email, &name, &status, &r.lastLogin, &r.dbNow)
	if errors.Is(err, db.ErrNoRows) {
		return r, auth.ErrUnknownTenant
	}
	if err != nil {
		return r, fmt.Errorf("users: lookup: %w", err)
	}
	if userID != nil {
		r.hasUser = true
		r.user.ID = *userID
		r.user.Email, r.user.DisplayName, r.status = deref(email), deref(name), deref(status)
	}
	return r, nil
}

// touch writes only what changed: the profile copy when the token's email
// or name differs (and the token has them), last_login_at when it is older
// than loginBumpInterval. updated_at moves only with the profile.
//
// On first login (last_login_at IS NULL), any pending onboarding invitation
// is locked and accepted BEFORE updating public.users so lock order matches
// onboarding.RevokeInvitation (onboarding_invitations -> users). Expired
// pending invitations are refused.
func touch(ctx context.Context, tx db.Tx, r loginRow, email, name string) error {
	if r.lastLogin == nil {
		var invID uuid.UUID
		var expired bool
		err := tx.QueryRow(ctx, `
			SELECT id, expires_at <= now()
			  FROM public.onboarding_invitations
			 WHERE invited_user_id = $1 AND status = 'pending'
			 ORDER BY created_at DESC
			 LIMIT 1
			   FOR UPDATE`, r.user.ID,
		).Scan(&invID, &expired)
		if err != nil && !errors.Is(err, db.ErrNoRows) {
			return fmt.Errorf("users: check invitation: %w", err)
		}
		if err == nil {
			if expired {
				return fmt.Errorf("%w: invitation expired", auth.ErrUserInactive)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.onboarding_invitations
				   SET status = 'accepted', accepted_at = now(), updated_at = now()
				 WHERE id = $1`, invID); err != nil {
				return fmt.Errorf("users: accept invitation: %w", err)
			}
		}
	}
	if (email != "" && email != r.user.Email) || (name != "" && name != r.user.DisplayName) {
		if _, err := tx.Exec(ctx, `
			UPDATE public.users
			   SET email = COALESCE($2, email), display_name = COALESCE($3, display_name), updated_at = now()
			 WHERE id = $1 AND status = 'active'`,
			r.user.ID, nullable(email), nullable(name),
		); err != nil {
			return fmt.Errorf("users: update profile: %w", err)
		}
	}
	if r.lastLogin == nil || r.dbNow.Sub(*r.lastLogin) >= loginBumpInterval {
		tag, err := tx.Exec(ctx, `
			UPDATE public.users
			   SET last_login_at = now()
			 WHERE id = $1 AND status = 'active'`, r.user.ID)
		if err != nil {
			return fmt.Errorf("users: record login: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("%w: account is no longer active", auth.ErrUserInactive)
		}
	}
	return nil
}

// create inserts the account. The (issuer, subject) key is unique across
// tenants and uniqueness checks ignore RLS, so if another tenant already
// owns this login nothing is inserted, the row stays invisible, and the
// caller gets ErrTenantMismatch. A concurrent first login in the same
// tenant is visible to the re-read (InTx runs READ COMMITTED, so each
// statement sees rows committed before it).
func create(ctx context.Context, tx db.Tx, id auth.Identity, email, name string) (auth.User, error) {
	var newID uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO public.users (idp_issuer, idp_subject, email, display_name, last_login_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (idp_issuer, idp_subject) DO NOTHING
		RETURNING id`,
		id.Issuer, id.Subject, nullable(email), nullable(name),
	).Scan(&newID)
	if err == nil {
		return auth.User{ID: newID, Email: email, DisplayName: name}, nil
	}
	if !errors.Is(err, db.ErrNoRows) {
		return auth.User{}, fmt.Errorf("users: create: %w", err)
	}

	row, err := lookup(ctx, tx, id)
	if err != nil {
		return auth.User{}, err
	}
	if !row.hasUser {
		return auth.User{}, auth.ErrTenantMismatch
	}
	if row.status != "active" {
		return auth.User{}, fmt.Errorf("%w: account is %s", auth.ErrUserInactive, row.status)
	}
	return row.user, nil
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// truncate drops control characters (PostgreSQL rejects NUL in text, and a
// user can put anything in their Keycloak name) and cuts s to at most n
// characters without splitting a UTF-8 rune, matching the column CHECKs.
func truncate(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
