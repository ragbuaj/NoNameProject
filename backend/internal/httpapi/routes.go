package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/auth"
	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
)

// rule says who may call a route (layer 2). It is a required argument of
// every /api route; the zero value refuses everyone. What the caller may
// reach inside the route (layer 3) is authz.Can / authz.Filter.
type rule struct {
	perm       authz.Permission
	tenantWide bool
	// self: any signed-in user, for data about themselves only.
	self bool
	// also: other permissions that open the route just as well.
	also []authz.Permission
}

// held: the caller has perm somewhere; the handler narrows to that scope.
func held(perm authz.Permission) rule { return rule{perm: perm} }

// tenantWide: perm over the whole tenant, for tenant-level data.
func tenantWide(perm authz.Permission) rule { return rule{perm: perm, tenantWide: true} }

// heldAny: any one of the permissions, held somewhere. For tenant-level
// reference data that several jobs need to read.
func heldAny(perm authz.Permission, also ...authz.Permission) rule {
	return rule{perm: perm, also: also}
}

func self() rule { return rule{self: true} }

func (r rule) allows(g authz.Grants) bool {
	switch {
	case r.self:
		return true
	case r.perm == "":
		return false
	case r.tenantWide:
		return g.HasTenantWide(r.perm, authz.DataScopeAll)
	default:
		return g.Has(r.perm) || slices.ContainsFunc(r.also, g.Has)
	}
}

type registered struct {
	pattern string
	rule    rule
}

// routes is the only way an /api route is registered, so none goes without a
// rule (TestRoutesAreRegisteredWithARule, TestEveryRouteDeniesWithoutGrants).
type routes struct {
	mux    *http.ServeMux
	access Access
	log    *slog.Logger
	list   []registered
}

// actorHandler is a handler that knows the signed-in user.
type actorHandler func(w http.ResponseWriter, r *http.Request, actor uuid.UUID)

// plain adapts a handler that does not need the actor.
func plain(h http.HandlerFunc) actorHandler {
	return func(w http.ResponseWriter, r *http.Request, _ uuid.UUID) { h(w, r) }
}

// handle registers pattern behind rt. The request context handed to next
// carries the caller's grants for authz.Can and authz.Filter.
func (rs *routes) handle(pattern string, rt rule, next actorHandler) {
	rs.list = append(rs.list, registered{pattern, rt})
	rs.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		p, ok := auth.PrincipalFrom(r.Context())
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		ctx := r.Context()
		// A route about the caller's own account needs no grants.
		if !rt.self {
			g, err := rs.access.Grants(ctx, p.User.ID)
			if err != nil {
				rs.fail(w, r, err)
				return
			}
			if !rt.allows(g) {
				writeErr(w, http.StatusForbidden, "forbidden")
				return
			}
			ctx = authz.WithGrants(ctx, g)
		}
		next(w, r.WithContext(ctx), p.User.ID)
	})
}

func (rs *routes) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		writeErr(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	rs.log.ErrorContext(r.Context(), "load grants failed",
		slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
	writeErr(w, http.StatusInternalServerError, "internal")
}
