# Jadwal Perawatan Preventif (Preventive Maintenance Schedules)

Acuan: [spec §3.6](spec/asset-management.md), [ADR-0015](adr/0015-rbac-model.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md). Template Pekerjaan: [template-pekerjaan.md](template-pekerjaan.md).

Fitur Jadwal Perawatan Preventif (`maintenance_schedules`) mengatur jadwal pemeliharaan berkala untuk satu aset (`ASSET`) maupun satu kategori aset (`CATEGORY`), menggunakan template pekerjaan (`job_templates`) sebagai acuan langkah kerja, suku cadang, dan peralatan.

---

## 1. Skema database (`00024_maintenance_schedules.sql`)

Tabel `public.maintenance_schedules` menggunakan `public.enable_tenant_rls(...)` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, dan grant kolom eksplisit ke `app_runtime`.

| Kolom / Aturan | Keterangan |
|---|---|
| `code`, `name`, `description` | `code` unik per tenant (`<= 64` karakter), `name` (`<= 200`), `description` (`<= 4000`). |
| `target_type` | `ASSET` (`asset_id`, `site_id`, `department_id` terisi; `category_id` `NULL`) atau `CATEGORY` (`category_id` terisi; `asset_id`, `site_id`, `department_id` `NULL`). |
| `job_template_id` | Referensi wajib ke `public.job_templates` yang aktif pada tenant yang sama. |
| `trigger_type` | `TIME_FIXED`, `TIME_FLOATING`, atau `METER`. |
| Kolom pemicu waktu | `interval_value` (`1..3650`), `interval_unit` (`DAY` atau `MONTH`), `lead_days` (`0..365`, default `7`), `anchor_date`, `next_due_date`, `last_completed_at`. |
| Kolom pemicu meter | `meter_id` (wajib untuk `ASSET`, `NULL` untuk `CATEGORY`), `meter_name`, `meter_unit`, `meter_interval` (`numeric(14,2) > 0`), `meter_lead` (`numeric(14,2) >= 0`), `last_meter_value`, `next_due_meter`. |
| Penugasan & status | `priority` (`LOW`, `MEDIUM`, `HIGH`, `CRITICAL`, default `MEDIUM`), `assigned_employee_id` (opsional), `vendor_id` (opsional), `is_active` (default `true`), `version` (optimistic locking), `created_by`. |

Setiap perubahan dicatat ke `audit_log` dengan aksi `pm_schedule.created`, `pm_schedule.updated`, `pm_schedule.activated`, dan `pm_schedule.deactivated`.

---

## 2. Pemicu waktu tetap vs mengambang dan pemicu meter

### Waktu tetap (`TIME_FIXED`)
- Tanggal jatuh tempo berikutnya dihitung dari `anchor_date` (bukan tanggal selesai aktual), sehingga irama jadwal tetap konsisten meski eksekusi terlambat atau lebih cepat.
- Perhitungan `MONTH` melakukan *clamping* akhir bulan berdasarkan tanggal jangkar (mis. `31 Jan` → `28 Feb` → `31 Mar`).
- Status jatuh tempo:
  - `is_overdue`: jadwal aktif dan `next_due_date < CURRENT_DATE`.
  - `is_due_soon`: jadwal aktif dan `CURRENT_DATE <= next_due_date <= CURRENT_DATE + lead_days`.

### Waktu mengambang (`TIME_FLOATING`)
- Tanggal jatuh tempo berikutnya bergantung pada tanggal penyelesaian perawatan terakhir (`last_completed_at` + interval), bukan tanggal jangkar tetap.
- Karena tanggal siklus berikutnya baru diketahui setelah pekerjaan selesai, kalender hanya menampilkan `next_due_date` aktual (tidak memproyeksikan siklus lanjutan).

