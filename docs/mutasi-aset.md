# Mutasi Aset Antar Site (Cross-Site Asset Transfers)

Acuan: [spec §3.9](spec/asset-management.md), [ADR-0015](adr/0015-rbac-model.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md). Mesin persetujuan: [approval.md](approval.md).

Fitur Mutasi Aset Antar Site (`transfers` dan `transfer_lines`) mengelola pemindahan aset induk (beserta seluruh komponen terpasang dalam hierarkinya) dari satu site asal (`from_site_id`) ke site tujuan (`to_site_id`) dalam perusahaan yang sama, lengkap dengan persetujuan lintas site, pencatatan pengiriman, serah terima di site tujuan, dan riwayat perpindahan aset.

---

## 1. Skema database (`00026_asset_transfers.sql`)

Tabel `public.transfers` dan `public.transfer_lines` menggunakan `public.enable_tenant_rls(...)` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, dan grant eksplisit ke `app_runtime`.

| Tabel / Perubahan | Keterangan |
|---|---|
| `public.transfers` | Header mutasi: `transfer_no` unik per tenant (`MUT-YYYYMMDD-XXXXXXXX`), `company_id`, `from_site_id`, `to_site_id` (`from_site_id <> to_site_id`), `to_location_id`, `to_department_id` (opsional), `to_custodian_employee_id` (opsional), `department_id` (diambil dari aset pertama), `status`, `reason`, `shipping_ref`, `handover_notes`, `current_approval_request_id`, jejak waktu/aktor (`requested_by`, `submitted_at`, `approved_at`, `shipped_at`, `shipped_by`, `received_at`, `received_by`), serta `version` (optimistic locking). |
| `public.transfer_lines` | Daftar aset dalam satu mutasi (maks. `50` baris, unik per `(transfer_id, asset_id)`): menyimpan snapshot asal (`from_location_id`, `from_department_id`, `from_custodian_employee_id`), kondisi saat kirim (`shipped_condition_id`), kondisi saat terima (`received_condition_id`), dan `notes`. |
| `public.approval_requests.destination_site_id` | Kolom opsional ber-FK ke `public.sites` untuk menyimpan site tujuan dokumen lintas site (seperti `TRANSFER`). |
| `public.approval_rule_steps.site_mode` | Menambahkan mode `DESTINATION_SITE` di samping `DOCUMENT_SITE`, `PARENT_SITE`, dan `SPECIFIC_SITE`. |
| `public.assets.assets_parent_fk` | Diubah menjadi `DEFERRABLE INITIALLY DEFERRED` agar pembaruan `site_id` pada aset induk dan seluruh komponen turunannya dalam satu transaksi serah terima tetap menjaga integritas lintas site. |

Setiap perubahan status dicatat ke `audit_log` dengan aksi `transfer.created`, `transfer.submitted`, `transfer.approved`, `transfer.rejected`, `transfer.approval_cancelled`, `transfer.shipped`, `transfer.received`, dan `transfer.cancelled`.

---

## 2. Siklus hidup mutasi

```
DRAFT ──(submit)──▶ DIAJUKAN ──(approval approved)──▶ DISETUJUI ──(ship)──▶ DALAM_PERJALANAN ──(receive)──▶ DITERIMA
  │                   │  ▲                                │
  │                   │  │ (resubmit)                     │
  │                   ▼  │                                │
  │                 DITOLAK ──────────────────────────────┤
  │                   │                                   │
  └───────────────────┴──────────────(cancel)─────────────┴──▶ DIBATALKAN
```

- **Pembuatan (`DRAFT`)**:
  - Hanya aset induk (`parent_asset_id IS NULL`) yang dapat dimasukkan ke daftar mutasi; komponen ikut berpindah otomatis bersama induknya.
  - Aset berstatus `HILANG`, `DIHAPUSKAN`, atau `DIPINJAM` ditolak (`422`).
  - Seluruh aset dalam satu mutasi harus berasal dari `company_id` dan `site_id` yang sama, berbeda dari `to_site_id` (`ErrSameSite` → `422`), dan tidak sedang berada pada mutasi aktif (`DRAFT`, `DIAJUKAN`, `DISETUJUI`, `DALAM_PERJALANAN` → `409 asset_in_active_transfer`).
  - `to_site_id`, `to_location_id`, `to_department_id`, dan `to_custodian_employee_id` harus aktif dan konsisten dengan `company_id` / `to_site_id`.
