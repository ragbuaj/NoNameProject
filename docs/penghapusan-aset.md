# Penghapusan Aset (Asset Disposals / Write-Off)

Acuan: [spec §3.9](spec/asset-management.md), [ADR-0015](adr/0015-rbac-model.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md). Mesin persetujuan: [approval.md](approval.md).

Fitur Penghapusan Aset (`public.disposals`) mengelola pengajuan penghapusan (write-off) satu aset beserta penanganan komponen terpasangnya, integrasi mesin persetujuan (`DISPOSAL`), perubahan status aset secara atomik saat disetujui, serta penyembunyian nilai moneter bagi pengguna tanpa izin `asset.cost.read`.

---

## 1. Skema database (`00027_asset_disposals.sql`)

Tabel `public.disposals` menggunakan `public.enable_tenant_rls('public.disposals')` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, dan grant kolom eksplisit ke `app_runtime`.

| Kolom / Aturan | Keterangan |
|---|---|
| `disposal_no` | Nomor dokumen unik per tenant (`DSP-YYYYMMDD-XXXXXXXX`), maksimal 64 karakter. |
| `company_id`, `site_id`, `department_id`, `asset_id` | Referensi ke `companies`, `sites`, `departments`, dan `assets` (`ON DELETE RESTRICT`), diambil dari aset saat pembuatan. |
| `method` | Metode penghapusan: `SOLD`, `DONATED`, atau `SCRAPPED`. |
| `component_action` | Penanganan komponen terpasang: `DISPOSE_WITH_PARENT` (default) atau `DETACH_IDLE`. |
| `status` | Status siklus hidup: `DRAFT`, `DIAJUKAN`, `DISETUJUI`, `DITOLAK`, atau `DIBATALKAN`. |
| `reason` | Alasan penghapusan (wajib, 1–2000 karakter). |
| `proceeds_amount` | Nilai hasil penjualan/pelepasan opsional (`numeric(18, 2)`, harus `>= 0`). |
| `recipient_name` | Nama pembeli/penerima hibah opsional (maks. 200 karakter). |
| `disposal_date` | Tanggal penghapusan opsional (`date`, format `YYYY-MM-DD`). |
| `current_approval_request_id` | Referensi opsional ke `public.approval_requests` (`ON DELETE SET NULL`). |
| Jejak waktu & versi | `requested_by`, `submitted_at`, `approved_at`, `completed_at`, `version` (optimistic locking, `>= 1`), `created_at`, `updated_at`. |

Setiap transisi dicatat ke `audit_log` dengan aksi `disposal.created`, `disposal.submitted`, `disposal.approved`, `disposal.rejected`, `disposal.approval_cancelled`, dan `disposal.cancelled`.

---

## 2. Metode penghapusan dan siklus hidup

### Metode (`method`)
- `SOLD`: aset dijual (dapat disertai `proceeds_amount` dan `recipient_name`).
- `DONATED`: aset dihibahkan (dapat disertai `recipient_name`).
- `SCRAPPED`: aset dimusnahkan / dibuang karena rusak atau habis umur ekonomis.

### Siklus hidup (`status`)

```
DRAFT ──(submit)──▶ DIAJUKAN ──(approval approved)──▶ DISETUJUI (selesai)
  │                   │  ▲
  │                   │  │ (resubmit)
  │                   ▼  │
  │                 DITOLAK
  │                   │
  └───────────────────┴──────────────(cancel)──────────▶ DIBATALKAN
```

- **Pembuatan (`DRAFT`)**:
  - Aset yang sudah berstatus `DIHAPUSKAN` ditolak (`409 asset_already_disposed`).
  - Aset yang sedang berstatus `DIPINJAM` ditolak (`422`, `fields.asset_id = "currently_loaned"`).
  - Aset yang sudah memiliki pengajuan penghapusan aktif (`DRAFT` atau `DIAJUKAN`) ditolak (`409 asset_in_active_disposal`).
  - Aset yang sedang berada dalam mutasi aktif (`DRAFT`, `DIAJUKAN`, `DISETUJUI`, `DALAM_PERJALANAN`) ditolak (`422`, `fields.asset_id = "in_active_transfer"`).
