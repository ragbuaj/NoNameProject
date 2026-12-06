# Pola multi-tenant: RLS dan helper transaksi

Panduan singkat untuk setiap issue yang menambah tabel atau query. Keputusan arsitekturnya ada di [ADR-0001](adr/0001-hybrid-multi-tenant.md).

## Cara kerjanya

```
request ─► tenant dari token terverifikasi ─► tenant.WithID(ctx, id)
        ─► db.InTx(ctx, fn) ─► BEGIN
                               SELECT set_config('app.tenant_id', id, true)  -- = SET LOCAL
                               fn(ctx, tx) ... query biasa
                               COMMIT  (app.tenant_id hilang bersama transaksi)
PostgreSQL ─► policy RLS: tenant_id = current_tenant_id()
```

- **Database yang menyaring, bukan kode aplikasi.** Lupa `WHERE tenant_id = ...` tidak membocorkan data, karena policy RLS selalu aktif.
- **Tanpa tenant = tanpa data.** Query yang lolos tanpa `app.tenant_id` mendapat 0 baris, dan `INSERT`-nya ditolak (`42501`).
- **Tidak bocor lewat pool.** `set_config(..., true)` hanya berlaku sampai akhir transaksi, jadi koneksi yang dipakai ulang request berikutnya sudah bersih. Ini dibuktikan oleh test `TestTenantDoesNotLeakThroughPooledConnection`.

## Peran database

| Role | Dipakai oleh | Sifat |
|---|---|---|
| `DB_MIGRATE_USER` | `go run ./cmd/migrate up` | Pemilik tabel, menjalankan DDL. Tidak pernah dipakai backend. |
| `app_runtime` | grup (NOLOGIN) | Bukan superuser, tanpa `BYPASSRLS`, tidak memiliki tabel apa pun |
| `DB_USER` | backend | Login yang menjadi anggota `app_runtime` (`WITH INHERIT TRUE`). Di development dibuat oleh `cmd/migrate`, di staging/produksi dibuat oleh ops. |

`/readyz` gagal (503) kalau login backend bisa lolos dari RLS: superuser, `BYPASSRLS`, anggota role yang punya salah satunya (bisa `SET ROLE`), atau anggota pemilik tabel ber-RLS (pemilik bisa mematikan RLS).

Migrasi juga mencabut `CONNECT` database dari `PUBLIC` dan memberikannya ke `app_runtime`. Nama role berlaku untuk seluruh server PostgreSQL, jadi jangan menaruh staging dan produksi di server yang sama.

## Menambah tabel bisnis (wajib untuk setiap tabel berisi data tenant)

```sql
-- +goose Up
CREATE TABLE public.assets (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL DEFAULT public.current_tenant_id() REFERENCES public.tenants (id),
    code        text NOT NULL,
    location_id uuid NOT NULL,
    -- Unique selalu dicakup tenant: unique global membocorkan "kode ini sudah dipakai tenant lain".
    CONSTRAINT assets_code_key UNIQUE (tenant_id, code),
    -- Target FK komposit untuk tabel anak.
    CONSTRAINT assets_tenant_id_id_key UNIQUE (tenant_id, id),
    -- FK komposit: pengecekan FK melewati RLS, jadi FK biasa bisa menunjuk baris tenant lain.
    CONSTRAINT assets_location_fk FOREIGN KEY (tenant_id, location_id)
        REFERENCES public.locations (tenant_id, id)
);
SELECT public.enable_tenant_rls('public.assets');
GRANT SELECT, INSERT, UPDATE, DELETE ON public.assets TO app_runtime;

-- +goose Down
DROP TABLE public.assets;
```

`enable_tenant_rls()` menyalakan `ENABLE` + `FORCE ROW LEVEL SECURITY` dan membuat dua policy:

- `tenant_isolation` (**RESTRICTIVE**): `tenant_id = current_tenant_id()` untuk baca dan tulis.
- `tenant_rows` (permissive, `true`): RLS butuh minimal satu policy permissive.

Karena `tenant_isolation` restrictive, policy apa pun yang ditambah nanti tidak bisa **melebarkan** akses ke tenant lain. Hati-hati sebaliknya: policy permissive saling di-OR, dan `tenant_rows` sudah `true`, jadi policy permissive baru **tidak mempersempit apa-apa**. Policy yang tujuannya membatasi (misalnya scope site/departemen) wajib ditulis `AS RESTRICTIVE`, contoh:

```sql
CREATE POLICY site_scope ON public.assets AS RESTRICTIVE
    USING (site_id = ANY (public.current_site_ids()));
```

Aturan lain:

- **View** wajib `WITH (security_invoker = true)`. Tanpa itu view berjalan dengan hak pemiliknya dan melewati RLS. **Materialized view** tidak boleh berisi data tenant.
- **Fungsi `SECURITY DEFINER`** dilarang untuk data tenant kecuali ada alasan yang direview. Kalau terpaksa: `SET search_path = pg_catalog, public, pg_temp` (pg_temp di akhir, supaya tabel temp tidak bisa membayangi tabel asli), `REVOKE EXECUTE ... FROM PUBLIC` lalu grant ke role yang perlu, filter `public.current_tenant_id()` eksplisit di dalam fungsinya, dan tambahkan ke allowlist di test katalog.
- **Index untuk FK komposit**: tabel anak butuh index `(tenant_id, <kolom_fk>)`. Untuk `ON DELETE SET NULL`, sebut kolomnya saja (`SET NULL (location_id)`), kalau tidak PostgreSQL ikut mengosongkan `tenant_id`.
- **Grant eksplisit** per tabel. Tidak ada `ALTER DEFAULT PRIVILEGES`, supaya tabel baru tidak otomatis terbuka.

