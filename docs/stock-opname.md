# Stock Opname (Sesi & Scan QR Mobile dengan Antrean Offline)

Acuan: [spec §3.9](spec/asset-management.md), [ADR-0012](adr/0012-offline-sync.md), [ADR-0015](adr/0015-rbac-model.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md).

Fitur Stock Opname mengelola sesi penghitungan fisik aset (`public.stocktakes`), penugasan petugas lapangan (`public.stocktake_assignees`), serta pencatatan hasil scan QR / input kode manual secara idempoten (`public.stocktake_counts`) yang mendukung sinkronisasi batch dari antrean offline di perangkat mobile.

---

## 1. Skema database (`00028_stocktakes.sql`)

Seluruh tabel menggunakan `public.enable_tenant_rls(...)` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, serta grant kolom eksplisit ke `app_runtime`.

| Tabel | Peran & aturan utama |
|---|---|
| `public.stocktakes` | Header sesi stock opname: `session_no` (`OPN-YYYYMMDD-XXXXXXXX`), `title`, `company_id`, `site_id`, opsional `location_id` & `category_id`, `status`, `period_start`..`period_end`, `expected_count` (snapshot jumlah aset saat sesi dimulai), `version` (optimistic locking). |
| `public.stocktake_assignees` | Daftar petugas yang ditugaskan pada sesi (`UNIQUE (tenant_id, stocktake_id, user_id)`). |
| `public.stocktake_counts` | Catatan scan lapangan: `idempotency_key` (`UNIQUE (tenant_id, stocktake_id, idempotency_key)`), `scanned_code`, `asset_id` (nullable jika kode tidak ditemukan / temuan tidak terdaftar), `observed_location_id`, `observed_condition_id`, `scan_method` (`QR` \| `MANUAL`), `scanned_at`, `synced_at`, `counted_by`, `notes`. |

---

## 2. Siklus hidup sesi

```
DRAFT ──(start)──▶ BERJALAN ──▶ REKONSILIASI ──▶ MENUNGGU_APPROVAL ──▶ SELESAI
  │                  │
  └──────────────────┴──(cancel)──▶ DIBATALKAN
```

- **Buat sesi (`DRAFT`)**: memvalidasi cakupan `site_id`, lokasi (harus berada di `site_id` yang sama), kategori, periode (`period_end >= period_start`), serta daftar petugas (`assignee_user_ids`, maks. 50).
- **Mulai sesi (`Start`: `DRAFT` → `BERJALAN`)**: menghitung dan menyimpan snapshot `expected_count` aset aktif/non-dihapuskan yang sesuai cakupan (`site_id`, opsional `location_id` & `category_id`), lalu mengisi `started_at`.
- **Batalkan sesi (`Cancel`: `DRAFT` / `BERJALAN` → `DIBATALKAN`)**: tidak diizinkan jika sesi sudah memasuki tahap rekonsiliasi atau selesai (`409 invalid_status`).
- **Pencatatan scan batch (`RecordCountsBatch`)**: hanya diizinkan saat sesi berstatus `BERJALAN`. Mendukung hingga 200 item per permintaan (`MaxBatchSize = 200`).

---

## 3. Resolusi QR & idempotensi offline

- **Parsing `scanned_code`**: mengenali URL label QR (`{base}/assets/{uuid}`, `{base}/aset/{uuid}`, path relatif `/assets/{uuid}` / `/aset/{uuid}`), UUID mentah, atau kode aset manual (`asset_code`). Jika tidak cocok dengan aset mana pun di tenant, baris tetap disimpan dengan `asset_id = NULL` (`registered = false`) sebagai temuan tidak terdaftar.
- **Idempotensi**: setiap item wajib menyertakan `idempotency_key` yang dibuat oleh klien. Pengiriman ulang dengan kunci yang sama dalam satu sesi tidak membuat duplikasi baris dan mengembalikan `outcome = "DUPLICATE"` bersama `count_id` yang sudah ada.

---

## 4. Hak akses & cakupan data

Sesi stock opname dibatasi pada tingkat perusahaan (`company_id`) dan site (`site_id`).

| Izin | Kemampuan |
|---|---|
| `stocktake.manage` | Membuat sesi, memulai (`start`), membatalkan (`cancel`), melihat daftar/detail/hasil scan, dan mengirim batch scan dalam cakupan site/company. |
| `stocktake.count` | Melihat daftar/detail/hasil scan serta mengirim batch scan (`POST .../counts/batch`) dalam cakupan site/company. |

---

## 5. Endpoint HTTP (`/api/v1/stocktakes`)

| Method & Path | Izin | Ringkasan |
|---|---|---|
| `GET /api/v1/stocktakes` | `stocktake.manage` \| `stocktake.count` | Daftar sesi dengan filter `status`, `site_id`, `q`, `limit`, `offset`. Mengembalikan `{ items, total, summary }`. |
| `POST /api/v1/stocktakes` | `stocktake.manage` | Membuat sesi baru berstatus `DRAFT`. Mengembalikan `201` dengan detail sesi + `assignees`. |
| `GET /api/v1/stocktakes/{id}` | `stocktake.manage` \| `stocktake.count` | Mengambil detail sesi beserta daftar `assignees`. |
| `POST /api/v1/stocktakes/{id}/start` | `stocktake.manage` | Memulai sesi (`{ "version": N }`), mengembalikan `200` detail sesi. |
| `POST /api/v1/stocktakes/{id}/cancel` | `stocktake.manage` | Membatalkan sesi (`{ "version": N }`), mengembalikan `200` detail sesi. |
| `GET /api/v1/stocktakes/{id}/counts` | `stocktake.manage` \| `stocktake.count` | Daftar hasil scan sesi dengan filter `registered` (`true` \| `false`), `q`, `limit`, `offset`. Mengembalikan `{ items, total }`. |
| `POST /api/v1/stocktakes/{id}/counts/batch` | `stocktake.count` \| `stocktake.manage` | Sinkronisasi batch hasil scan (`{ "items": [...] }`). Mengembalikan `200` dengan `{ items, accepted_count, duplicate_count }`. |

### Kode kesalahan umum
- `400`: JSON tidak valid atau parameter query tidak valid.
- `401` / `403`: belum terautentikasi atau tidak memiliki izin yang disyaratkan.
- `404 not_found`: sesi tidak ditemukan atau berada di luar cakupan data pengguna.
- `409 version_conflict` / `invalid_status`: versi optimistic lock kedaluwarsa atau transisi status tidak diizinkan.
- `422 validation_failed`: validasi field gagal (menyertakan peta `fields`, termasuk indeks `items[i].*` untuk batch).
- `503 busy`: batas waktu kunci terlampaui (menyertakan header `Retry-After: 1`).
