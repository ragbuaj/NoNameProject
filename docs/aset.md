# Aset dan pohon komponen

Keputusan arsitekturnya ada di [ADR-0010](adr/0010-model-aset-komponen-stok.md). Spesifikasinya di [spec §3.3](spec/asset-management.md). Izin: [authz.md](authz.md).

**Aset** = barang yang dicatat dan dirawat tenant, misalnya laptop atau mesin bubut. Sebuah aset bisa punya **komponen** (aset lain yang terpasang di dalamnya), misalnya hard disk di dalam server. Pohonnya maksimal 8 tingkat.

Mutasi, work order, stok, dan penghapusan aset punya issue sendiri. Di sini hanya master asetnya.

## Tabel

Migrasi `00010_assets.sql`, mengikuti pola RLS di [multi-tenancy.md](multi-tenancy.md).

| Kolom | Keterangan |
|---|---|
| `asset_code` | otomatis dari format tenant (`tenantconfig.NextAssetCode`), unik per tenant, tidak bisa diubah |
| `category_id` | tidak bisa diubah setelah dibuat (field kustom bergantung padanya) |
| `parent_asset_id` | induk; hanya berubah lewat pasang/lepas |
| `site_id`, `location_id`, `company_id` | lokasi harus berada di site itu; site dan perusahaan diturunkan dari lokasi |
| `department_id` | wajib |
| `custodian_employee_id`, `supplier_vendor_id`, `service_vendor_id`, `condition_id` | opsional |
| `status` | `DIPESAN`, `AKTIF`, `DALAM_PERBAIKAN`, `IDLE`, `DIPINJAM`, `HILANG`, `DIHAPUSKAN` |
| `is_tool` | alat kerja yang bisa dipinjam |
| `acquisition_cost`, `acquired_at` | biaya (`numeric(18,2)`, sensitif) dan tanggal perolehan |
| `custom_fields` | divalidasi lawan definisi kategori (`customfields.ValidateValues`) |
| `version` | optimistic locking |

Riwayat dan audit log dijelaskan di [riwayat-audit.md](riwayat-audit.md). `asset_events` mencatat tiap perubahan penting (`CREATED`, `UPDATED`, `MOVED`, `INSTALLED`, `REMOVED`, `CONDITION_CHANGED`, `STATUS_CHANGED`, `CUSTODIAN_CHANGED`, `ATTACHMENT_ADDED`/`ATTACHMENT_REMOVED`, `METER_ADDED`, `METER_RESET`). Tabel ini hanya bisa di-`INSERT`: role aplikasi tidak punya `UPDATE`/`DELETE`, dan trigger menolaknya untuk pemilik tabel juga.

## Aturan

- **Penjaga di database**: trigger menolak siklus dan pohon yang lebih dalam dari 8 tingkat (`assets_no_cycle`, `assets_max_depth`). Induk harus satu site dan satu tenant (FK komposit).
- **Rujukan baru** (kategori, lokasi, departemen, pegawai, vendor, kondisi) dikunci dengan `LockForUse` di transaksi yang sama, dengan `lock_timeout`. Rujukan yang sudah ada tetap sah walau yang dirujuk kemudian dinonaktifkan.
- **Lokasi**: `is_active` tidak menurun ke anak, jadi seluruh leluhur lokasi dicek aktif.
- **Pindah site** ditolak (`location_id: site_locked`) selama aset punya induk atau komponen. Lokasi komponen boleh berbeda dari induknya, asal satu site.
- **Status**: lewat form hanya `DIPESAN`, `AKTIF`, `IDLE`. `DALAM_PERBAIKAN`, `DIPINJAM`, `HILANG`, `DIHAPUSKAN` dimiliki flow masing-masing (WO, peminjaman, stocktake, penghapusan). Aset `DIHAPUSKAN` tidak bisa diubah (`409 locked`).
- **Biaya perolehan** hanya untuk pemegang `asset.cost.read`: untuk yang lain field-nya dihilangkan dari JSON dan CSV, dan urut `cost` menaruh barisnya di akhir. Biaya tidak pernah masuk payload event.

## API (`/api/v1`)

| Endpoint | Izin |
|---|---|
| `GET /assets`, `GET /assets/export`, `GET /assets/{id}`, `GET /assets/{id}/events` | `asset.read`, dibatasi scope data |
| `POST /assets`, `PUT /assets/{id}`, `POST /assets/{id}/install`, `POST /assets/{id}/remove` | `asset.manage`, dibatasi scope data |
| `GET /assets/{id}/attachments`, `.../{attachmentId}/download`, `GET /assets/{id}/label`, `POST /assets/labels` | `asset.read`, dibatasi scope data aset induk ([lampiran-label.md](lampiran-label.md)) |
| `POST /assets/{id}/attachments`, `.../{attachmentId}/complete`, `DELETE .../{attachmentId}` | `asset.manage`, dibatasi scope data aset induk |
| `GET /assets/{id}/meters`, `GET .../meters/{meterId}/readings` | `asset.read`, dibatasi scope data aset induk ([meter.md](meter.md)) |
| `POST /assets/{id}/meters`, `POST .../meters/{meterId}/readings`, `POST .../meters/{meterId}/reset` | `asset.manage`, dibatasi scope data aset induk |

- Daftar: `q`, `status`, `category_id`, `site_id`, `location_id`, `department_id`, `custodian_id`, `supplier_id`, `service_vendor_id`, `condition_id`, `parent_id`, `roots`, `is_tool`, `sort` (`code`, `name`, `status`, `acquired_at`, `created_at`, `cost`), `order`, `limit` (1–100, default 25), `offset` (maks. 100000). Jawaban memuat `total`.
- `PUT` mengganti seluruh record: semua field wajib ada kecuali biaya (tidak dikirim berarti tetap). `category_id` dan `parent_asset_id` ditolak di sini.
- Export CSV: maksimal 10.000 baris; `X-Export-Truncated: true` kalau terpotong. Sel yang diawali `=`, `+`, `-`, `@`, tab, atau CR diberi prefiks `'` (formula injection). Memakai BOM UTF-8 supaya Excel membacanya benar.

## Wajib untuk modul berikutnya

Work order, stok, mutasi, dan penghapusan:

1. Ubah `status` lewat fungsi store milik flow itu, bukan lewat `PUT /assets`. Tulis event ke `asset_events` **dan** baris audit (`audit.Record`, lihat [riwayat-audit.md](riwayat-audit.md)) di transaksi yang sama.
2. FK komposit `(tenant_id, asset_id)` ke `assets (tenant_id, id)` (atau `(tenant_id, site_id, id)` kalau perlu satu site), plus index.
3. Saat membuat rujukan **baru** ke aset, kunci barisnya (`FOR SHARE`) dan tolak `DIHAPUSKAN`.
4. Pembacaan lewat `authz.Filter(..., assets.Data("a"))`; jangan menyerialkan `assets.Asset` langsung, pakai `assetView` di `httpapi/assets.go` supaya biaya tersaring.
5. Export baru wajib lewat `csvSafe`.

## Batasan sekarang

- Nama aktor di riwayat belum ada (hanya `actor_user_id`); menunggu daftar pengguna di issue berikutnya.
- Nama induk terlihat walau induknya di luar scope pembaca (hanya kode dan nama).
- Belum ada pindah site untuk aset berkomponen, dan belum ada aksi massal.