- **Pengajuan (`Submit`: `DRAFT` / `DITOLAK` → `DIAJUKAN`)**:
  - Mengirim dokumen bertipe `DISPOSAL` ke mesin persetujuan (`approvals.Store.SubmitTx`) dalam transaksi yang sama.
  - Jika tidak ada aturan persetujuan aktif yang cocok, dikembalikan `409 no_approval_rule`.
- **Pembatalan (`Cancel`: `DRAFT` / `DITOLAK` → `DIBATALKAN`)**:
  - Tidak diizinkan saat `DIAJUKAN`, `DISETUJUI`, atau `DIBATALKAN` (`409 invalid_status`).

---

## 3. Penanganan komponen (`component_action`)

Saat pengajuan disetujui (`OnApprovalDecision` menerima `APPROVED`), transaksi mengubah status aset induk menjadi `DIHAPUSKAN`, mencatat event `STATUS_CHANGED` pada `public.asset_events`, lalu menangani komponen terpasang sesuai `component_action`:

- **`DISPOSE_WITH_PARENT`** (default):
  - Query rekursif (`WITH RECURSIVE`, kedalaman maks. 8) mengumpulkan seluruh komponen turunan (`parent_asset_id`) dari aset induk.
  - Seluruh turunan diperbarui menjadi `status = 'DIHAPUSKAN'` (`version = version + 1`) dan masing-masing menerima event `STATUS_CHANGED` (memuat `disposal_id`, `disposal_no`, `method`, dan `parent_asset_id`).
- **`DETACH_IDLE`**:
  - Seluruh komponen anak langsung (`parent_asset_id = asset_id`) dikunci dengan `FOR NO KEY UPDATE`, lalu dilepas (`parent_asset_id = NULL`, `status = 'IDLE'`, `version = version + 1`).
  - Setiap komponen anak menerima dua event pada `public.asset_events`: `REMOVED` (melepas dari induk) dan `STATUS_CHANGED` (ke `IDLE`).

---

## 4. Integrasi mesin persetujuan (approval hook)

- Saat startup di `backend/cmd/api/main.go`, `disposalStore := disposals.NewStore(database, approvalStore)` memanggil `disposalStore.RegisterApprovalHook()` untuk mendaftarkan `OnApprovalDecision` pada tipe dokumen `DISPOSAL`.
- Pada `Submit`, `approvals.DocumentContext` dikirim dengan:
  - `DocumentType = DISPOSAL`, `DocumentID = disposal.id`, `DocumentRef = disposal_no`
  - `CompanyID`, `SiteID`, `DepartmentID`, `CategoryID` dari aset/pengajuan
  - `Cost`: diambil dari `assets.acquisition_cost`, dengan fallback ke `disposals.proceeds_amount` jika nilai perolehan kosong
  - `RequesterUserID = actor` dan `DocumentOwnerID = &requested_by` (mencegah self-approval)
- Keputusan akhir dari mesin persetujuan berjalan atomik di transaksi yang sama:
  - `APPROVED` → aset (dan komponen sesuai `component_action`) diproses, status penghapusan menjadi `DISETUJUI`, `approved_at = now()`, `completed_at = now()`.
  - `REJECTED` → status menjadi `DITOLAK` (dapat diajukan ulang dengan `Submit`).
  - `CANCELLED` → status kembali ke `DRAFT` dan `current_approval_request_id` dikosongkan.

---

## 5. Redaksi nilai moneter (`asset.cost.read`)

Mengikuti aturan keamanan aset (spec §3.9, Layer 4), setiap respons yang mengembalikan data penghapusan memeriksa izin `asset.cost.read` **per rekaman** terhadap `authz.Record{CompanyIDs: []uuid.UUID{d.CompanyID}, SiteIDs: []uuid.UUID{d.SiteID}, DepartmentID: d.DepartmentID}`:

