# Work Order: state machine, rencana kerja, dan approval

Acuan: [spec §3.6](spec/asset-management.md), [spec §3.9](spec/asset-management.md), [ADR-0007](adr/0007-background-jobs-river.md), [ADR-0009](adr/0009-approval-snapshot.md), [ADR-0015](adr/0015-rbac-model.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md). Engine approval: [approval.md](approval.md). Laporan kerusakan: [laporan-kerusakan.md](laporan-kerusakan.md).

Fitur Work Order (`work_orders`) mengelola siklus hidup pekerjaan perawatan dan perbaikan aset mulai dari penyusunan rencana kerja (daftar tugas, suku cadang, peralatan, dan tenaga kerja), persetujuan berjenjang melalui engine approval, penjadwalan, eksekusi, penundaan dengan batas waktu otomatis, hingga penutupan.

---

## 1. Skema database (`00019_work_orders.sql`)

Seluruh tabel menggunakan `public.enable_tenant_rls(...)` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, dan grant kolom eksplisit ke `app_runtime`.

| Tabel | Fungsi |
|---|---|
| `public.work_orders` | Header Work Order (`wo_no` format `WO-YYYYMMDD-XXXXXXXX`), tautan opsional ke `work_requests` (`VERIFIED` dan unik per WR), referensi aset & cakupan organisasi (`asset_id`, `company_id`, `site_id`, `department_id`), tipe (`REPAIR`, `MAINTENANCE`, `INSPECTION`, `CALIBRATION`), prioritas (`LOW`, `MEDIUM`, `HIGH`, `CRITICAL`), status, pelaksana (`INTERNAL` dengan `assigned_employee_id` atau `VENDOR` dengan `vendor_id` ber-role `SERVICE`), jadwal, estimasi biaya, snapshot biaya/hash rencana yang disetujui (`approved_estimated_cost`, `approved_plan_hash`), referensi `current_approval_request_id`, atribut tunda (`hold_reason`, `hold_timeout_hours`, `hold_due_at`, `hold_escalated_at`, `hold_seq`), dan `version` (optimistic locking). |
| `public.wo_tasks` | Checklist langkah kerja berurutan (`seq`, `title`, `description`, `is_completed`, `completed_by`, `completed_at`). |
| `public.wo_parts` | Rencana suku cadang / material (`part_name`, `part_code`, `stock_item_id`, `asset_component_id`, `planned_qty`, `unit`, `unit_cost`, `notes`). |
| `public.wo_tools` | Rencana peralatan (`tool_name`, `tool_asset_id`, `planned_qty`, `notes`). |
| `public.wo_labor` | Rencana alokasi tenaga kerja (`employee_id`, `role_label`, `planned_minutes`, `hourly_rate`, `notes`). |
| `public.wo_status_history` | Riwayat transisi status append-only (`from_status`, `to_status`, `actor_user_id`, `reason`, `created_at`). |

---

## 2. State machine siklus hidup

```mermaid
stateDiagram-v2
    [*] --> DRAFT: Create
    DRAFT --> MENUNGGU_APPROVAL: Submit (wo.create)
    MENUNGGU_APPROVAL --> DISETUJUI: Approval APPROVED (hook)
    MENUNGGU_APPROVAL --> DRAFT: Approval REJECTED (hook)
    DISETUJUI --> DIJADWALKAN: Transition (wo.create)
    DISETUJUI --> MENUNGGU_APPROVAL: UpdatePlan perubahan material
    DIJADWALKAN --> DIKERJAKAN: Transition (wo.execute)
    DIJADWALKAN --> MENUNGGU_APPROVAL: UpdatePlan perubahan material
    DIKERJAKAN --> DITUNDA: Transition + reason (wo.execute)
    DIKERJAKAN --> SELESAI: Transition (wo.execute)
    DITUNDA --> DIKERJAKAN: Transition (wo.execute)
    SELESAI --> DITUTUP: Transition (wo.create)
    DITUTUP --> [*]
```