Test `TestEveryTableIsTenantIsolated` memeriksa katalog PostgreSQL dan gagal kalau ada tabel tanpa RLS/FORCE/policy `tenant_isolation` yang benar (restrictive, untuk semua perintah dan semua role, membandingkan dengan `current_tenant_id()`), view tanpa `security_invoker`, materialized view, foreign table, atau fungsi `SECURITY DEFINER` yang bisa dipanggil `app_runtime`. Tabel yang memang bukan data tenant (misalnya `goose_db_version`) harus masuk allowlist di test itu dan tidak boleh diberi grant ke `app_runtime`. Katalog sistem bersama semua tenant (misalnya `permissions`, [hak-akses.md](hak-akses.md)) masuk allowlist terpisah dan hanya boleh diberi `SELECT`.

## Menulis query di Go

```go
// Handler di bawah /api/ sudah menerima ctx berisi tenant dari token
// terverifikasi (auth middleware, docs/auth.md). Jangan set sendiri.

err := database.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
    // db.Tx cocok dengan interface DBTX hasil sqlc
    return queries.New(tx).CreateAsset(ctx, params)
})
if errors.Is(err, db.ErrNoRows) { ... }
```

- `db.InTx` adalah satu-satunya jalan ke data tenant. Pool-nya tidak diekspor.
- Jangan memanggil `InTx` di dalam `InTx` (hasilnya `db.ErrNestedTx`); teruskan `tx` yang sudah ada.
- Sebelum commit, `InTx` mengecek `app.tenant_id` masih sama. Kalau `fn` menggantinya, transaksi di-rollback dengan `db.ErrTenantChanged`.
- Lint `depguard` melarang impor driver database (`pgx`, `pgconn`, `database/sql`, `lib/pq`, `sqlx`, `gorm`) di luar `internal/db/**`. Kode hasil sqlc ditaruh di bawah `internal/db/`.
- Lint `forbidigo` melarang `tenant.WithID` di luar test. Satu-satunya pengecualian di kode produksi adalah `internal/auth/tenantctx.go`, yang mengisi tenant dari token terverifikasi ([auth.md](auth.md)).
- `app.tenant_id` hanya boleh disebut di `internal/db` (dijaga `TestTenantSettingOnlySetHere`, sebagai pengingat, bukan kontrol keamanan). `SET` biasa (bukan LOCAL) akan menempel di koneksi pool dan bocor ke request berikutnya.
- Semua query memakai parameter (`$1`), tidak pernah menyambung string. SQL injection bisa memanggil `set_config` sendiri dan berpindah tenant.

## Tenant di luar database

| Tempat | Pakai | Hasil |
|---|---|---|
| Log | `log.InfoContext(ctx, ...)` | atribut `tenant_id` ditambah otomatis oleh `tenant.NewLogHandler` |
| Cache key | `tenant.CacheKey(ctx, "asset", id)` | `t:<tenant>:asset:<id>` |
| Object storage | `tenant.ObjectKey(ctx, "attachments/x.jpg")` | `tenants/<tenant>/attachments/x.jpg`; `..`, path absolut, dan segmen kosong ditolak |
| Background job | sematkan `tenant.Job` di argumen job, panggil `args.Context(ctx)` di baris pertama worker | job tanpa tenant gagal di-marshal |

Semua helper itu mengembalikan `tenant.ErrMissing` kalau context tidak membawa tenant, jadi tidak pernah menghasilkan key tanpa tenant.

## Menjalankan test isolasi

```bash
make up                 # docker compose + migrasi + login app dev
make test-integration   # go test -tags integration ./...
```

CI menjalankan hal yang sama di job **Services**, terhadap PostgreSQL dari `docker-compose.yml`.

## Belum dicakup (issue berikutnya)

- **Lookup tenant sebelum login** (misalnya dari slug) butuh fungsi sempit `SECURITY DEFINER` tersendiri. Tenant dari token Keycloak sudah diisi oleh auth middleware, lihat [auth.md](auth.md).
- **River** (sudah dipakai sejak impor, [import.md](import.md)): tabel `river_*` tidak punya `tenant_id` dan dibuat oleh migrator River sendiri (`cmd/migrate up`, setelah goose) dengan grant eksplisit ke `app_runtime`. Client River ada di `internal/db`; job dimasukkan lewat transaksi `InTx`, membawa `tenant.Job`, dan worker membuka transaksi lewat `InTx` lagi. `TestEveryTableIsTenantIsolated` mengecualikan `river_*` hanya selama tidak ada kolom `tenant_id` di sana.
- **Role pemilik non-superuser** (`app_owner`) untuk produksi, supaya `FORCE ROW LEVEL SECURITY` juga mengikat proses migrasi.
- **Siklus hidup tenant** (buat, suspend, export, hapus) sebagai operasi platform.
- **Pertahanan berlapis untuk `app.tenant_id`**: nilai ini masih bisa diubah oleh role aplikasi sendiri (misalnya lewat SQL injection). Opsi berikutnya: tanda tangan HMAC pada nilai itu, diverifikasi di `current_tenant_id()` dengan kunci yang tidak bisa dibaca `app_runtime`.