- Jika pemanggil **memiliki** `asset.cost.read` untuk cakupan rekaman tersebut: field `acquisition_cost` dan `proceeds_amount` disertakan sesuai nilai tersimpan.
- Jika pemanggil **tidak memiliki** `asset.cost.read` untuk cakupan rekaman tersebut: `acquisition_cost` dan `proceeds_amount` diredaksi menjadi `nil` dan dihilangkan dari JSON (`omitempty`), sehingga klien tidak dapat membedakan nilai tersembunyi dari nilai kosong.

---

## 6. Hak akses dan cakupan data

| Operasi | Izin route | Cakupan data (Layer 3) |
|---|---|---|
| Baca (`GET /api/v1/disposals`, `GET /api/v1/disposals/{id}`) | `asset.disposal.request`, `asset.manage`, atau `asset.read` | Gabungan `OR` dari grant `asset.disposal.request`, `asset.manage`, dan `asset.read` atas `disposals.Data("d")` (`company_id`, `site_id`, `department_id`, `requested_by`). |
| Buat (`POST /api/v1/disposals`) | `asset.disposal.request` atau `asset.manage` | Gabungan `OR` dari grant `asset.disposal.request` dan `asset.manage` atas `assets.Data("a")`. |
| Ubah siklus hidup (`submit`, `cancel`) | `asset.disposal.request` atau `asset.manage` | Gabungan `OR` dari grant `asset.disposal.request` dan `asset.manage` atas `disposals.Data("d")`. |

---

## 7. HTTP API (`/api/v1/disposals`)

| Method | Path | Izin route | Keterangan |
|---|---|---|---|
| `GET` | `/api/v1/disposals` | `asset.disposal.request`, `asset.manage`, atau `asset.read` | Daftar penghapusan terpaginasi `{ summary, items, total, limit, offset }`. Filter opsional: `status`, `method`, `site_id`, `asset_id`, `q` (maks. 100 karakter), `limit` (`1..200`, default `50`), `offset` (`0..100000`). |
| `POST` | `/api/v1/disposals` | `asset.disposal.request` atau `asset.manage` | Buat pengajuan penghapusan baru berstatus `DRAFT` (`201`). Body: `{ asset_id, method, component_action?, reason, proceeds_amount?, recipient_name?, disposal_date? }` (`disposal_date` berformat `YYYY-MM-DD`). |
| `GET` | `/api/v1/disposals/{id}` | `asset.disposal.request`, `asset.manage`, atau `asset.read` | Detail satu pengajuan penghapusan (`200`). |
| `POST` | `/api/v1/disposals/{id}/submit` | `asset.disposal.request` atau `asset.manage` | Ajukan penghapusan `DRAFT`/`DITOLAK` ke mesin persetujuan (`{ version }` → `200`). |
| `POST` | `/api/v1/disposals/{id}/cancel` | `asset.disposal.request` atau `asset.manage` | Batalkan penghapusan dari `DRAFT`/`DITOLAK` (`{ version }` → `200`). |

### Pemetaan kode error utama

| Error domain / kondisi | HTTP | Kode `error` |
|---|---|---|
| Parameter query tidak valid (`GET /api/v1/disposals`) | `400` | `invalid_request` (dengan `fields`) |
| JSON tidak valid / field tidak dikenal (`DisallowUnknownFields`) | `400` | `invalid_json` |
| `approvals.ErrSelfApproval` | `403` | `self_approval_forbidden` |
| `ErrNotFound` atau ID path bukan UUID valid / di luar cakupan | `404` | `not_found` |
| `ErrVersionConflict` | `409` | `version_conflict` |
| `ErrInvalidStatus` | `409` | `invalid_status` |
| `ErrNoApprovalRule` | `409` | `no_approval_rule` |
| `ErrAssetAlreadyDisposed` | `409` | `asset_already_disposed` |
| `ErrAssetInActiveDisposal` | `409` | `asset_in_active_disposal` |
| `approvals.ErrAlreadyPending` | `409` | `already_pending` |
| `*disposals.ValidationError` / `ErrValidation` | `422` | `validation_failed` (dengan `fields`) |
| `ErrBusy` | `503` | `busy` (`Retry-After: 1`) |
| `context.Canceled`, `context.DeadlineExceeded` | `503` | `unavailable` |