Transisi yang dikendalikan engine approval (`DRAFT → MENUNGGU_APPROVAL`, `MENUNGGU_APPROVAL → DISETUJUI`, `MENUNGGU_APPROVAL → DRAFT`) tidak dapat dipicu melalui endpoint `transition` dan akan ditolak dengan `409 approval_controlled`.

---

## 3. Integrasi approval & re-approval perubahan material

1. **Pengajuan (`POST /api/v1/work-orders/{id}/submit`)**: memindahkan WO dari `DRAFT` ke `MENUNGGU_APPROVAL` dan memanggil `approvals.Store.SubmitTx` untuk `document_type = WORK_ORDER` di dalam transaksi database yang sama (termasuk `company_id`, `site_id`, `department_id`, `category_id` aset, `estimated_cost`, dan `priority`).
2. **Decision hook (`OnApprovalDecision`)**: terdaftar di `backend/cmd/api/main.go` lewat `woStore.RegisterApprovalHook()`.
   - Saat permintaan approval berstatus `APPROVED`, hook memindahkan WO ke `DISETUJUI`, menyimpan baseline `approved_estimated_cost` dan `approved_plan_hash`, mencatat riwayat status, dan menulis audit `work_order.approved`.
   - Saat berstatus `REJECTED`, hook mengembalikan WO ke `DRAFT` agar rencana dapat diperbaiki lalu diajukan ulang.
3. **Perubahan material pasca-approval (`PATCH /api/v1/work-orders/{id}`)**:
   - Pengeditan rencana kerja diizinkan pada status `DRAFT`, `DISETUJUI`, dan `DIJADWALKAN`.
   - Pada status `DISETUJUI` atau `DIJADWALKAN`, `IsMaterialChange` membandingkan rencana sebelum dan sesudah edit. Perubahan dianggap material bila terjadi:
     - Kenaikan `estimated_cost` melewati baseline `approved_estimated_cost`;
     - Kenaikan tingkat `priority`;
     - Perubahan `executor_type` atau `vendor_id`;
     - Penambahan item baru atau kenaikan kuantitas / biaya / menit pada `parts`, `tools`, atau `labor`.
   - Jika material, WO otomatis kembali ke `MENUNGGU_APPROVAL`, mengajukan putaran approval baru dalam transaksi yang sama, dan mengembalikan `reapproval_triggered: true`.

---

## 4. Eskalasi hold timeout via River (ADR-0007)

Saat WO berpindah ke `DITUNDA`:
- `reason` wajib diisi (jika kosong → `400 reason_required`).
- Server mencatat `hold_timeout_hours` (default `48` jam, maksimal `720` jam), menghitung `hold_due_at`, menaikkan `hold_seq`, dan mengantrekan job River `wo_hold_timeout` pada `ScheduledAt = hold_due_at` dengan `tenant.Job` dan `UniqueOpts{ByArgs: true}` di dalam transaksi yang sama.
- Worker `wo_hold_timeout` (didaftarkan via `workorders.RegisterWorkers` di `backend/cmd/api/main.go`) menjalankan `ProcessHoldTimeout` secara idempoten: jika WO masih `DITUNDA` pada `hold_seq` yang sama dan `hold_escalated_at` masih kosong, worker mengisi `hold_escalated_at = now()`, menaikkan `version`, dan mencatat audit `work_order.hold_escalated`.
- Jika WO sudah dilanjutkan (`DIKERJAKAN`) sebelum jatuh tempo, `hold_due_at` dibersihkan dan job yang tiba kemudian menjadi no-op.

---

## 5. Work Order Darurat (Emergency WO) & Approval Retroaktif (`00020_emergency_work_orders.sql`)

Untuk kondisi kritis yang membutuhkan tindakan segera tanpa menunggu persetujuan awal:

