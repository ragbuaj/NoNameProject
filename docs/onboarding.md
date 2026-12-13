# Onboarding tenant dan undangan pengguna

Acuan: [spec §4.1](spec/asset-management.md#41-fondasi), [ADR-0001](adr/0001-hybrid-multi-tenant.md), [ADR-0006](adr/0006-identity-keycloak.md), [ADR-0015](adr/0015-role-dan-hak-akses.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md).

Onboarding menyiapkan fondasi tenant baru secara atomik: perusahaan pertama, site akar pertama, departemen awal (opsional), 7 role bawaan, katalog konfigurasi default (format kode aset, kondisi aset `BAIK` / `RUSAK_RINGAN` / `RUSAK_BERAT`, dan kode kerusakan awal), admin pertama dengan role **Admin Tenant**, serta alur undangan pengguna lewat email yang membuat akun di Keycloak.

---

## 1. Onboarding atomik (platform & aplikasi)

### A. Provisioning tenant baru lewat CLI (`cmd/migrate onboard`)

Membuat baris di `public.tenants` adalah operasi platform (`app_runtime` hanya punya `SELECT` di `public.tenants`). Perintah `onboard` berjalan dalam **satu transaksi PostgreSQL** sebagai pemilik tabel:

```bash
cd backend && go run ./cmd/migrate onboard \
  --slug pt-maju \
  --name "PT Maju Jaya" \
  --company-code PTMJ \
  --company-name "PT Maju Jaya" \
  --site-code HQ \
  --site-name "Kantor Pusat" \
  --dept-code OPS \
  --dept-name "Operasional" \
  --admin-issuer http://localhost:8180/realms/nonameproject \
  --admin-subject <keycloak-user-sub> \
  --admin-email admin@ptmaju.co.id \
  --admin-name "Admin Pertama"
```

Di dalam transaksi yang sama:
1. `SET LOCAL app.tenant_id` ke UUID tenant baru.
2. `INSERT INTO public.tenants` → trigger `tenants_create_builtin_roles` (migrasi `00004`) membuat 7 role bawaan beserta `role_permissions`, dan trigger `tenants_create_default_conditions` (migrasi `00009`) membuat 3 kondisi standar (`BAIK`, `RUSAK_RINGAN`, `RUSAK_BERAT`).
3. `tenantconfig.SeedDefaultsTx` menyiapkan `asset_code_formats` default (`{SITE}-{KATEGORI}-{NO}`, 4 digit) dan katalog `failure_codes` awal (gejala → penyebab → tindakan).
4. Membuat perusahaan pertama (`public.companies`), site akar pertama (`public.sites`, closure table `site_paths` diisi trigger), dan departemen awal opsional (`public.departments`).
5. Jika `--admin-issuer` dan `--admin-subject` diisi, membuat baris `public.users` dan memberikan role `Admin Tenant` pada cakupan `TENANT` (`department_mode = 'ALL'`) lewat `db.GrantTenantAdminTx`.
6. Menulis event `tenant.onboarded` ke `public.audit_log` (tanpa data sensitif/PII).

### B. Setup fondasi lewat HTTP API (`POST /api/v1/onboarding/setup`)

Untuk tenant yang sudah diprovisioning (misalnya di development atau sesudah admin pertama login), Admin Tenant menyelesaikan langkah 1 dan 2 melalui wizard **Onboarding tenant** (`/pengaturan/onboarding`). Endpoint `POST /api/v1/onboarding/setup` menjalankan pembuatan perusahaan, site akar, departemen opsional, penyimpanan format kode aset + seeding katalog default (`tenantconfig.SeedDefaultsTx`), dan pencatatan audit `tenant.onboarded` dalam satu transaksi `db.InTx`.

---

## 2. Undangan pengguna & integrasi Keycloak

Tabel: `public.onboarding_invitations` (migrasi `00015_onboarding_invitations.sql`), dengan `enable_tenant_rls()`, `FORCE ROW LEVEL SECURITY`, policy `RESTRICTIVE`, FK komposit ke `roles`/`companies`/`sites`/`departments`/`users`, indeks unik parsial per `(tenant_id, email)` untuk status `pending`, dan grant eksplisit ke `app_runtime`.

Alur `POST /api/v1/invitations`:
1. **Pra-cek (transaksi baca `db.InTx`)**: memastikan pemanggil punya `user.manage` dan `role.manage` se-tenant, memeriksa aturan izin sensitif, aturan khusus role `Admin Tenant`, dan anti-eskalasi lewat `access.CheckAssignmentTx` (`authz.Grants.CanGrant`), serta menolak duplikasi email `pending`.
2. **Provisioning Keycloak (di luar transaksi DB)**: `idp.KeycloakAdmin.CreateUser` memanggil Keycloak Admin REST API memakai OAuth2 `client_credentials`, membuat user dengan atribut `tenant_id` tenant pemanggil dan `requiredActions: ["UPDATE_PASSWORD"]`, lalu memicu email atur kata sandi. Jika kredensial Keycloak Admin belum diset, API mengembalikan `503 identity_admin_unconfigured` secara jelas.
3. **Commit atomik (`db.InTx`)**: mengambil `public.lock_tenant_authz`, memverifikasi ulang grant pemanggil, membuat baris `public.users`, menugaskan role awal di `public.user_role_assignments` lewat `access.CreateAssignmentTx`, menyimpan baris `public.onboarding_invitations`, mencatat audit `user.invited` (hanya ID dan tipe cakupan, tanpa alamat email), lalu menginvalidasi cache grant tenant.

Mencabut undangan (`POST /api/v1/invitations/{id}/revoke`) mengubah status `pending` menjadi `revoked`, menonaktifkan akun `public.users` jika belum pernah login (`last_login_at IS NULL`), dan mencatat audit `invitation.revoked`.

### Konfigurasi Keycloak Admin

Variabel lingkungan opsional (didokumentasikan di `.env.example`):

| Variabel | Keterangan |
|---|---|
| `KEYCLOAK_ADMIN_URL` | Base URL server Keycloak (default: diturunkan dari `OIDC_ISSUER_URL`; wajib HTTPS di luar development) |
| `KEYCLOAK_ADMIN_REALM` | Nama realm (default: diparsing dari `OIDC_ISSUER_URL`) |
| `KEYCLOAK_ADMIN_CLIENT_ID` | Client ID service account yang punya peran `manage-users` di realm |
| `KEYCLOAK_ADMIN_CLIENT_SECRET` | Client secret (atau `KEYCLOAK_ADMIN_CLIENT_SECRET_FILE`; memakai `config.Secret`, tidak pernah tercetak di log) |

---

## 3. API (`/api/v1`)

| Method | Path | Izin route | Keterangan |
|---|---|---|---|
| `GET` | `/api/v1/onboarding/status` | `tenant.settings.manage` (se-tenant) | Ringkasan kesiapan tenant, jumlah master awal, format kode aset, dan status konfigurasi Keycloak Admin |
| `POST` | `/api/v1/onboarding/setup` | `tenant.settings.manage` (se-tenant) | Setup atomik perusahaan, site pertama, departemen opsional, format kode aset, dan katalog default |
| `GET` | `/api/v1/invitations` | `user.manage` (se-tenant) | Daftar undangan pengguna tenant |
| `POST` | `/api/v1/invitations` | `user.manage` (se-tenant) + cek `role.manage` & `CanGrant` | Buat akun di Keycloak, baris `users`, penugasan role awal, dan catatan undangan |
| `POST` | `/api/v1/invitations/{id}/revoke` | `user.manage` (se-tenant) | Cabut undangan yang masih `pending` |

---

## 4. Layar web

Menu **Onboarding tenant** (`/pengaturan/onboarding`, section **Master & Pengaturan**) menampilkan wizard 3 langkah berbasis `Stepper`:
1. **Perusahaan & Site**: form perusahaan, site akar pertama, dan departemen awal opsional.
2. **Format Kode & Kondisi**: pola format kode aset, lebar digit nomor urut, pratinjau langsung, dan ringkasan katalog default.
3. **Undang Pengguna**: daftar undangan dengan status badge, dialog undang pengguna dengan pemilihan role dan cakupan (`TENANT` / `COMPANY` / `SITE` + filter departemen), serta dialog konfirmasi pencabutan undangan.
