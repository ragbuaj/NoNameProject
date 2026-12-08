# Login dan verifikasi token (Keycloak)

Keputusan arsitekturnya ada di [ADR-0006](adr/0006-identity-keycloak.md). Keycloak hanya mengurus login. Role dan izin per site disimpan di database aplikasi dan dicek per request (issue #9 dan #10), bukan dibekukan di token.

## Alurnya

```
Browser ──(Authorization Code + PKCE)──► Keycloak ──► access token (5 menit)
Browser ──Authorization: Bearer <token>──► backend /api/...
backend: verifikasi token ─► tenant.WithID(ctx, tenant dari token) ─► users.Resolve (db.InTx, RLS)
```

1. **Web** (`web/src/auth/`) login lewat `oidc-client-ts`. Token disimpan **di memori saja**, tidak di `localStorage` atau `sessionStorage`. Kalau halaman di-reload, aplikasi mencoba login diam-diam lewat cookie sesi Keycloak (iframe `prompt=none` ke `/auth/silent-callback`). Kalau sesi Keycloak sudah habis, tombol **Masuk** muncul. Access token diperbarui otomatis dengan refresh token, dan realm memutar refresh token setiap kali dipakai.
2. **Backend** (`backend/internal/auth/`) menolak request ke `/api/...` tanpa token yang valid (401). Semua path di bawah `/api/` lewat middleware ini, termasuk path yang belum ada, jadi endpoint baru otomatis tertutup.
3. Yang dicek dari token: tanda tangan RS256 terhadap JWKS realm (di-cache, diambil ulang paling sering 30 detik sekali saat ada `kid` baru), `iss`, `aud` berisi `OIDC_AUDIENCE`, `exp`/`nbf`, `typ` = `Bearer` (ID token dan refresh token ditolak), `azp` ada di `OIDC_ALLOWED_CLIENTS`, `sub` tidak kosong, dan klaim `tenant_id` berisi UUID yang valid.
4. Tenant dari token dimasukkan ke context lewat `withVerifiedTenant` (`internal/auth/tenantctx.go`). Hanya file itu yang boleh memanggil `tenant.WithID` di kode produksi (dijaga `forbidigo`).
5. `users.Store.Resolve` (`internal/db/users/`) berjalan di `db.InTx` dengan tenant tadi:

| Kondisi | Hasil |
|---|---|
| Tenant di token tidak ada di database | 401 |
| Login ini sudah terdaftar di tenant lain (klaim `tenant_id` diganti) | 401 |
| Tenant `suspended` | 403 |
| User `disabled`, atau belum punya akun dan `AUTH_AUTO_CREATE_USERS=false` | 403 |
| Selain itu | lanjut; `auth.PrincipalFrom(ctx)` berisi user |

Respons tidak pernah menyebut alasannya. Alasannya hanya ditulis ke log, tanpa isi token.

## Tabel `users`

Migrasi `00002_users.sql`. Satu baris per akun login, dengan RLS `enable_tenant_rls` seperti tabel tenant lain.

- `(idp_issuer, idp_subject)` unik **di seluruh tenant**. Satu akun Keycloak hanya milik satu tenant. Kalau admin memindahkan `tenant_id` user di Keycloak, user itu ditolak (bukan dibuatkan akun kedua di tenant baru).
- `employee_id` boleh kosong. Foreign key ke tabel pegawai ditambahkan di #7.
- `email` dan `display_name` disalin dari token hanya untuk tampilan. Email baru disimpan kalau token membawa `email_verified=true`, dan di realm email hanya bisa diubah admin. Meski begitu, **jangan pernah mencocokkan akun lewat email**. Undangan (#4) harus mencocokkan lewat token undangan.
- Aplikasi hanya boleh `INSERT` kolom login/profil dan `UPDATE` kolom `email`, `display_name`, `status`, `last_login_at`, `updated_at`. Tidak boleh `DELETE`: user dinonaktifkan, tidak dihapus.
- `last_login_at` hanya ditulis kalau sudah lebih dari 5 menit, dan `updated_at` hanya berubah kalau profilnya berubah. Request biasa tetap read-only.
- Tabel ini hanya boleh punya dua policy tenant, tanpa policy scope site/departemen. Lookup login berjalan sebelum ada konteks user (dijaga `TestUsersHasOnlyTenantPolicies`).
- `idp_issuer` menyimpan URL issuer persis. Kalau alamat Keycloak berganti, akun lama harus dipindahkan lewat migrasi data (`UPDATE users SET idp_issuer = ...`). Kalau tidak, semua user dianggap login baru.

**Akun dibuat otomatis saat login pertama** hanya kalau `AUTH_AUTO_CREATE_USERS=true`, dan itu hanya diizinkan di development. Di staging/produksi, akun dibuat lewat undangan (#4).

## Realm Keycloak untuk development

File `keycloak/realm-nonameproject-dev.json` di-import otomatis oleh docker compose (`start-dev --import-realm`).

| Isi | Keterangan |
|---|---|
| Realm `nonameproject` | registrasi mandiri mati, brute-force protection aktif, access token 5 menit, refresh token sekali pakai |
| Atribut user `tenant_id` | dideklarasikan di user profile, wajib UUID, hanya bisa dilihat dan diubah admin realm |
| Client `nonameproject-web` | publik, Authorization Code + PKCE S256, redirect URI exact (`/auth/callback`, `/auth/silent-callback`), tanpa implicit flow dan password grant |
| Client `nonameproject-dev-cli` | **hanya dev/CI**: password grant untuk smoke test dari terminal. Backend menolaknya kalau `APP_ENV` bukan development |
| Mapper | audience `nonameproject-api` dan klaim `tenant_id` di access token |
| User demo | `alice` / `dev-password-alice` (tenant `demo-a`), `bob` / `dev-password-bob` (tenant `demo-b`) |

Tenant demo dibuat oleh `go run ./cmd/migrate seed-dev` (sudah termasuk di `make up` dan `scripts/dev.ps1`). Perintah ini menolak jalan di luar development.

Password demo ada di git, jadi **realm ini tidak boleh di-import ke staging atau produksi**. Realm produksi dibuat terpisah dengan redirect URI https sendiri, tanpa `nonameproject-dev-cli`.

Coba manual:

```bash
TOKEN=$(curl -s http://localhost:8180/realms/nonameproject/protocol/openid-connect/token \
  -d grant_type=password -d client_id=nonameproject-dev-cli \
  -d username=alice -d password=dev-password-alice | jq -r .access_token)
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/v1/me
```

### Tema login kustom (`soft-swiss`)

Halaman login Keycloak memakai tema kustom Soft Swiss Rounded di `keycloak/themes/soft-swiss/login/` (turunan `keycloak.v2`, mendukung bahasa `id` dan `en`) agar tampilannya serasi dengan aplikasi web tanpa mengubah alur OIDC Authorization Code + PKCE. Di development, `docker-compose.yml` me-mount direktori tema tersebut secara read-only ke `/opt/keycloak/themes/soft-swiss` dan `keycloak/realm-nonameproject-dev.json` mengaktifkannya lewat `"loginTheme": "soft-swiss"` dengan default locale `id`. Kalau realm sudah pernah di-import sebelumnya, import ulang realm atau ubah Login theme ke `soft-swiss` dari Admin Console Keycloak.

### Import ulang setelah mengubah realm

Keycloak hanya meng-import realm yang belum ada. Setelah mengubah file realm, hapus realm lama lalu start ulang:

```bash
docker compose down
docker volume rm nonameproject_keycloak-data
docker compose up -d --wait
```

## Aturan untuk admin Keycloak

Semua tenant ada di satu realm, jadi siapa pun yang punya `manage-users` di realm ini bisa mengubah `tenant_id` user tenant lain. Role itu hanya untuk operator platform, tidak pernah untuk admin tenant. Identity provider (SSO kantor) yang ditambahkan nanti tidak boleh punya mapper yang menulis `tenant_id`.

## Setting

| Variabel | Default | Keterangan |
|---|---|---|
| `OIDC_ISSUER_URL` | (wajib) | URL realm, persis sama dengan klaim `iss` (alamat yang dilihat browser) |
| `OIDC_AUDIENCE` | `nonameproject-api` | harus ada di klaim `aud` |
| `OIDC_JWKS_URL` | `<issuer>/protocol/openid-connect/certs` | isi kalau backend menjangkau Keycloak lewat alamat lain |
| `OIDC_ALLOWED_CLIENTS` | `nonameproject-web` | daftar `azp` yang diterima, dipisah koma |
| `AUTH_AUTO_CREATE_USERS` | `false` | hanya boleh `true` di development |
| `VITE_OIDC_AUTHORITY` (web) | `http://localhost:8180/realms/nonameproject` | |
| `VITE_OIDC_CLIENT_ID` (web) | `nonameproject-web` | |

Di luar development, `OIDC_ISSUER_URL` dan `OIDC_JWKS_URL` wajib https. Web dan Keycloak harus berada di site yang sama (misalnya `app.example.com` dan `id.example.com`) supaya login diam-diam setelah reload tidak diblokir aturan cookie pihak ketiga.

`APP_ENV` wajib diisi dan tidak punya default. Deploy yang lupa mengisinya gagal start, bukan diam-diam berjalan sebagai development (yang menerima `nonameproject-dev-cli` dan membuat akun otomatis).

## Belum dicakup (issue berikutnya)

- **Rate limit** untuk `/api/` (per IP sebelum auth, per user sesudahnya), di backend atau reverse proxy.
- **Content-Security-Policy** ketat di server/proxy produksi. Token di memori baru aman kalau tidak ada XSS.
- **Undangan pengguna** (#4) dan **role/izin per site** (#9, #10).