1. **Pembuatan darurat (`POST /api/v1/work-orders` dengan `is_emergency: true`)**:
   - Wajib menyertakan `emergency_reason` (1..1000 karakter). Pada WO normal (`is_emergency: false`), `emergency_reason` harus kosong.
   - WO darurat langsung dimulai pada status operasional `DIKERJAKAN` (melewati `DRAFT`, `MENUNGGU_APPROVAL`, `DISETUJUI`, `DIJADWALKAN`) dengan `retroactive_approval_status = REQUIRED`.
   - Riwayat status awal mencatat `NULL → DIKERJAKAN` dengan `reason = emergency_reason`, dan audit mencatat `work_order.emergency_created`.
   - Constraint database `work_orders_emergency_shape_check` dan `work_orders_emergency_close_check` menjaga konsistensi bentuk data serta melarang status `DITUTUP` sebelum `retroactive_approval_status = APPROVED`.

2. **Pembaruan rencana & pengajuan approval retroaktif**:
   - Selama WO darurat berada pada status `DIKERJAKAN`, `DITUNDA`, atau `SELESAI` dan `retroactive_approval_status` bernilai `REQUIRED` atau `REJECTED`, pengguna dengan `wo.create` dapat melengkapi/memperbarui rencana kerja (`PATCH /api/v1/work-orders/{id}`) tanpa mengubah status operasional atau memicu re-approval `WORK_ORDER`.
   - Pengajuan approval retroaktif dilakukan lewat `POST /api/v1/work-orders/{id}/submit`: memanggil `approvals.Store.SubmitTx` dengan `document_type = EMERGENCY_WO` (menggunakan advisory lock `approval_submit:<tenant>:EMERGENCY_WO:<id>`), memindahkan `retroactive_approval_status` ke `PENDING`, mencatat `retroactive_submitted_at`, dan mempertahankan status operasional WO.
   - Hook `OnApprovalDecision` terdaftar untuk `WORK_ORDER` dan `EMERGENCY_WO`:
     - `APPROVED`: mengubah `retroactive_approval_status → APPROVED`, mengisi `retroactive_approved_at`, menyimpan snapshot `approved_estimated_cost` dan `approved_plan_hash`, serta menulis audit `work_order.retroactive_approved`.
     - `REJECTED`: mengubah `retroactive_approval_status → REJECTED` dan membersihkan snapshot baseline agar rencana dapat diperbaiki dan diajukan ulang (`work_order.retroactive_rejected`).
     - `CANCELLED`: mengembalikan `retroactive_approval_status → REQUIRED` (`work_order.retroactive_cancelled`).
   - Pertahanan *self-approval* menolak persetujuan/penolakan oleh pembuat WO (`approvals.ErrSelfApproval`).

3. **Penutupan & Laporan Audit WO Darurat**:
   - Transisi `SELESAI → DITUTUP` pada WO darurat ditolak dengan `409 retroactive_approval_required` apabila `retroactive_approval_status` belum `APPROVED`.
   - Endpoint `GET /api/v1/work-orders/emergency-report` (`wo.read`, terikat cakupan data `workorders.Data("w")`) menyajikan ringkasan agregat (`summary`: total darurat, total seluruh WO, rasio persentase, rincian status retroaktif), pemecahan per lokasi (`by_site`, diurutkan `emergency_count DESC, site_name ASC`), dan daftar WO darurat terpaginasi (`items`, `total`) dengan filter `site_id`, `from`, `to` (RFC3339), `retroactive_approval_status`, `limit`, dan `offset`.

---

## 6. Eksekusi Work Order di lapangan

Saat WO berada pada status `DIKERJAKAN`, teknisi (dengan izin `wo.execute` pada cakupan `workorders.Data("w")`) mencatat realisasi pekerjaan secara bertahap:

