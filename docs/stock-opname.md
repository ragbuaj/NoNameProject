# Stock Opname (Sesi, Scan QR Offline, Rekonsiliasi & Approval)

Acuan: [spec §3.9](spec/asset-management.md), [ADR-0012](adr/0012-offline-sync.md), [ADR-0015](adr/0015-rbac-model.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md).

Fitur Stock Opname mengelola sesi penghitungan fisik aset (`public.stocktakes`), penugasan petugas lapangan (`public.stocktake_assignees`), pencatatan hasil scan QR / input kode manual secara idempoten (`public.stocktake_counts`), serta rekonsiliasi temuan, pengajuan persetujuan (`STOCKTAKE_ADJUSTMENT`), dan penerapan penyesuaian ke master aset (`public.stocktake_reconciliations`).

---

## 1. Skema database (`00028_stocktakes.sql`, `00029_stocktake_reconciliation.sql`)

Seluruh tabel menggunakan `public.enable_tenant_rls(...)` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, serta grant kolom eksplisit ke `app_runtime`.

| Tabel | Peran & aturan utama |
|---|---|
| `public.stocktakes` | Header sesi stock opname: `session_no` (`OPN-YYYYMMDD-XXXXXXXX`), `title`, `company_id`, `site_id`, opsional `location_id` & `category_id`, `status`, `period_start`..`period_end`, `expected_count` (snapshot jumlah aset saat sesi dimulai), `current_approval_request_id`, `version` (optimistic locking). |
| `public.stocktake_assignees` | Daftar petugas yang ditugaskan pada sesi (`UNIQUE (tenant_id, stocktake_id, user_id)`). |
| `public.stocktake_counts` | Catatan scan lapangan: `idempotency_key` (`UNIQUE (tenant_id, stocktake_id, idempotency_key)`), `scanned_code`, `asset_id` (nullable jika kode tidak ditemukan / temuan tidak terdaftar), `observed_location_id`, `observed_condition_id`, `scan_method` (`QR` \| `MANUAL`), `scanned_at`, `synced_at`, `counted_by`, `notes`. |
| `public.stocktake_reconciliations` | Baris temuan hasil rekonsiliasi: `asset_id` (nullable untuk temuan tidak terdaftar), `count_id` (nullable untuk aset tidak ditemukan), `finding_type`, lokasi & kondisi ekspektasi vs observasi, `proposed_action`, `proposed_payload` (`jsonb`), `resolution_notes`, serta `applied_at` & `applied_result` (`jsonb`) setelah penyesuaian diterapkan. |

---

## 2. Siklus hidup sesi

```
DRAFT ──(start)──▶ BERJALAN ──(reconcile)──▶ REKONSILIASI ──(submit-approval)──▶ MENUNGGU_APPROVAL ──(approved)──▶ SELESAI
  │                  │                             ▲                                      │
  └──────────────────┴──(cancel)──▶ DIBATALKAN     └──────────(rejected / cancelled)──────┘
```

- **Buat sesi (`DRAFT`)**: memvalidasi cakupan `site_id`, lokasi (harus berada di `site_id` yang sama), kategori, periode (`period_end >= period_start`), serta daftar petugas (`assignee_user_ids`, maks. 50).
- **Mulai sesi (`Start`: `DRAFT` → `BERJALAN`)**: menghitung dan menyimpan snapshot `expected_count` aset aktif/non-dihapuskan yang sesuai cakupan (`site_id`, opsional `location_id` & `category_id`), lalu mengisi `started_at`.
- **Batalkan sesi (`Cancel`: `DRAFT` / `BERJALAN` → `DIBATALKAN`)**: tidak diizinkan jika sesi sudah memasuki tahap rekonsiliasi atau selesai (`409 invalid_status`).
- **Pencatatan scan batch (`RecordCountsBatch`)**: hanya diizinkan saat sesi berstatus `BERJALAN`. Mendukung hingga 200 item per permintaan (`MaxBatchSize = 200`).
- **Rekonsiliasi (`Reconcile`: `BERJALAN` → `REKONSILIASI`)**: membandingkan daftar aset yang diharapkan pada cakupan sesi dengan hasil scan terbaru per aset serta scan tidak terdaftar, lalu menghasilkan baris temuan pada `public.stocktake_reconciliations` beserta aksi usulan default.
- **Pengajuan persetujuan (`SubmitApproval`: `REKONSILIASI` → `MENUNGGU_APPROVAL` atau `SELESAI`)**: memvalidasi seluruh baris `REGISTER_ASSET` lalu mengirim dokumen ke mesin approval dengan tipe `STOCKTAKE_ADJUSTMENT`. Jika aturan approval menyetujui otomatis, penyesuaian langsung diterapkan secara atomik dalam transaksi yang sama dan status berubah menjadi `SELESAI`. Jika ditolak atau dibatalkan pada mesin approval, sesi kembali ke `REKONSILIASI` (`current_approval_request_id = NULL`) agar usulan aksi dapat direvisi.