### Berbasis meter (`METER`)
- Untuk target `ASSET`: `meter_id` wajib merujuk ke `public.asset_meters` milik aset tersebut; `meter_name` dan `meter_unit` disalin dari meter, `last_meter_value` default mengambil pembacaan terakhir (`meter_readings` terbaru, atau `0.00`), dan `next_due_meter = last_meter_value + meter_interval`.
- Respons API memperkaya jadwal meter aset dengan `current_meter_value` (pembacaan terbaru) dan `remaining_meter` (`next_due_meter - current_meter_value`).
- Status jatuh tempo meter aset:
  - `is_overdue`: jadwal aktif dan `current_meter_value >= next_due_meter`.
  - `is_due_soon`: jadwal aktif dan `next_due_meter - meter_lead <= current_meter_value < next_due_meter`.
- Untuk target `CATEGORY`: `meter_id` harus kosong; `meter_name` dan `meter_unit` diisi manual sebagai pola meter kategori.

---

## 3. Proyeksi kalender

Endpoint `GET /api/v1/maintenance-schedules/calendar` mengembalikan daftar kejadian untuk jadwal aktif berbasis waktu (`TIME_FIXED` dan `TIME_FLOATING`) dalam rentang tanggal inklusif `[from, to]` (UTC):

- Default `from` adalah tanggal 1 bulan UTC berjalan dan default `to` adalah hari terakhir bulan UTC berjalan.
- Rentang dibatasi maksimal `93` hari (`to >= from`, `to - from <= 93` hari).
- Untuk `TIME_FIXED`: seluruh tanggal jatuh tempo dalam `[from, to]` diproyeksikan dari `anchor_date` dan `next_due_date` (dibatasi maksimal `100` kemunculan per jadwal). Kemunculan pada `next_due_date` memiliki `is_projected: false`; kemunculan hasil proyeksi berikutnya memiliki `is_projected: true`.
- Untuk `TIME_FLOATING`: hanya menampilkan `next_due_date` bila berada dalam `[from, to]` dengan `is_projected: false`.
- Jadwal `METER` dan jadwal nonaktif tidak ditampilkan pada kalender.
- Hasil diurutkan berdasarkan `date ASC`, `schedule_code ASC`, `schedule_id ASC`.

---

## 4. Hak akses dan cakupan data

- **Baca (`GET`)**: memerlukan `pm.manage` atau `wo.read`.
  - Cakupan baca menggabungkan filter `pm.manage` dan `wo.read` terhadap `site_id` dan `department_id` pada jadwal `ASSET`.
  - Jadwal `CATEGORY` (`site_id`/`department_id` `NULL`) dapat dibaca oleh setiap pengguna yang memiliki izin baca jadwal tidak kosong.
- **Tulis (`POST`, `PATCH`)**: memerlukan `pm.manage`.
  - Untuk jadwal `ASSET`, aset target (dan jadwal eksisting saat `PATCH`) harus berada dalam cakupan `pm.manage` pemanggil; aset berstatus `DIHAPUSKAN` atau `HILANG` ditolak (`422`).
  - Untuk jadwal `CATEGORY`, pemanggil wajib memiliki izin `pm.manage` tingkat tenant (`ScopeTenant` + `DataScopeAll`); izin tingkat site/departemen akan ditolak dengan `403 forbidden`.

---

## 5. HTTP API (`/api/v1/maintenance-schedules`)