1. **Checklist tugas (`PATCH /api/v1/work-orders/{id}/tasks/{taskId}`)**: menandai langkah kerja selesai/belum selesai (`is_completed`), mencatat `completed_by` & `completed_at`, dan menaikkan `version` WO.
2. **Realisasi suku cadang & komponen (`POST /api/v1/work-orders/{id}/parts/actual`)**: memperbarui `actual_qty` pada baris `wo_parts` yang ada (`part_id`) atau menambahkan suku cadang tak terencana. Bila `asset_component_id` dan `component_action` (`INSTALL` / `REMOVE`) diisi, transaksi memperbarui `parent_asset_id` aset komponen secara atomik serta menulis event `INSTALLED`/`REMOVED` pada aset komponen dan aset induk (dengan `component_event_recorded = true` agar idempoten).
3. **Realisasi tenaga kerja & timer (`POST /api/v1/work-orders/{id}/labor/actual`, `POST /api/v1/work-orders/{id}/labor/timer`)**: mencatat `actual_minutes` secara manual atau menjalankan timer `START` / `PAUSE` (saat `PAUSE`, durasi sejak `timer_started_at` dibulatkan ke menit dengan minimal 1 menit dan ditambahkan ke `actual_minutes`).
4. **Foto bukti sebelum/sesudah (`BEFORE` / `AFTER`, maks. 10 foto/WO, maks. 10 MiB/foto)**:
   - `POST /api/v1/work-orders/{id}/photos/upload` membuat baris `wo_photos` berstatus `PENDING` dan mengembalikan URL PUT bertanda tangan (`upload_url`, `expires_in`) ke staging key (`tenants/{tenant}/work-orders/{woId}/photos/{photoId}.pending`, diverifikasi dengan `storage.CheckKey`).
   - Setelah klien mengunggah langsung ke object storage, klien memanggil `POST /api/v1/work-orders/{id}/photos/{photoId}/complete`. Server memverifikasi `Stat` (ukuran & `content_type`), membaca 512 byte pertama dengan `If-Match` ETag (`Head`) dan memeriksa magic bytes (`image/jpeg`, `image/png`, `image/webp`), menyalin secara server-side (`Copy` dengan `If-Match` ETag) ke final key (`tenants/{tenant}/work-orders/{woId}/photos/{photoId}`), mengubah status menjadi `READY`, lalu menghapus objek staging. Jika validasi gagal, objek staging dan baris `PENDING` dibersihkan otomatis.
   - `GET /api/v1/work-orders/{id}/photos/{photoId}/download` (`wo.read`) menandatangani URL GET berumur pendek (`url`, `expires_in`) hanya untuk foto berstatus `READY`.
5. **Klasifikasi kerusakan, kondisi pasca-kerja & catatan (`PATCH /api/v1/work-orders/{id}/execution`)**: menyimpan `failure_symptom_id` → `failure_cause_id` → `failure_action_id` (hierarki `SYMPTOM`/`CAUSE`/`ACTION` aktif), `post_work_condition_id` (kondisi aset aktif), dan `completion_notes` dengan optimistic locking (`version`).
6. **Gerbang penyelesaian (`DIKERJAKAN → SELESAI`)**: transisi ke `SELESAI` memverifikasi bahwa (a) seluruh checklist tugas selesai (`tasks_incomplete`), (b) tidak ada timer tenaga kerja yang masih berjalan (`timer_running`), dan (c) `post_work_condition_id` telah diisi (`condition_required`). Jika ada syarat yang belum terpenuhi, server menolak dengan `409` `{ "error": "completion_requirements_unmet", "reasons": [...] }`. Jika terpenuhi, kondisi aset diperbarui dan event `CONDITION_CHANGED` dicatat bila kondisi berubah.

---

## 7. Reservasi & Peminjaman Alat (`wo_tools`)

Peralatan kerja berstatus aset alat (`assets.is_tool = true`) pada Work Order mengikuti siklus hidup reservasi dan peminjaman:

`RENCANA` → `DIPESAN` (reservasi jadwal) → `DIPINJAM` (serah terima/checkout) → `DIKEMBALIKAN` (pengembalian), atau `DIPESAN` → `DIBATALKAN` (pembatalan reservasi).

1. **Pencegahan bentrok jadwal di PostgreSQL**:
   - Exclusion constraint `wo_tools_no_overlap_excl` (menggunakan `btree_gist` pada `(tenant_id, tool_asset_id, tstzrange(reserved_from, reserved_until, '[)')) WHERE status IN ('DIPESAN', 'DIPINJAM')`) menolak pemesanan tumpang tindih untuk aset alat yang sama secara atomik (`409 tool_reservation_conflict`).
   - Partial unique index `wo_tools_active_loan_uniq` memastikan satu aset alat hanya dapat berstatus `DIPINJAM` pada satu baris `wo_tools` dalam satu waktu (`409 tool_already_loaned`).
