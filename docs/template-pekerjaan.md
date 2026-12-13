# Template Pekerjaan (Job Templates)

Acuan: [spec §3.6](spec/asset-management.md), [ADR-0015](adr/0015-rbac-model.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md). Work Order: [work-order.md](work-order.md).

Fitur Template Pekerjaan (`job_templates`) menyimpan standar pekerjaan perawatan dan perbaikan yang dapat dipakai ulang—termasuk daftar langkah kerja (*checklist*), estimasi suku cadang, daftar peralatan, dan perkiraan durasi—sebagai acuan saat membuat Work Order baru maupun jadwal preventive maintenance.

---

## 1. Skema database (`00021_job_templates.sql`)

Seluruh tabel menggunakan `public.enable_tenant_rls(...)` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, dan grant kolom eksplisit ke `app_runtime`.

| Tabel | Fungsi |
|---|---|
| `public.job_templates` | Header template (`code` unik per tenant, `name`, `description`, `category_id` opsional ke `asset_categories`, `wo_type`, `default_priority`, `estimated_duration_minutes`, `is_active`, `version` untuk optimistic locking, `created_by`). |
| `public.job_template_tasks` | Langkah *checklist* berurutan (`seq`, `title`, `description`). Maksimal `200` item per template. |
| `public.job_template_parts` | Estimasi suku cadang / material (`part_name`, `part_code`, `stock_item_id`, `planned_qty`, `unit`, `unit_cost`, `notes`). Maksimal `200` item per template. |
| `public.job_template_tools` | Daftar peralatan kerja (`tool_name`, `planned_qty`, `notes`). Maksimal `200` item per template. |

Template pekerjaan merupakan data referensi tingkat tenant (tidak dibatasi cakupan company/site/departemen). Setiap perubahan dicatat ke `audit_logs` (`job_template.created`, `job_template.updated`, `job_template.activated`, `job_template.deactivated`).

---

## 2. Integrasi dengan Work Order

- Kolom opsional `job_template_id` pada `public.work_orders` menyimpan referensi template asal saat WO dibuat (`POST /api/v1/work-orders`).
- Server memvalidasi template tersebut ada di tenant yang sama (`409 template_not_found`) dan berstatus aktif (`409 template_inactive`).
- Data rencana kerja WO disalin independen saat pembuatan, sehingga pengeditan atau penonaktifan template di kemudian hari tidak mengubah WO yang sudah terbit.

---

## 3. HTTP API (`/api/v1/job-templates`)

| Method | Path | Izin route | Keterangan |
|---|---|---|---|
| `GET` | `/api/v1/job-templates` | `pm.manage`, `wo.create`, atau `wo.read` | Daftar template terpaginasi (`{ items, total }`). Filter opsional: `search` (atau `q`), `category_id`, `wo_type`, `active_only` (`true`/`false`), `limit` (`1..200`), `offset` (`0..100000`). |
| `POST` | `/api/v1/job-templates` | `pm.manage` | Buat template baru beserta `tasks`, `parts`, dan `tools` (`201`). |
| `GET` | `/api/v1/job-templates/{id}` | `pm.manage`, `wo.create`, atau `wo.read` | Detail template lengkap dengan `tasks`, `parts`, dan `tools` (selalu array `[]`, tidak pernah `null`) (`200`). |
| `PATCH` | `/api/v1/job-templates/{id}` | `pm.manage` | Perbarui header dan ganti seluruh `tasks`, `parts`, `tools` dengan pengecekan `version` (`200`). |
| `POST` | `/api/v1/job-templates/{id}/active` | `pm.manage` | Aktifkan atau nonaktifkan template (`{ version, is_active }` → `200`). |

### Pemetaan kode error utama

| Error domain / kondisi | HTTP | Kode `error` |
|---|---|---|
| Parameter query tidak valid (`GET /api/v1/job-templates`) | `400` | `invalid_request` (dengan `fields`) |
| `*jobtemplates.ValidationError`, `ErrValidation`, slice `> 200` item | `422` | `validation_failed` (dengan `fields`) |
| `ErrNotFound` | `404` | `not_found` |
| `ErrDuplicateCode` | `409` | `duplicate_code` |
| `ErrVersionConflict` | `409` | `version_conflict` |
| `ErrCategoryNotFound` | `409` | `category_not_found` |
| `ErrCategoryInactive` | `409` | `category_inactive` |
| `ErrBusy` | `503` | `busy` (`Retry-After: 1`) |
| `context.Canceled`, `context.DeadlineExceeded` | `503` | `unavailable` |
