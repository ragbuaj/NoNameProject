package organization

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
)

// Where organization data sits for authorization (docs/authz.md). None of it
// is department data except a department itself, so department-filtered
// grants reach no company or site.
var (
	CompanyData    = authz.DataType{Companies: []string{"id"}, ReadableFromSite: true}
	SiteData       = authz.DataType{Companies: []string{"company_id"}, Sites: []string{"id"}}
	DepartmentData = authz.DataType{Companies: []string{"company_id"}, Department: "id", ReadableFromSite: true}
)

// CompanyRecord is the whole company, for managing it or anything at company
// level (root sites, moves, departments): only tenant and company grants
// without a department filter reach it.
func CompanyRecord(id uuid.UUID) authz.Record {
	return authz.Record{CompanyIDs: []uuid.UUID{id}}
}

// Record places a site for authorization.
func (s Site) Record() authz.Record {
	return authz.Record{CompanyIDs: []uuid.UUID{s.CompanyID}, SiteIDs: []uuid.UUID{s.ID}}
}

// where renders scope into a WHERE condition after the given arguments.
func where(scope authz.Scoped, args ...any) (string, []any) {
	cond := scope.SQL(func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	})
	return cond, args
}