2. **Sinkronisasi status & kondisi aset alat**:
   - **Reservasi (`POST /api/v1/work-orders/{id}/tools/reserve`)**: membuat baris `wo_tools` baru (`201`) atau memutakhirkan baris `RENCANA` yang sudah ada (`tool_id` → `200`) menjadi `DIPESAN` untuk rentang `[reserved_from, reserved_until)` pada WO selain `SELESAI`/`DITUTUP`.
   - **Pembatalan (`POST /api/v1/work-orders/{id}/tools/{toolId}/cancel`)**: memindahkan `DIPESAN` → `DIBATALKAN` sehingga slot jadwal langsung bebas.
   - **Checkout (`POST /api/v1/work-orders/{id}/tools/{toolId}/checkout`)**: diizinkan saat WO berstatus `DIJADWALKAN`, `DIKERJAKAN`, atau `DITUNDA`; menyimpan `previous_asset_status`, memindahkan `wo_tools` dan aset alat ke `DIPINJAM`, serta mencatat event `STATUS_CHANGED` pada riwayat aset.
   - **Pengembalian (`POST /api/v1/work-orders/{id}/tools/{toolId}/return`)**: diizinkan pada seluruh status WO (termasuk `SELESAI` dan `DITUTUP`), memindahkan `wo_tools` ke `DIKEMBALIKAN`, memulihkan status aset alat ke `previous_asset_status`, memperbarui kondisi aset bila `return_condition_id` diisi, dan mencatat event `STATUS_CHANGED` (serta `CONDITION_CHANGED` bila berubah).
3. **Pemantauan & jadwal alat**:
   - `GET /api/v1/work-orders/tools/loans` (`wo.read`, terikat cakupan `workorders.Data("wo")`) menyajikan ringkasan aktif (`total_loaned`, `total_overdue`, `total_reserved`) dan daftar peminjaman/reservasi terpaginasi dengan indikator `is_overdue`.
   - `GET /api/v1/work-orders/tools/{toolAssetId}/schedule` (`wo.read`, `wo.create`, atau `wo.execute`) mengembalikan slot aktif (`DIPESAN`, `DIPINJAM`) suatu aset alat pada rentang `[from, to]`.

---

## 8. HTTP API (`/api/v1/work-orders`)

