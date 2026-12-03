// Package authz holds the permission model of ADR-0015/0016/0017 as plain
// Go: the permission catalog, the grants a user holds, and the rules that
// decide what those grants cover. It does not touch the database; the
// grants are loaded by internal/db/access.
//
// Can (one record) and Filter (a list query) in scope.go are the only way to
// ask what a user may reach; see docs/authz.md.
package authz

import "slices"

// Permission is a catalog code, "resource.action".
type Permission string

// The catalog. It must match the rows seeded by
// migrations/00004_access_control.sql (TestCatalogMatchesDatabase).
// Renaming a code means migrating every tenant's role_permissions.
const (
	AssetRead            Permission = "asset.read"
	AssetCostRead        Permission = "asset.cost.read"
	AssetManage          Permission = "asset.manage"
	AssetTransferRequest Permission = "asset.transfer.request"
	AssetDisposalRequest Permission = "asset.disposal.request"
	DamageReportCreate   Permission = "damage_report.create"
	WORead               Permission = "wo.read"
	WOCreate             Permission = "wo.create"
	WOExecute            Permission = "wo.execute"
	StockMove            Permission = "stock.move"
	StockAdjust          Permission = "stock.adjust"
	StockAdjustRequest   Permission = "stock.adjust.request"
	StocktakeManage      Permission = "stocktake.manage"
	StocktakeCount       Permission = "stocktake.count"
	PMManage             Permission = "pm.manage"
	OrgRead              Permission = "org.read"
	OrgManage            Permission = "org.manage"
	MasterdataManage     Permission = "masterdata.manage"
	LocationManage       Permission = "location.manage"
	UserManage           Permission = "user.manage"
	RoleManage           Permission = "role.manage"
	ApprovalRuleManage   Permission = "approval_rule.manage"
	TenantSettingsManage Permission = "tenant.settings.manage"
)

// PermissionInfo describes one catalog entry.
type PermissionInfo struct {
	Code Permission
	// HasDataScope: the permission may be limited to the user's own
	// records (DataScopeOwn).
	HasDataScope bool
	// Sensitive: only allowed in assignments covering the whole tenant
	// (scope TENANT, every department).
	Sensitive bool
	// Group and Label are Indonesian UI text for the role editor.
	Group string
	Label string
}

// Catalog lists every permission in display order.
var Catalog = []PermissionInfo{
	{AssetRead, true, false, "Aset", "Lihat aset & riwayat"},
	{AssetCostRead, false, false, "Aset", "Lihat nilai/biaya aset"},
	{AssetManage, false, false, "Aset", "Tambah/ubah aset"},
	{AssetTransferRequest, true, false, "Aset", "Ajukan mutasi"},
	{AssetDisposalRequest, true, false, "Aset", "Ajukan penghapusan"},
	{DamageReportCreate, false, false, "Work Order", "Lapor kerusakan"},
	{WORead, true, false, "Work Order", "Lihat WO"},
	{WOCreate, false, false, "Work Order", "Buat & rencanakan WO"},
	{WOExecute, true, false, "Work Order", "Kerjakan WO (isi aktual)"},
	{StockMove, false, false, "Stok", "Stok masuk/keluar/transfer"},
	{StockAdjust, false, false, "Stok", "Penyesuaian stok"},
	{StockAdjustRequest, false, false, "Stok", "Ajukan penyesuaian stok"},
	{StocktakeManage, false, false, "Opname", "Buat sesi & rekonsiliasi opname"},
	{StocktakeCount, false, false, "Opname", "Scan opname"},
	{PMManage, false, false, "Perawatan", "Jadwal PM & template"},
	{OrgRead, false, false, "Master data", "Lihat organisasi"},
	{OrgManage, false, false, "Master data", "Kelola perusahaan, site, departemen"},
	{MasterdataManage, false, false, "Master data", "Kelola master data lain"},
	{LocationManage, false, false, "Master data", "Kelola lokasi"},
	{UserManage, false, true, "Administrasi", "Kelola pengguna"},
	{RoleManage, false, true, "Administrasi", "Kelola role & penugasan"},
	{ApprovalRuleManage, false, true, "Administrasi", "Kelola aturan approval"},
	{TenantSettingsManage, false, true, "Administrasi", "Pengaturan tenant"},
}

// Lookup returns the catalog entry of p.
func Lookup(p Permission) (PermissionInfo, bool) {
	i := slices.IndexFunc(Catalog, func(info PermissionInfo) bool { return info.Code == p })
	if i < 0 {
		return PermissionInfo{}, false
	}
	return Catalog[i], true
}

// DataScope limits a permission to every record in scope (ALL) or only the
// user's own records (OWN): assigned WO, own report, custody asset, own
// request (ADR-0016).
type DataScope string

const (
	DataScopeAll DataScope = "ALL"
	DataScopeOwn DataScope = "OWN"
)

// Valid reports whether d is a known data scope.
func (d DataScope) Valid() bool { return d == DataScopeAll || d == DataScopeOwn }

// Covers reports whether holding d is at least as wide as want.
func (d DataScope) Covers(want DataScope) bool {
	return d == DataScopeAll || (d == DataScopeOwn && want == DataScopeOwn)
}

// Built-in role keys (roles.builtin_key).
const (
	BuiltinTenantAdmin    = "tenant_admin"
	BuiltinSiteManager    = "site_manager"
	BuiltinSupervisor     = "supervisor"
	BuiltinTechnician     = "technician"
	BuiltinWarehouseClerk = "warehouse_clerk"
	BuiltinStocktakeClerk = "stocktake_clerk"
	BuiltinViewer         = "viewer"
)