- **Pengajuan (`Submit`: `DRAFT` / `DITOLAK` → `DIAJUKAN`)**:
  - Mengirim dokumen bertipe `TRANSFER` ke mesin persetujuan (`approvals.Store.SubmitTx`) dalam transaksi yang sama.
  - Jika tidak ada aturan persetujuan aktif yang cocok, dikembalikan `409 no_approval_rule`.
- **Pengiriman (`Ship`: `DISETUJUI` → `DALAM_PERJALANAN`)**:
  - Mencatat `shipping_ref` (mis. nomor surat jalan) dan `shipped_condition_id` per baris aset.
  - Aset **tetap berada di site asal** hingga serah terima dikonfirmasi di site tujuan.
- **Serah terima (`Receive`: `DALAM_PERJALANAN` → `DITERIMA`)**:
  - Mencatat `handover_notes`, `received_condition_id`, dan catatan baris, lalu memindahkan seluruh aset dan komponen turunannya secara atomik.
- **Pembatalan (`Cancel`: `DRAFT` / `DITOLAK` / `DISETUJUI` → `DIBATALKAN`)**:
  - Tidak diizinkan saat `DIAJUKAN`, `DALAM_PERJALANAN`, `DITERIMA`, atau `DIBATALKAN` (`409 invalid_status`).

---

## 3. Persetujuan lintas site (`DOCUMENT_SITE` → `DESTINATION_SITE`)

- Saat `Submit`, `transfers.Store` mengirim `approvals.DocumentContext` dengan:
  - `DocumentType = TRANSFER`
  - `SiteID = from_site_id` (site asal)
  - `DestinationSiteID = &to_site_id` (site tujuan)
  - `RequesterUserID = actor` dan `DocumentOwnerID = &requested_by` (keduanya dikecualikan dari daftar approver untuk mencegah self-approval).
- Aturan persetujuan untuk `TRANSFER` dapat merangkai langkah peran lintas site, misalnya:
  - Langkah 1: `approver_type = ROLE`, `site_mode = DOCUMENT_SITE` (kepala/manajer site asal).
  - Langkah 2: `approver_type = ROLE`, `site_mode = DESTINATION_SITE` (kepala/manajer site tujuan, diselesaikan terhadap `approval_requests.destination_site_id`).
- `transferStore.RegisterApprovalHook()` mendaftarkan `OnApprovalDecision` pada `approvals.Store` sehingga keputusan akhir mesin persetujuan berjalan atomik di transaksi yang sama:
  - `APPROVED` → status mutasi menjadi `DISETUJUI` (`approved_at = now()`).
  - `REJECTED` → status mutasi menjadi `DITOLAK` (dapat diajukan ulang melalui `Submit`).
  - `CANCELLED` → status mutasi kembali ke `DRAFT` dan `current_approval_request_id` dikosongkan.
- Respons API permintaan persetujuan (`/api/v1/approvals/requests`, `/api/v1/approvals/inbox`) menyertakan field `destination_site_id`.

---

## 4. Perpindahan subtree atomik dan event `MOVED`

Pada `Receive`:
1. Transaksi mengambil kunci perubahan aset tenant (`public.assets_lock_for_change(public.current_tenant_id())`) dan mengunci baris mutasi (`FOR NO KEY UPDATE`).
2. Untuk setiap aset pada `transfer_lines`, query rekursif (`WITH RECURSIVE`, kedalaman maks. 8) mengumpulkan aset induk (`depth = 0`) beserta seluruh komponen turunannya (`parent_asset_id`).
3. Seluruh node dalam subtree diperbarui serentak dalam satu `UPDATE public.assets`:
   - `site_id` → `to_site_id`
   - `location_id` → `to_location_id`
   - `department_id` → `to_department_id` (jika diisi; jika `NULL`, mempertahankan departemen sebelumnya)
   - `custodian_employee_id` → `to_custodian_employee_id` (jika diisi; jika `NULL`, mempertahankan kustodian sebelumnya)
   - `condition_id` → `received_condition_id` (khusus aset induk pada baris mutasi jika diisi)
   - `version = version + 1`, `updated_at = now()`
4. Untuk setiap node yang berpindah, dicatat event riwayat pada `public.asset_events`:
   - **`MOVED`** (wajib untuk induk dan seluruh komponen): memuat `from_site_id`, `to_site_id`, `from_location_id`, `to_location_id`, `transfer_id`, `transfer_no`.
   - **`CUSTODIAN_CHANGED`** (jika `to_custodian_employee_id` diisi dan berbeda dari kustodian sebelumnya).
   - **`CONDITION_CHANGED`** (pada aset induk jika `received_condition_id` diisi dan berbeda dari kondisi sebelumnya).