| Method | Path | Izin route | Cakupan data & keterangan |
|---|---|---|---|
| `GET` | `/api/v1/work-orders` | `wo.read` | Daftar WO dalam cakupan `wo.read`; filter opsional `status`, `priority`, `wo_type`, `executor_type`, `asset_id`, `site_id`, `work_request_id`, `assigned_employee_id`, `vendor_id`, `is_emergency`, `retroactive_approval_status`, `search` (atau `q`), `limit` (1..200), `offset`. Mengembalikan `{ items, total }`. |
| `GET` | `/api/v1/work-orders/emergency-report` | `wo.read` | Laporan audit WO darurat dalam cakupan `wo.read`; filter opsional `site_id`, `from`, `to` (RFC3339), `retroactive_approval_status`, `limit` (1..200), `offset`. Mengembalikan `{ summary, by_site, items, total }`. |
| `GET` | `/api/v1/work-orders/tools/loans` | `wo.read` | Daftar peminjaman/reservasi alat dalam cakupan `wo.read`; filter opsional `status` (default `DIPINJAM`; `ALL` untuk seluruh status aktif), `tool_asset_id`, `site_id`, `overdue_only` (`true`\|`false`), `q`, `limit` (1..200), `offset`. Mengembalikan `{ summary, items, total, limit, offset }`. |
| `GET` | `/api/v1/work-orders/tools/{toolAssetId}/schedule` | `wo.read`, `wo.create`, atau `wo.execute` | Jadwal reservasi & peminjaman aktif (`DIPESAN`, `DIPINJAM`) untuk suatu aset alat; filter opsional `from`, `to` (RFC3339, `to > from`). Mengembalikan `{ items }`. |
| `POST` | `/api/v1/work-orders` | `wo.create` | Buat WO baru (`DRAFT` untuk normal, atau `DIKERJAKAN` + `retroactive_approval_status = REQUIRED` jika `is_emergency: true` dengan `emergency_reason`) beserta rencana kerja (`tasks`, `parts`, `tools`, `labor`) dan opsional `job_template_id` (lihat [template-pekerjaan.md](template-pekerjaan.md)). Aset target harus dalam cakupan `wo.create` (`201`). |
| `GET` | `/api/v1/work-orders/{id}` | `wo.read` | Detail WO lengkap termasuk `allowed_transitions`, `tasks`, `parts`, `tools`, `labor`, `photos`, dan `status_history` (`200`). |
| `PATCH` | `/api/v1/work-orders/{id}` | `wo.create` | Perbarui header & rencana kerja dengan cek `version`. Mengembalikan `{ work_order, reapproval_triggered }` (`200`). |
| `POST` | `/api/v1/work-orders/{id}/submit` | `wo.create` | Ajukan WO `DRAFT` ke `MENUNGGU_APPROVAL` (`WORK_ORDER`), atau ajukan approval retroaktif (`EMERGENCY_WO`) untuk WO darurat berstatus `REQUIRED`/`REJECTED` (`{ version }` → `200`). |
| `POST` | `/api/v1/work-orders/{id}/transition` | `wo.create` atau `wo.execute` | Pindahkan status (`{ target_status, version, reason?, scheduled_start?, scheduled_end?, hold_timeout_hours? }` → `200`). `DIJADWALKAN` & `DITUTUP` memerlukan `wo.create`; `DIKERJAKAN`, `DITUNDA`, & `SELESAI` memerlukan `wo.execute`. |
| `PATCH` | `/api/v1/work-orders/{id}/tasks/{taskId}` | `wo.execute` | Ubah status checklist tugas (`{ is_completed }` → `200 { task, version }`). |
| `POST` | `/api/v1/work-orders/{id}/parts/actual` | `wo.execute` | Catat pemakaian suku cadang aktual / tak terencana serta aksi komponen opsional (`{ part_id?, part_name?, part_code?, asset_component_id?, actual_qty, unit?, unit_cost?, component_action?, notes? }` → `200 { part, version }`). |
| `POST` | `/api/v1/work-orders/{id}/labor/actual` | `wo.execute` | Catat menit kerja aktual secara manual (`{ labor_id?, employee_id?, role_label?, actual_minutes, hourly_rate?, notes? }` → `200 { labor, version }`). |
| `POST` | `/api/v1/work-orders/{id}/labor/timer` | `wo.execute` | Mulai atau jeda timer tenaga kerja (`{ action: "START"\|"PAUSE", labor_id?, employee_id? }` → `200 { labor, version }`). |
| `POST` | `/api/v1/work-orders/{id}/photos/upload` | `wo.execute` | Reservasi slot foto `PENDING` dan tanda tangani URL PUT staging (`{ phase: "BEFORE"\|"AFTER", file_name, content_type, size_bytes }` → `201 { photo, upload_url, expires_in }`). |
| `POST` | `/api/v1/work-orders/{id}/photos/{photoId}/complete` | `wo.execute` | Verifikasi ukuran, `content_type`, magic bytes, dan ETag objek staging lalu promosikan foto ke `READY` (`200 { photo, version }`). |
| `GET` | `/api/v1/work-orders/{id}/photos/{photoId}/download` | `wo.read` | Tanda tangani URL GET untuk foto berstatus `READY` (`200 { url, expires_in }`). |
| `PATCH` | `/api/v1/work-orders/{id}/execution` | `wo.execute` | Simpan kode kerusakan, kondisi aset pasca-kerja, dan catatan penyelesaian (`{ version, failure_symptom_id?, failure_cause_id?, failure_action_id?, post_work_condition_id?, completion_notes? }` → `200 WorkOrderDetail`). |
| `POST` | `/api/v1/work-orders/{id}/tools/reserve` | `wo.create` atau `wo.execute` | Reservasi aset alat untuk rentang `[reserved_from, reserved_until)` (`{ tool_id?, tool_asset_id, reserved_from, reserved_until, borrower_employee_id?, notes? }` → `201 { tool, version }` bila baru, atau `200 { tool, version }` bila memutakhirkan baris `RENCANA`). |
| `POST` | `/api/v1/work-orders/{id}/tools/{toolId}/cancel` | `wo.create` atau `wo.execute` | Batalkan reservasi alat berstatus `DIPESAN` (`200 { tool, version }`). |
| `POST` | `/api/v1/work-orders/{id}/tools/{toolId}/checkout` | `wo.create` atau `wo.execute` | Serah terima alat `DIPESAN` → `DIPINJAM`; body opsional `{ borrower_employee_id?, notes? }` (`200 { tool, version }`). |
| `POST` | `/api/v1/work-orders/{id}/tools/{toolId}/return` | `wo.create` atau `wo.execute` | Pengembalian alat `DIPINJAM` → `DIKEMBALIKAN`; body opsional `{ return_condition_id?, return_notes? }` (`200 { tool, version }`). |