| Method | Path | Izin route | Keterangan |
|---|---|---|---|
| `GET` | `/api/v1/maintenance-schedules` | `pm.manage` atau `wo.read` | Daftar jadwal terpaginasi `{ summary, items, total, limit, offset }`. Filter opsional: `q` (atau `search`), `target_type`, `trigger_type`, `asset_id`, `category_id`, `site_id`, `job_template_id`, `is_active` (`true`/`false`), `due_only` (`true`/`false`), `limit` (`1..200`, default `50`), `offset` (`0..100000`). |
| `GET` | `/api/v1/maintenance-schedules/calendar` | `pm.manage` atau `wo.read` | Proyeksi kalender `{ from, to, items }` (format tanggal `YYYY-MM-DD`). Query opsional: `from`, `to` (rentang maks. `93` hari). |
| `POST` | `/api/v1/maintenance-schedules/generate` | `pm.manage` | Jalankan generator WO jatuh tempo secara manual untuk cakupan pemanggil (`200` `{ generated, generated_count, skipped_count, checked_count }`). Idempoten. |
| `POST` | `/api/v1/maintenance-schedules` | `pm.manage` | Buat jadwal perawatan baru (`201`). Tanggal `anchor_date` dan `next_due_date` memakai format `YYYY-MM-DD`. |
| `GET` | `/api/v1/maintenance-schedules/{id}` | `pm.manage` atau `wo.read` | Detail satu jadwal beserta nilai meter terkini (`200`). |
| `PATCH` | `/api/v1/maintenance-schedules/{id}` | `pm.manage` | Perbarui jadwal dengan optimistic locking `version` (`200`). |
| `PATCH` | `/api/v1/maintenance-schedules/{id}/active` | `pm.manage` | Aktifkan atau nonaktifkan jadwal (`{ version, is_active }` → `200`). |

### Pemetaan kode error utama

| Error domain / kondisi | HTTP | Kode `error` |
|---|---|---|
| Parameter query tidak valid (`list` / `calendar`) | `400` | `invalid_request` (dengan `fields`) |
| JSON tidak valid / field tidak dikenal (`DisallowUnknownFields`) | `400` | `invalid_json` |
| `ErrForbidden` (mis. tulis `CATEGORY` tanpa `pm.manage` tenant-wide) | `403` | `forbidden` |
| `ErrNotFound` atau ID path bukan UUID valid | `404` | `not_found` |
| `ErrCodeTaken` | `409` | `code_taken` (dengan `fields.code = "taken"`) |
| `ErrVersionConflict` | `409` | `version_conflict` |
| `*pm.ValidationError` / `ErrValidation` | `422` | `validation_failed` (dengan `fields`) |
| `ErrBusy` | `503` | `busy` (`Retry-After: 1`) |
| `context.Canceled`, `context.DeadlineExceeded` | `503` | `unavailable` |

---

## 6. Generator WO otomatis (River · Issue #30)

- **Migrasi `00025_pm_wo_generator.sql`**:
  - Menambahkan `work_orders.maintenance_schedule_id` (FK komposit ke `maintenance_schedules`) untuk melacak asal jadwal PM pada setiap WO.
  - Membuat tabel `public.pm_generation_runs` ber-RLS dengan constraint `UNIQUE (tenant_id, schedule_id, asset_id, due_key)` sehingga satu jatuh tempo (`date:YYYY-MM-DD` atau `meter:<nilai>`) menghasilkan tepat satu WO secara atomik dan idempoten.
  - Menyediakan fungsi `SECURITY DEFINER` terbatas `public.list_active_pm_tenant_ids()` yang hanya mengembalikan UUID tenant dengan jadwal aktif.
- **Alur River (ADR-0007)**:
  - Job periodik `pm_wo_dispatch` berjalan setiap 1 jam (dijamin berjalan sekali antar instance oleh leader election River) dan mengantrekan job bertenant `pm_wo_generate` (`tenant.Job`, `UniqueOpts{ByArgs: true}`, `MaxAttempts: 5`, timeout 2 menit).
  - Worker `pm_wo_generate` memulihkan konteks tenant (`job.Args.Context(ctx)`), lalu menjalankan `GenerateDueWorkOrders` di dalam transaksi RLS.
- **Pemajuan jadwal**:
  - `TIME_FIXED`: `next_due_date` langsung dimajukan satu interval saat WO dibuat agar ritme kalender tetap.
  - `TIME_FLOATING`: `next_due_date` dipertahankan hingga WO selesai (`SELESAI`), lalu dimajukan dari tanggal penyelesaian (`AdvanceFloatingOnWOCompleteTx`).
  - `METER` (aset): `last_meter_value` diperbarui ke pembacaan terkini dan `next_due_meter` dimajukan melampaui pembacaan tersebut.
