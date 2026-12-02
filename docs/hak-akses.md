# Role dan hak akses

Keputusan arsitekturnya ada di [ADR-0015](adr/0015-role-dan-hak-akses.md), [ADR-0016](adr/0016-scope-data-organisasi-departemen.md), dan [ADR-0017](adr/0017-model-izin-dan-site-bertingkat.md). Spesifikasinya di [spec §3.9 dan §8](spec/asset-management.md#39-role-dan-hak-akses).

Singkatnya: **role = kumpulan permission**, dan role selalu diberikan ke pengguna **dengan cakupan**. Contoh: Andi = Supervisor @ Jakarta + Viewer @ Surabaya.

## Tabel

Migrasi `00004_access_control.sql`.

| Tabel | Isi | Catatan |
|---|---|---|
| `permissions` | katalog sistem (`code`, `has_data_scope`, `is_sensitive`) | **global**, bukan per tenant. App hanya boleh `SELECT`. Cerminnya di `backend/internal/authz/catalog.go`, dicek sama oleh `TestCatalogMatchesDatabase` |
| `roles` | role per tenant | `builtin_key` terisi untuk 7 role bawaan, `NULL` untuk custom role. Nama unik per tenant tanpa beda huruf besar/kecil |
| `role_permissions` | permission sebuah role + `data_scope` `ALL`/`OWN` | `OWN` hanya untuk permission yang `has_data_scope` |
| `user_role_assignments` | role → pengguna + cakupan | lihat di bawah |

Kolom cakupan penugasan (spec menyebutnya `scope_type` + `scope_id`):

| `scope_type` | `company_id` | `site_id` | `include_descendants` |
|---|---|---|---|
| `TENANT` | kosong | kosong | selalu `false` |
| `COMPANY` | perusahaan | kosong | selalu `false` |
| `SITE` | perusahaan milik site (diisi server) | site | boleh `true` = beserta semua site bawahan, termasuk yang ditambah nanti |

`department_mode`: `ALL` (semua departemen), `FIXED` + `department_id` (satu departemen milik perusahaan cakupan, dijaga FK komposit), atau `FOLLOW_EMPLOYEE` (default, ikut departemen pegawai yang tertaut ke akun). `FOLLOW_EMPLOYEE` baru disimpan dan divalidasi bentuknya; penerapannya di #10, memakai pegawai di [pegawai.md](pegawai.md). Akun tanpa pegawai harus dianggap **tidak punya departemen** (tolak), bukan semua departemen.

Penugasan tidak bisa di-`UPDATE`: ubah = hapus + buat baru, jadi setiap perubahan lewat aturan yang sama.

## Role bawaan

Dibuat otomatis untuk setiap tenant (trigger `tenants_create_builtin_roles`, plus backfill di migrasi untuk tenant lama). Isinya mengikuti tabel spec §3.9, dibuktikan `TestBuiltinRolesMatchSpec`.

| Role | `builtin_key` |
|---|---|
| Admin Tenant | `tenant_admin` |
| Manajer Site | `site_manager` |
| Supervisor | `supervisor` |
| Teknisi (`wo.read` dan `wo.execute` = `OWN`) | `technician` |
| Petugas Gudang | `warehouse_clerk` |
| Petugas Opname | `stocktake_clerk` |
| Viewer | `viewer` |

Role bawaan **terkunci**: trigger `roles_guard_builtin` dan `role_permissions_guard` menolak ubah/hapus kecuali pemanggilnya pemilik tabel (migrasi). Login app (`app_runtime`) tidak pernah pemilik tabel, jadi app tidak bisa membukanya. Untuk menyesuaikan, **duplikat** jadi custom role.

Membuat tenant sekarang juga membuat role bawaannya, jadi `INSERT` ke `tenants` harus berjalan dengan `app.tenant_id` = id tenant baru (sama seperti yang sudah diminta policy `tenants`).

## Aturan (spec §3.9)

Semua tulis lewat `internal/db/access.Store`. Setiap transaksi tulis dimulai dengan `lock_tenant_authz(tenant)` (advisory lock per tenant, hanya `READ COMMITTED`), lalu memuat ulang hak si pelaku dari database (bukan cache). Urutan lock: lock authz dulu, baru lock pohon site.

| Aturan | Penjaga di Go | Penjaga di database | Hasil API | Bukti test |
|---|---|---|---|---|
| Hanya pemegang `role.manage` untuk seluruh tenant | `Store.write` + guard handler | — | `403 forbidden` | `TestOnlyRoleManagersWrite`, `TestAccessRoutesNeedTenantWideRoleManage` |
| Permission sensitif hanya dengan cakupan seluruh tenant (`TENANT` + semua departemen) | `checkAssignment`, `checkSensitiveForRole` | trigger `ura_guard_insert`, `role_permissions_guard` (`sensitive_needs_tenant_scope`) | `422 sensitive_scope` | `TestSensitivePermissionsOnlyTenantWide` |
| Tidak bisa memberi (atau mencabut) permission yang tidak dimiliki | `authz.Grants.CanGrant` / `CanGrantInRole` | — | `403 escalation` + daftar permission | `TestCannotGrantWhatYouDoNotHold`, `TestCanGrant` |
| Minimal satu Admin Tenant aktif | cek setelah hapus penugasan | constraint trigger tertunda `ura_check_admin_left` dan `users_check_admin_left` (juga saat user dinonaktifkan) | `409 last_admin` | `TestAtLeastOneActiveAdmin` |
| Role yang masih dipakai tidak bisa dihapus | hitung penugasan | FK `ura_role_fk` (RESTRICT) | `409 in_use` | `TestRoleInUseCannotBeDeleted` |
| Role bawaan terkunci | `lockRole` | trigger (`roles_builtin_locked`) | `409 builtin_locked` | `TestBuiltinRolesAreLocked` |

Cara cek "punya permission yang diberikan" (`CanGrant`): **satu** penugasan si pelaku harus mencakup target di tiga sisi sekaligus. Potongan dari penugasan berbeda tidak dijumlahkan.

- Organisasi: `TENANT` ⊇ `COMPANY` ⊇ `SITE` + bawahan ⊇ `SITE`. Beberapa site tidak pernah dianggap sama dengan satu perusahaan, dan site tanpa "beserta bawahan" tidak mencakup target "beserta bawahan".
- Departemen: `ALL` ⊇ `FIXED(d)`. Target `FOLLOW_EMPLOYEE` butuh `ALL` karena departemen pegawai bisa berubah.
- Cakupan data: `ALL` ⊇ `OWN`.
- Isi role (buat, ubah, duplikat) bisa dipakai di mana saja nanti, jadi tiap permission yang ditambah, diubah, atau dibuang harus dimiliki **untuk seluruh tenant**.
- Mencabut penugasan dicek sama seperti memberi, supaya pengelola yang cakupannya lebih sempit tidak bisa mencabut akses yang tidak bisa ia berikan (misalnya penugasan Admin).

**Pengecualian Admin Tenant**: pemegang role bawaan Admin Tenant untuk seluruh tenant boleh memberi semua permission di katalog. Spec memberi Admin tanpa `wo.execute`, padahal Admin harus bisa menugaskan Teknisi. Karena isi role Admin terkunci, pengecualian ini tidak bisa diperluas lewat custom role. Duplikat Admin Tenant adalah custom role biasa dan **tidak** mendapat pengecualian ini. Supaya pemegang duplikat tidak bisa menaikkan dirinya, **hanya Admin Tenant yang boleh memberi atau mencabut role bawaan Admin Tenant** (`checkAdminRole`, `TestReviewHardening`).

Nama role menolak karakter kontrol dan karakter format tak terlihat (zero-width, bidi), dan tabel penugasan menampilkan badge **Bawaan**, supaya custom role tidak bisa menyamar jadi role bawaan.

Perubahan role dan penugasan ditandai `AUDIT(#13)` di `internal/db/access/access.go` dan `cmd/migrate/main.go`; audit log dibuat di #13.

## Resolver: "boleh apa user ini di site X"

```go
grants, err := resolver.Grants(ctx, userID) // cache 1 menit per (tenant, user)
grants.AtSite(authz.WOCreate, cabangSurabaya) // grant yang berlaku di site itu
grants.For(authz.AssetRead)                    // satu grant per penugasan, untuk Filter
grants.HasTenantWide(authz.RoleManage, authz.DataScopeAll)
```

- `access.LoadGrants(ctx, tx, user)` membaca penugasan + permission dalam transaksi pemanggil, dan menurunkan cakupan ke daftar site lewat `site_paths`. User nonaktif tidak dapat apa-apa.
- `access.Resolver` meng-cache hasilnya ±1 menit. Tulis lewat `Store` langsung membuang cache tenant itu di instance yang sama; instance lain menyusul saat cache habis. Pemindahan site dan perubahan status user juga berlaku paling lambat ±1 menit.
- Jangan panggil `Resolver.Grants` di dalam `db.InTx` (ia membuka transaksi sendiri); di dalam transaksi pakai `LoadGrants`.
- `authz.Can`/`authz.Filter` (#10) dibangun di atas `AtSite` dan `For`. Setiap grant tetap membawa departemen dan cakupan datanya sendiri, jadi `Filter` membuat satu klausa per grant lalu meng-OR-kannya.

## API (`/api/v1`)

Semua wajib login dan butuh `role.manage` untuk seluruh tenant, kecuali `/me/permissions`.

| Method | Path | Keterangan |
|---|---|---|
| GET | `/me/permissions` | `{"permissions": [...], "tenant_wide": [...]}` milik user login, untuk menyembunyikan menu (server tetap cek ulang) |
| GET | `/permissions` | katalog + label UI |
| GET / POST | `/roles` | daftar (bawaan dulu) / buat custom role `{name, description, permissions: [{code, data_scope}]}` |
| GET / PUT / DELETE | `/roles/{id}` | `PUT` wajib `version` (optimistic locking) |
| POST | `/roles/{id}/duplicate` | `{name}`, salin role (termasuk bawaan) jadi custom role |
| GET / POST | `/role-assignments` | `?user_id=` opsional. Body: `{user_id, role_id, scope_type, scope_id, include_descendants, department_mode, department_id}` |
| DELETE | `/role-assignments/{id}` | |
| GET | `/users` | pengguna tenant, untuk pilihan penugasan |

Kode error tambahan: `forbidden` (403), `escalation` (403, + `permissions`), `sensitive_scope` (422), `builtin_locked` / `in_use` / `last_admin` / `duplicate` / `name_taken` (409). Kode field: `permissions.<code>` = `unknown` / `duplicate` / `own_not_allowed` / `invalid_data_scope`; `department_id` = `needs_company_scope` / `not_found`; `scope_id` = `required` / `not_allowed` / `not_found`.

## Admin pertama

Tenant baru belum punya siapa pun yang boleh memberi role. Platform menunjuk admin pertama (user harus sudah pernah login sekali):

```
cd backend && go run ./cmd/migrate grant-admin <tenant-id> <user-id>
```

Perintah ini memakai koneksi pemilik tabel dan bisa diulang tanpa efek ganda. Setelah itu admin mengelola role dari menu **Role & hak akses** (`/pengaturan/role`).

## Layar web

Menu **Role & hak akses** (desktop-first): tab **Role** (daftar role dengan jumlah pengguna, matriks permission per kelompok dengan pilihan "Semua di cakupan"/"Hanya miliknya", role bawaan hanya-baca dengan tombol Duplikat) dan tab **Penugasan** (tabel penugasan dan form tambah).

## Belum dicakup

- `authz.Can` / `authz.Filter` dan cek izin per endpoint organisasi (komentar `AUTHZ(#9/#10)`): #10.
- Penerapan `FOLLOW_EMPLOYEE`: #10; tabel pegawai sudah ada ([pegawai.md](pegawai.md)). Mengubah departemen pegawai yang tertaut akun butuh `user.manage`; pegawai nonaktif harus dianggap tidak punya departemen.
- Audit log: #13.
- Pratinjau "apa yang bisa dilakukan user ini" dan peringatan penugasan yang terlalu luas (mitigasi risiko ADR-0015/0017).
- Invalidasi cache lintas instance (sekarang dibatasi TTL 1 menit, jadi akses yang dicabut masih bisa dipakai paling lama ±1 menit di instance lain). Kandidat: `pg_notify` saat commit.
- **Endpoint organisasi belum dicek izinnya** (#10). Ini makin penting sekarang: memindah site mengubah cakupan penugasan "beserta bawahan".
- `AtSite`, `For`, dan `Has` mengembalikan grant `FOLLOW_EMPLOYEE` apa adanya. Pemanggil (`Can`/`Filter` di #10) **wajib** menerapkan departemen tiap grant; jangan pakai `len(AtSite(...)) > 0` sebagai jawaban akhir.
- Penugasan bisa berbalapan dengan pemindahan site (lock pohon site belum diambil di `Store.write`). Jendelanya kecil; urutan lock yang benar: authz dulu, lalu pohon site.
- Siapa pun yang mengubah `users.status` atau penugasan di luar `Store` (misalnya pengelolaan pengguna di #4) harus memanggil `lock_tenant_authz` sebagai statement pertama, dengan `lock_timeout`.
- Role bawaan baru di migrasi mendatang harus lebih dulu mengganti nama custom role yang namanya bentrok, dan cek "7 role" di backfill ikut diubah.
- Pagination daftar penugasan dan pengguna.
- `created_by` diisi app; belum dikunci dari pemalsuan di level database.