### Pemetaan kode error utama

| Error domain / kondisi | HTTP | Kode `error` |
|---|---|---|
| `*workorders.ValidationError`, `ErrValidation` | `422` | `validation_failed` (dengan `fields`) |
| Parameter query tidak valid (`GET /api/v1/work-orders`) | `400` | `invalid_request` (dengan `fields`) |
| `ErrInvalidTransition` | `400` | `invalid_transition` |
| `ErrReasonRequired` | `400` | `reason_required` (dengan `fields.reason = "required"`) |
| `ErrForbidden` / izin transisi tidak sesuai | `403` | `forbidden` |
| `ErrNotFound`, `ErrTaskNotFound`, `ErrPartNotFound`, `ErrLaborNotFound`, `ErrPhotoNotFound`, `ErrToolNotFound` | `404` | `not_found` |
| `*workorders.CompletionError` | `409` | `completion_requirements_unmet` (dengan `reasons`) |
| `ErrTimerAlreadyRunning` | `409` | `timer_already_running` |
| `ErrTimerNotRunning` | `409` | `timer_not_running` |
| `ErrPhotoLimit` | `409` | `photo_limit_reached` |
| `ErrInvalidFailureHierarchy` | `409` | `invalid_failure_hierarchy` |
| `ErrConditionInactive` | `409` | `condition_inactive` |
| Objek staging berubah (ETag mismatch saat `complete`) | `409` | `file_changed` |
| `ErrVersionConflict` | `409` | `version_conflict` |
| `ErrInvalidStatus` | `409` | `invalid_status` |
| `ErrToolConflict` | `409` | `tool_reservation_conflict` |
| `ErrToolAlreadyLoaned` | `409` | `tool_already_loaned` |
| `ErrInvalidToolStatus` | `409` | `invalid_tool_status` |
| `ErrApprovalControlled` | `409` | `approval_controlled` |
| `ErrWorkRequestNotVerified` | `409` | `work_request_not_verified` |
| `ErrWorkRequestAlreadyLinked` | `409` | `work_request_already_linked` |
| `ErrWorkRequestAssetMismatch` | `409` | `work_request_asset_mismatch` |
| `ErrNoApprovalRule` | `409` | `no_approval_rule` |
| `ErrApprovalEscalated` | `409` | `approval_escalated` |
| `ErrRetroactiveApprovalRequired` | `409` | `retroactive_approval_required` |
| `ErrTemplateNotFound` | `409` | `template_not_found` |
| `ErrTemplateInactive` | `409` | `template_inactive` |
| `ErrEmployeeInactive` | `409` | `employee_inactive` |
| `ErrVendorInactive` | `409` | `vendor_inactive` |
| `ErrVendorWrongRole` | `409` | `vendor_wrong_role` |
| `approvals.ErrAlreadyPending` | `409` | `approval_already_pending` |
| `ErrBusy` | `503` | `busy` (`Retry-After: 1`) |
| `context.Canceled`, `context.DeadlineExceeded` | `503` | `unavailable` |