---

## 3. Rekonsiliasi, perlindungan master data (ADR-0012) & penerapan penyesuaian

Sesuai [ADR-0012](adr/0012-offline-sync.md), pencatatan scan lapangan (`RecordCountsBatch`) dan pembentukan temuan (`Reconcile`) **tidak pernah memutasi `public.assets`**. Seluruh perubahan master aset ditahan dalam baris `public.stocktake_reconciliations` sampai permintaan approval `STOCKTAKE_ADJUSTMENT` berstatus `APPROVED`. Saat disetujui, hook transaksional `OnApprovalDecision` menerapkan seluruh aksi non-`NONE`/`IGNORE` secara atomik, mengisi `applied_at` dan `applied_result`, lalu menutup sesi ke status `SELESAI`.

### Klasifikasi temuan & aksi usulan

| `finding_type` | Kondisi pemicu | Aksi default | Aksi yang diizinkan (`proposed_action`) |
|---|---|---|---|
| `SESUAI` | Aset tercatat ditemukan pada lokasi dan kondisi yang sesuai. | `NONE` | `NONE` |
| `PINDAH_LOKASI` | Lokasi observasi berbeda dengan lokasi tercatat pada aset. | `MOVE_LOCATION` | `MOVE_LOCATION`, `IGNORE` |
| `TIDAK_DITEMUKAN` | Aset dalam cakupan sesi tidak memiliki catatan scan. | `MARK_LOST` | `MARK_LOST`, `IGNORE` |
| `TIDAK_TERDAFTAR` | Scan tidak cocok dengan aset mana pun di tenant (`asset_id IS NULL`). | `REGISTER_ASSET` | `REGISTER_ASSET`, `IGNORE` |
| `KONDISI_BERBEDA` | Kondisi observasi berbeda dengan kondisi tercatat pada aset. | `UPDATE_CONDITION` | `UPDATE_CONDITION`, `CREATE_DAMAGE_REPORT`, `IGNORE` |

Catatan: satu aset yang berpindah lokasi **sekaligus** memiliki kondisi berbeda akan menghasilkan dua baris temuan terpisah (`PINDAH_LOKASI` dan `KONDISI_BERBEDA`) agar masing-masing aksi dapat ditinjau independen.

### Dampak penerapan per `proposed_action` saat approval disetujui

- `MOVE_LOCATION`: memperbarui `location_id` aset ke lokasi observasi dan mencatat entri riwayat lokasi.
- `MARK_LOST`: mengubah status aset menjadi `HILANG`.
- `REGISTER_ASSET`: membuat aset baru pada `public.assets` berdasarkan `proposed_payload` (`name`, `category_id`, `department_id`, opsional `location_id` / `condition_id` dengan fallback ke observasi/sesi).
- `UPDATE_CONDITION`: memperbarui `condition_id` aset ke kondisi observasi.
- `CREATE_DAMAGE_REPORT`: membuat laporan kerusakan (`public.work_requests`) menggunakan `proposed_payload` (`title`, `description`, `urgency`).
- `NONE` / `IGNORE`: tidak mengubah master data.

---

## 4. Resolusi QR & idempotensi offline

- **Parsing `scanned_code`**: mengenali URL label QR (`{base}/assets/{uuid}`, `{base}/aset/{uuid}`, path relatif `/assets/{uuid}` / `/aset/{uuid}`), UUID mentah, atau kode aset manual (`asset_code`). Jika tidak cocok dengan aset mana pun di tenant, baris tetap disimpan dengan `asset_id = NULL` (`registered = false`) sebagai temuan tidak terdaftar.
- **Idempotensi**: setiap item wajib menyertakan `idempotency_key` yang dibuat oleh klien. Pengiriman ulang dengan kunci yang sama dalam satu sesi tidak membuat duplikasi baris dan mengembalikan `outcome = "DUPLICATE"` bersama `count_id` yang sudah ada.

---

## 5. Hak akses & cakupan data

Sesi stock opname dibatasi pada tingkat perusahaan (`company_id`) dan site (`site_id`).

