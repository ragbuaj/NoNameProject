# Laporan kerusakan (Work Request) & verifikasi supervisor

Acuan: [spec §3.6](spec/asset-management.md), [spec §3.9](spec/asset-management.md), [ADR-0005](adr/0005-object-storage.md), [ADR-0015](adr/0015-rbac-model.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md). Lampiran & object storage: [lampiran-label.md](lampiran-label.md).

Fitur laporan kerusakan (`work_requests`) memungkinkan pelapor mencatat gangguan pada aset beserta foto bukti, lalu supervisor memverifikasi (`VERIFIED`) atau menolak (`REJECTED`) laporan tersebut sebelum ditindaklanjuti ke Work Order.

---

## 1. Skema database (`00018_work_requests.sql`)

Kedua tabel menggunakan `public.enable_tenant_rls(...)` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, dan grant kolom eksplisit ke `app_runtime`.

| Tabel | Fungsi |
|---|---|
| `public.work_requests` | Menyimpan laporan kerusakan (`request_no` format `WR-YYYYMMDD-XXXXXXXX`), referensi aset & cakupan organisasi (`asset_id`, `company_id`, `site_id`, `department_id`), urgensi (`LOW`, `MEDIUM`, `HIGH`, `CRITICAL`), status (`OPEN`, `VERIFIED`, `REJECTED`), keputusan supervisor (`verified_by`, `verified_at`, `verification_note`, `rejection_reason`), tautan `work_order_id`, dan `version` (optimistic locking). |
| `public.work_request_photos` | Menyimpan metadata foto bukti (maksimal 5 foto per laporan, maksimal 10 MiB per file, tipe `image/jpeg`, `image/png`, `image/webp`) dengan status `PENDING` → `READY`. Byte file disimpan di object storage. |

Selain itu, `public.asset_events` diperluas dengan tipe `DAMAGE_REPORTED` yang dicatat dalam transaksi yang sama saat laporan dibuat bersama entri `audit_log` (`work_request.created`, `work_request.verified`, `work_request.rejected`, `work_request_photo.uploaded`).

---

## 2. Alur foto bukti (staging-to-final)

Unggah foto mengikuti pola presigned URL + promosi staging yang sama dengan lampiran aset ([lampiran-label.md](lampiran-label.md)):

1. Klien memanggil `POST /api/v1/work-requests/{id}/photos` dengan `{ file_name, content_type, size }`. Server memvalidasi tipe foto (`image/jpeg`, `image/png`, `image/webp`, <= 10 MiB), membuat baris `PENDING`, dan mengembalikan URL `PUT` ke kunci staging `tenants/{tenant}/work-requests/{request}/photos/{photo}.pending`.
2. Klien mengunggah byte foto langsung ke object storage menggunakan URL tersebut.
3. Klien memanggil `POST /api/v1/work-requests/{id}/photos/{photoId}/complete`. Server memeriksa `Stat` (ukuran, `Content-Type`, dan `ETag`), membaca 512 byte awal (`Head`) untuk verifikasi magic bytes (`attachments.SniffOK`), menyalin ke kunci final `tenants/{tenant}/work-requests/{request}/photos/{photo}` secara kondisional dengan `If-Match: ETag` (mencegah TOCTOU swap → `409 file_changed`), menandai foto `READY`, lalu menghapus objek staging.
4. Pengambilan foto lewat `GET /api/v1/work-requests/{id}/photos/{photoId}/download` hanya mengembalikan presigned `GET` URL berdurasi singkat (`Content-Disposition: inline`) untuk foto berstatus `READY`.

---

## 3. Hak akses & cakupan data

| Operasi | Izin route | Cakupan data |
|---|---|---|
| Buat laporan | `damage_report.create` | Aset target harus berada dalam cakupan `damage_report.create` pemanggil. |
| Daftar / detail laporan & unduh foto | `wo.create`, `wo.read`, atau `damage_report.create` | Gabungan cakupan organisasi/departemen dari `wo.create`/`wo.read` dan laporan milik sendiri (`reported_by = actor`) bila memegang `damage_report.create`. |
| Unggah / selesaikan foto | `damage_report.create` atau `wo.create` | Hanya pada laporan berstatus `OPEN` milik sendiri atau dalam cakupan `wo.create`. |
| Verifikasi / tolak laporan | `wo.create` | Hanya laporan berstatus `OPEN` dalam cakupan `wo.create`; terkunci `FOR UPDATE` (`lock_timeout = 5s`) dengan pengecekan `version`. |

---

## 4. HTTP API (`/api/v1`)

| Method | Path | Izin route | Keterangan |
|---|---|---|---|
| `GET` | `/api/v1/work-requests` | `wo.create`, `wo.read`, `damage_report.create` | Daftar laporan terbaru beserta foto `READY`; filter opsional `status`, `urgency`, `asset_id`, `q`, `limit` (1..200) |
| `POST` | `/api/v1/work-requests` | `damage_report.create` | Buat laporan kerusakan baru (`{ asset_id, title, description?, urgency? }` → `201`) |
| `GET` | `/api/v1/work-requests/{id}` | `wo.create`, `wo.read`, `damage_report.create` | Detail satu laporan beserta foto `READY` |
| `POST` | `/api/v1/work-requests/{id}/verify` | `wo.create` | Verifikasi laporan `OPEN` (`{ version, note? }` → `200`) |
| `POST` | `/api/v1/work-requests/{id}/reject` | `wo.create` | Tolak laporan `OPEN` (`{ version, reason }` → `200`, `reason` wajib) |
| `POST` | `/api/v1/work-requests/{id}/photos` | `damage_report.create`, `wo.create` | Pesan slot foto `PENDING` dan dapatkan presigned upload URL (`201`) |
| `POST` | `/api/v1/work-requests/{id}/photos/{photoId}/complete` | `damage_report.create`, `wo.create` | Verifikasi byte di staging, promosikan ke kunci final, tandai `READY` (`200`) |
| `GET` | `/api/v1/work-requests/{id}/photos/{photoId}/download` | `wo.create`, `wo.read`, `damage_report.create` | Dapatkan presigned download URL (`{ url, method, expires_at }`, `inline`) |

### Pemetaan kode error utama

| Error domain / kondisi | HTTP | Kode `error` |
|---|---|---|
| `*workrequests.ValidationError`, `ErrReasonRequired`, `ErrValidation`, non-photo upload | `422` | `validation_failed` (dengan `fields`) |
| `ErrNotFound` | `404` | `not_found` |
| `ErrForbidden` | `403` | `forbidden` |
| `ErrVersionConflict` | `409` | `version_conflict` |
| `ErrAlreadyDecided` | `409` | `already_decided` |
| `ErrTooManyPhotos` | `409` | `too_many_photos` |
| `storage.ErrPreconditionFailed` saat `complete` | `409` | `file_changed` |
| `ErrBusy` | `503` | `busy` (`Retry-After: 1`) |
| `context.Canceled`, `context.DeadlineExceeded` | `503` | `unavailable` |
