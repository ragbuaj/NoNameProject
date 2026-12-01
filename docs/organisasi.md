# Master organisasi: perusahaan, site bertingkat, departemen

Keputusan arsitekturnya ada di [ADR-0002](adr/0002-hierarki-organisasi.md) dan [ADR-0017](adr/0017-model-izin-dan-site-bertingkat.md). Spesifikasinya di [spec §3.1 dan §8](spec/asset-management.md#31-hierarki-organisasi).

## Tabel

Migrasi `00003_organization.sql`. Semua tabel ikut pola RLS di [multi-tenancy.md](multi-tenancy.md) (`enable_tenant_rls`, FK komposit dengan `tenant_id`, grant per kolom).

| Tabel | Isi | Kunci unik |
|---|---|---|
| `companies` | PT milik tenant | `(tenant_id, code)` |
| `sites` | kantor, pohon dengan `parent_site_id` | `(tenant_id, company_id, code)` |
| `site_paths` | closure table: satu baris per pasangan (leluhur, keturunan), termasuk site itu sendiri di `depth = 0` | `(tenant_id, ancestor_id, descendant_id)` |
| `departments` | departemen / pusat biaya per perusahaan | `(tenant_id, company_id, code)` |

Setiap baris punya `version` untuk optimistic locking. `PUT` wajib mengirim `version` yang terakhir dibaca; kalau sudah berubah, jawabannya `409 version_conflict`.

## Aturan pohon site (dijaga di database)

Contoh pohon: Kantor Pusat › Kanwil Jatim › Cabang Surabaya › Capem Sidoarjo.

| Aturan | Penjaga | Hasil di API |
|---|---|---|
| Induk harus di perusahaan yang sama | FK komposit `sites_parent_fk (tenant_id, company_id, parent_site_id)` | `422`, `fields.parent_site_id = not_found` |
| Tidak boleh pindah ke bawah dirinya sendiri atau bawahannya | CHECK `sites_not_own_parent` + trigger `sites_guard_tree` (`sites_no_cycle`) | `422`, `fields.parent_site_id = cycle` |
| `site_paths` selalu cocok dengan `parent_site_id` | trigger `sites_paths_insert` dan `sites_paths_move`, di transaksi yang sama | — |
| Site dan departemen tidak bisa pindah perusahaan | tanpa grant `UPDATE (company_id)` + trigger (`sites_company_fixed`) | `422`, `fields.company_id = not_allowed` |
| Site yang masih punya bawahan, atau perusahaan yang masih punya site/departemen, tidak bisa dihapus | FK `RESTRICT` | `409 in_use` |

Perubahan struktur pohon satu perusahaan dijalankan bergantian lewat advisory lock per perusahaan (`sites_lock_for_change`). Tanpa itu, dua pemindahan bersamaan (A ke bawah B dan B ke bawah A) bisa sama-sama lolos cek siklus. Beberapa hal penting:

- `organization.Store` mengambil lock ini **sebelum** statement yang mengunci baris `sites`. Trigger juga mengambilnya, tapi trigger baru jalan setelah baris terkunci, dan urutan itu bisa deadlock.
- Lock hanya valid di `READ COMMITTED` (tiap statement melihat perubahan yang sudah commit selama menunggu lock). Transaksi dengan isolation lain ditolak.
- Setiap transaksi store memasang `lock_timeout` 5 detik. Kalau habis atau kalah deadlock, API menjawab `503 busy` dengan `Retry-After`.
- Cek siklus diulang di trigger AFTER, jadi satu `UPDATE` yang memindah beberapa baris sekaligus (A↔B) juga ditolak.

Bukti: `TestConcurrentOppositeMovesCannotCreateCycle`, `TestMultiRowUpdateCannotCreateCycle`, `TestTreeChangeRefusesOtherIsolationLevels`, dan `TestSitePathsMatchParents` (membandingkan `site_paths` dengan hasil recursive CTE).

`site_paths` hanya bisa diubah oleh trigger `sites` dan cascade FK. Role `app_runtime` butuh grant `INSERT`/`DELETE` karena trigger berjalan dengan hak pemanggil (tanpa `SECURITY DEFINER`), tapi trigger `site_paths_written_by_triggers_only` menolak tulis langsung (`pg_trigger_depth() < 2`). Ini penting karena tabel ini nanti jadi sumber scope otorisasi; dibuktikan oleh `TestSitePathsCannotBeWrittenDirectly`.

## "Site ini beserta semua bawahannya"

Dipakai #9/#10 untuk penugasan role dengan scope "beserta bawahan":

```go
err := database.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
    sites, err := organization.SubtreeIDs(ctx, tx, []uuid.UUID{kanwilJatim})
    // sites = [Kanwil Jatim, Cabang Surabaya, Capem Sidoarjo], terdekat dulu
    ...
})
```

Di SQL langsung: `SELECT descendant_id FROM site_paths WHERE ancestor_id = $1`. Kantor induk N tingkat di atas: `SELECT ancestor_id FROM site_paths WHERE descendant_id = $1 AND depth = $2`.

## API (`/api/v1`)

Semua endpoint wajib login, dan tenant diambil dari token ([auth.md](auth.md)).

| Method | Path | Keterangan |
|---|---|---|
| GET / POST | `/companies` | daftar / buat perusahaan |
| GET / PUT / DELETE | `/companies/{id}` | |
| GET | `/sites?company_id=` | semua site satu perusahaan (datar, `parent_site_id` untuk membangun pohon) |
| POST | `/sites` | `company_id` wajib, `parent_site_id` boleh `null` |
| GET / PUT / DELETE | `/sites/{id}` | `PUT` dengan `parent_site_id` berbeda = memindah site beserta bawahannya |
| GET | `/sites/{id}/subtree` | `{"site_ids": [...]}` site itu dan semua bawahannya |
| GET / POST | `/departments?company_id=` / `/departments` | |
| GET / PUT / DELETE | `/departments/{id}` | |

`PUT` mengganti seluruh record, jadi `is_active` wajib dikirim, dan untuk site `parent_site_id` juga wajib ada (`null` = jadikan site utama). Field yang tidak dikirim tidak pernah diartikan "pindah ke root" atau "aktifkan lagi".

Format error selalu `{"error": "<kode>", "fields": {"<field>": "<kode>"}}`. Kode yang dipakai: `invalid_json` (400), `invalid_request` (400), `body_too_large` (413), `validation_failed` (422), `not_found` (404), `code_taken` / `version_conflict` / `in_use` (409), `busy` (503), `internal` (500). Kode field: `required`, `invalid_format`, `too_long`, `invalid_characters`, `invalid`, `not_allowed`, `not_found`, `cycle`, `taken`. Web menerjemahkannya ke teks di `web/src/org/api.ts`.

Kode (`code`) 1–50 karakter: huruf, angka, titik, minus, garis bawah, diawali huruf/angka. Nama 1–200 karakter tanpa karakter kontrol.

## Layar web

Menu **Organisasi** (`/master/organisasi`, desktop-first): daftar perusahaan di kiri, lalu tab **Site** (pohon dengan navigasi keyboard ala WAI-ARIA tree view, form detail, pilihan induk yang tidak menampilkan site itu sendiri dan bawahannya) dan tab **Departemen**.

## Belum dicakup

- **Cek izin per aksi**: belum ada. Role dan penugasan sudah ada ([hak-akses.md](hak-akses.md)); penerapannya di endpoint organisasi menunggu #10. Sekarang setiap pengguna yang login di tenant itu bisa membaca dan mengubah data organisasi. Tempat cek izin ditandai komentar `AUTHZ(#9/#10)` di `backend/internal/httpapi/organization.go` (`org.read` / `org.manage`). Pemindahan site mengubah siapa yang melihat subtree, jadi mungkin perlu izin tersendiri.
- **Audit log** perubahan master data (modul audit belum ada).
- **Pagination** daftar site: sekarang satu perusahaan dikirim utuh untuk menggambar pohon.
- **Lokasi** (gedung › lantai › ruang, gudang) di bawah site: issue terpisah.