| Izin | Kemampuan |
|---|---|
| `stocktake.manage` | Membuat sesi, memulai (`start`), membatalkan (`cancel`), menjalankan rekonsiliasi (`reconcile`), mengubah aksi usulan temuan, mengajukan persetujuan (`submit-approval`), melihat daftar/detail/hasil scan/rekonsiliasi, dan mengirim batch scan dalam cakupan site/company. |
| `stocktake.count` | Melihat daftar/detail/hasil scan/rekonsiliasi serta mengirim batch scan (`POST .../counts/batch`) dalam cakupan site/company. |

---

## 6. Endpoint HTTP (`/api/v1/stocktakes`)

| Method & Path | Izin | Ringkasan |
|---|---|---|
| `GET /api/v1/stocktakes` | `stocktake.manage` \| `stocktake.count` | Daftar sesi dengan filter `status`, `site_id`, `q`, `limit`, `offset`. Mengembalikan `{ items, total, summary }`. |
| `POST /api/v1/stocktakes` | `stocktake.manage` | Membuat sesi baru berstatus `DRAFT`. Mengembalikan `201` dengan detail sesi + `assignees`. |
| `GET /api/v1/stocktakes/{id}` | `stocktake.manage` \| `stocktake.count` | Mengambil detail sesi beserta daftar `assignees`. |
| `POST /api/v1/stocktakes/{id}/start` | `stocktake.manage` | Memulai sesi (`{ "version": N }`), mengembalikan `200` detail sesi. |
| `POST /api/v1/stocktakes/{id}/cancel` | `stocktake.manage` | Membatalkan sesi (`{ "version": N }`), mengembalikan `200` detail sesi. |
| `GET /api/v1/stocktakes/{id}/counts` | `stocktake.manage` \| `stocktake.count` | Daftar hasil scan sesi dengan filter `registered` (`true` \| `false`), `q`, `limit`, `offset`. Mengembalikan `{ items, total }`. |
| `POST /api/v1/stocktakes/{id}/counts/batch` | `stocktake.count` \| `stocktake.manage` | Sinkronisasi batch hasil scan (`{ "items": [...] }`). Mengembalikan `200` dengan `{ items, accepted_count, duplicate_count }`. |
| `POST /api/v1/stocktakes/{id}/reconcile` | `stocktake.manage` | Menjalankan rekonsiliasi sesi `BERJALAN` → `REKONSILIASI` (`{ "version": N }`). Mengembalikan `200` detail sesi. |
| `GET /api/v1/stocktakes/{id}/reconciliations` | `stocktake.manage` \| `stocktake.count` | Daftar temuan rekonsiliasi dengan filter `finding_type`, `action`, `limit`, `offset`. Mengembalikan `{ items, total, summary }` dengan ringkasan per jenis temuan dan `total_actionable`. |
| `PATCH /api/v1/stocktakes/{id}/reconciliations/{recId}` | `stocktake.manage` | Memperbarui `proposed_action`, `resolution_notes`, dan `proposed_payload` pada satu baris temuan saat sesi berstatus `REKONSILIASI`. Mengembalikan `200` objek temuan. |
| `POST /api/v1/stocktakes/{id}/submit-approval` | `stocktake.manage` | Mengajukan penyesuaian sesi `REKONSILIASI` ke mesin approval `STOCKTAKE_ADJUSTMENT` (`{ "version": N }`). Mengembalikan `200` detail sesi. |

### Kode kesalahan umum
- `400`: JSON tidak valid atau parameter query tidak valid.
- `401` / `403`: belum terautentikasi, tidak memiliki izin yang disyaratkan, atau `self_approval_forbidden` jika pemohon tidak diizinkan menyetujui sendiri.
- `404 not_found`: sesi atau baris rekonsiliasi tidak ditemukan atau berada di luar cakupan data pengguna.
- `409 version_conflict` / `invalid_status`: versi optimistic lock kedaluwarsa atau transisi status tidak diizinkan.
- `409 no_approval_rule` / `already_pending`: belum ada aturan approval aktif untuk `STOCKTAKE_ADJUSTMENT` atau sudah ada permintaan approval yang sedang menunggu.
- `422 validation_failed`: validasi field gagal (menyertakan peta `fields`, termasuk indeks `items[i].*` untuk batch dan `reconciliations.<id>.*` saat validasi `REGISTER_ASSET`).
- `503 busy`: batas waktu kunci terlampaui (menyertakan header `Retry-After: 1`).