---

## 5. Hak akses dan cakupan data

| Operasi | Izin route | Cakupan data (Layer 3) |
|---|---|---|
| Baca (`GET /api/v1/transfers`, `GET /api/v1/transfers/{id}`) | `asset.transfer.request`, `asset.manage`, atau `asset.read` | `transfers.Data("t")`: terlihat jika grant mencakup `from_site_id` **atau** `to_site_id` (serta perusahaan/departemen/pemilik sesuai grant). |
| Buat (`POST /api/v1/transfers`) | `asset.transfer.request` atau `asset.manage` | `assets.Data("a")`: setiap aset yang dimutasi harus berada dalam cakupan izin pemanggil di site asal. |
| Aksi site asal (`submit`, `ship`, `cancel`) | `asset.transfer.request` atau `asset.manage` | `transfers.OriginData("t")`: hanya pemanggil yang cakupannya meliputi `from_site_id`. |
| Aksi site tujuan (`receive`) | `asset.transfer.request` atau `asset.manage` | `transfers.DestinationData("t")`: hanya pemanggil yang cakupannya meliputi `to_site_id`. |

---

## 6. HTTP API (`/api/v1/transfers`)

| Method | Path | Izin route | Keterangan |
|---|---|---|---|
| `GET` | `/api/v1/transfers` | `asset.transfer.request`, `asset.manage`, atau `asset.read` | Daftar mutasi terpaginasi `{ summary, items, total, limit, offset }`. Filter opsional: `status`, `from_site_id`, `to_site_id`, `site_id`, `direction` (`incoming`\|`outgoing`, wajib bersama `site_id`), `q` (maks. 100 karakter), `limit` (`1..200`, default `50`), `offset` (`0..100000`). |
| `POST` | `/api/v1/transfers` | `asset.transfer.request` atau `asset.manage` | Buat mutasi baru berstatus `DRAFT` (`201`). Body: `{ to_site_id, to_location_id, to_department_id?, to_custodian_employee_id?, reason, lines: [{ asset_id, notes? }] }`. |
| `GET` | `/api/v1/transfers/{id}` | `asset.transfer.request`, `asset.manage`, atau `asset.read` | Detail mutasi beserta seluruh `lines` (`200`). |
| `POST` | `/api/v1/transfers/{id}/submit` | `asset.transfer.request` atau `asset.manage` | Ajukan mutasi `DRAFT`/`DITOLAK` ke mesin persetujuan (`{ version }` → `200`). |
| `POST` | `/api/v1/transfers/{id}/ship` | `asset.transfer.request` atau `asset.manage` | Tandai mutasi `DISETUJUI` sebagai `DALAM_PERJALANAN` (`{ version, shipping_ref?, line_conditions?: [{ asset_id, shipped_condition_id? }] }` → `200`). |
| `POST` | `/api/v1/transfers/{id}/receive` | `asset.transfer.request` atau `asset.manage` | Terima mutasi `DALAM_PERJALANAN` di site tujuan dan pindahkan seluruh subtree aset (`{ version, handover_notes?, line_conditions?: [{ asset_id, received_condition_id?, notes? }] }` → `200`). |
| `POST` | `/api/v1/transfers/{id}/cancel` | `asset.transfer.request` atau `asset.manage` | Batalkan mutasi dari `DRAFT`/`DITOLAK`/`DISETUJUI` (`{ version }` → `200`). |

### Pemetaan kode error utama

| Error domain / kondisi | HTTP | Kode `error` |
|---|---|---|
| Parameter query tidak valid (`GET /api/v1/transfers`) | `400` | `invalid_request` (dengan `fields`) |
| JSON tidak valid / field tidak dikenal (`DisallowUnknownFields`) | `400` | `invalid_json` |
| `ErrNotFound` atau ID path bukan UUID valid / di luar cakupan | `404` | `not_found` |
| `ErrVersionConflict` | `409` | `version_conflict` |
| `ErrInvalidStatus` | `409` | `invalid_status` |
| `ErrNoApprovalRule` | `409` | `no_approval_rule` |
| `ErrAssetInActiveTransfer` | `409` | `asset_in_active_transfer` |
| `*transfers.ValidationError` / `ErrValidation` | `422` | `validation_failed` (dengan `fields`) |
| `ErrSameSite` | `422` | `validation_failed` (`fields.to_site_id = "same_site"`) |
| `ErrBusy` | `503` | `busy` (`Retry-After: 1`) |
| `context.Canceled`, `context.DeadlineExceeded` | `503` | `unavailable` |
