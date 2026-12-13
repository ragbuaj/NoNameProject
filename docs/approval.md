# Engine approval berlapis

Acuan: [spec §3.9](spec/asset-management.md), [spec §4.1](spec/asset-management.md#41-fondasi), [spec §8](spec/asset-management.md), [ADR-0007](adr/0007-background-jobs-river.md), [ADR-0009](adr/0009-approval-snapshot.md), [ADR-0017](adr/0017-approval-hierarchy-resolution.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md).

Engine approval berlapis menyediakan alur persetujuan berjenjang yang dapat dikonfigurasi untuk berbagai jenis dokumen (`WORK_ORDER`, `EMERGENCY_WO`, `TRANSFER`, `STOCKTAKE_ADJUSTMENT`, `DISPOSAL`) dengan snapshot langkah saat pengajuan, resolusi approver berbasis hierarki site, delegasi berbatas waktu, pengingat dan eskalasi SLA via River, serta jejak aksi append-only.

---

## 1. Skema database (`00017_approval_engine.sql`)

Seluruh tabel menggunakan `public.enable_tenant_rls(...)` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, dan grant kolom eksplisit ke `app_runtime`.

| Tabel | Fungsi |
|---|---|
| `public.approval_rules` | Matriks aturan approval per `document_type` dengan filter opsional (`min_cost`, `max_cost`, `site_id`, `category_id`, `priority`), `priority_order`, `is_active`, dan `version` (optimistic locking). |
| `public.approval_rule_steps` | Rantai langkah berurutan (`step_no` 1..20) per aturan: tipe approver (`ROLE` / `USER`), `site_mode` (`DOCUMENT_SITE` / `PARENT_SITE` / `SPECIFIC_SITE`), SLA (`reminder_hours`, `timeout_hours`), dan target eskalasi (`NEXT_STEP` / `ROLE` / `USER` / `TENANT_ADMIN`). |
| `public.approval_delegations` | Delegasi persetujuan berbatas waktu (`starts_at`..`ends_at`), opsional per `document_type`, status `ACTIVE` / `REVOKED`, menolak delegasi ke diri sendiri. |
| `public.approval_requests` | Permintaan approval yang sedang berjalan atau selesai, menyimpan snapshot atribut dokumen & nama aturan, `round`, `status`, `current_step_no`, `total_steps`, dan `version`. Indeks unik parsial `approval_requests_active_doc_key` memastikan maksimal satu permintaan aktif (`PENDING` / `ESCALATED`) per `(tenant_id, document_type, document_id)`. |
| `public.approval_request_steps` | Snapshot setiap langkah dari aturan saat `Submit` beserta state runtime (`resolved_site_id`, `status`, `activated_at`, `reminded_at`, `due_at`, `decided_at`). |
| `public.approval_actions` | Riwayat append-only (`SUBMITTED`, `APPROVED`, `REJECTED`, `ESCALATED`, `REMINDED`, `CANCELLED`) termasuk `actor_user_id`, `on_behalf_of_user_id`, dan `note` (wajib terisi untuk `REJECTED`). Dilindungi trigger `approval_actions_append_only` dan `approval_actions_no_truncate`. |

---

## 2. Pencocokan aturan, snapshot, dan larangan self-approval (ADR-0009)

1. **Pencocokan aturan (`Store.Submit`)**: aturan aktif pada `document_type` yang sama diambil berurutan berdasarkan `priority_order ASC, created_at ASC, id ASC`. Aturan pertama yang memenuhi seluruh syarat tidak-kosong (`site_id`, `category_id`, `priority`, rentang `min_cost`..`max_cost`) dipilih.
2. **Snapshot langkah**: seluruh baris `approval_rule_steps` disalin ke `approval_request_steps` dalam transaksi yang sama. Perubahan atau penghapusan aturan sesudahnya tidak mengubah permintaan yang sudah diajukan.
3. **Larangan self-approval (Layer 6)**: `requester_user_id` selalu dikecualikan dari daftar kandidat approver (baik langsung maupun sebagai delegasi) dan ditolak dengan `403 self_approval_forbidden` jika mencoba memanggil `Approve` atau `Reject`.
4. **Concurrency control**: `Approve` dan `Reject` mengunci baris `approval_requests` dengan `FOR UPDATE` (`lock_timeout = 5s`) dan memverifikasi `version` untuk mencegah keputusan ganda. Konflik versi menghasilkan `409 version_conflict`; lock timeout menghasilkan `503 busy` dengan header `Retry-After: 1`.
5. **Pengajuan ulang & pembatalan**: `Store.Cancel` membatalkan permintaan `PENDING`, `ESCALATED`, atau `APPROVED` (misalnya saat perubahan material dokumen) dan menandai langkah yang belum selesai sebagai `SKIPPED_CANCELLED`. Pengajuan berikutnya untuk dokumen yang sama menaikkan `round`.

---

## 3. Resolusi kandidat approver & delegasi (ADR-0017)

Saat langkah diaktifkan (`activateStepTx`), kotak masuk dihitung (`ListInbox`), atau keputusan diverifikasi (`Approve`/`Reject`), `ResolveStepCandidates` menyelesaikan kandidat secara dinamis:

- **`USER`**: user target harus berstatus `active`.
- **`ROLE`**:
  - Menentukan `resolved_site_id` dari `site_mode`:
    - `DOCUMENT_SITE`: `site_id` dokumen.
    - `PARENT_SITE`: leluhur pada kedalaman `parent_levels` di `public.site_paths`.
    - `SPECIFIC_SITE`: `specific_site_id` pada langkah.
  - Mencari user `active` yang memiliki `user_role_assignments` pada `role_id` dengan cakupan yang mencakup `resolved_site_id` (`TENANT`, `COMPANY` milik site target, `SITE` langsung, atau `SITE` leluhur dengan `include_descendants = true`) serta cocok dengan `department_id` dokumen (`ALL`, `FIXED`, atau `FOLLOW_EMPLOYEE`).
- **Delegasi (`approval_delegations`)**: untuk setiap approver langsung yang memenuhi syarat, delegasi `ACTIVE` dengan `starts_at <= now() < ends_at` dan `document_type IS NULL OR document_type = doc.DocumentType` menambahkan user delegasi (`active`) ke daftar kandidat dengan `on_behalf_of_user_id` diisi ID delegator. Aksi yang diambil delegasi mencatat keduanya di `approval_actions` dan `audit_log`.
- **Tidak ada kandidat**: jika kandidat kosong setelah pengecualian requester, langkah langsung dieskalasi secara otomatis (`reason: no_eligible_approver`).

---

## 4. Pengingat & eskalasi SLA via River (ADR-0007)

Saat sebuah langkah berstatus `PENDING` diaktifkan, engine mengantrekan job River di dalam transaksi yang sama (`Enqueuer.Enqueue`) dengan `tenant.Job` dan `UniqueOpts{ByArgs: true}`:

- **`approval_reminder`**: dijadwalkan pada `activated_at + reminder_hours`. `ProcessReminder` berjalan idempoten (hanya menandai `reminded_at`, menulis aksi `REMINDED`, dan audit `approval_request.reminded` jika permintaan masih `PENDING` pada `step_no` dan `round` yang sama serta belum pernah diingatkan).
- **`approval_timeout`**: dijadwalkan pada `activated_at + timeout_hours`. `ProcessTimeout` memverifikasi `due_at <= now()`, mencatat aksi `ESCALATED` (`reason: timeout`), lalu menjalankan `escalateStepTx`:
  - `NEXT_STEP`: menutup langkah saat ini sebagai `ESCALATED` dan mengaktifkan langkah berikutnya (atau menandai permintaan `ESCALATED` jika sudah langkah terakhir).
  - `ROLE` / `USER` / `TENANT_ADMIN`: mengganti target approver langkah saat ini dan menjadwalkan ulang SLA. Guard anti-loop memastikan eskalasi berulang pada langkah yang sama berhenti di status permintaan `ESCALATED`.

Worker didaftarkan bersama worker impor di `backend/cmd/api/main.go` lewat `approvals.RegisterWorkers(workers, approvalStore, log)`, dan `approvalStore.SetJobs(jobs)` dipanggil sebelum `jobs.Start(ctx)`.

---

## 5. HTTP API (`/api/v1`)

| Method | Path | Izin route | Keterangan |
|---|---|---|---|
| `GET` | `/api/v1/approval-rules` | `approval_rule.manage` (se-tenant) | Daftar aturan approval; filter opsional `document_type`, `is_active` |
| `POST` | `/api/v1/approval-rules` | `approval_rule.manage` (se-tenant) | Buat aturan approval beserta langkah-langkahnya (`201`) |
| `GET` | `/api/v1/approval-rules/{id}` | `approval_rule.manage` (se-tenant) | Detail satu aturan beserta langkah |
| `PATCH` | `/api/v1/approval-rules/{id}` | `approval_rule.manage` (se-tenant) | Perbarui aturan & langkah dengan cek `version` |
| `DELETE` | `/api/v1/approval-rules/{id}` | `approval_rule.manage` (se-tenant) | Hapus aturan tanpa memengaruhi snapshot historis (`204`) |
| `GET` | `/api/v1/approval-delegations` | `self` (`?all=true` butuh `approval_rule.manage`) | Daftar delegasi milik sendiri, atau seluruh tenant jika admin mengirim `all=true` |
| `POST` | `/api/v1/approval-delegations` | `self` | Buat delegasi berbatas waktu atas nama pengguna yang login (`201`) |
| `POST` | `/api/v1/approval-delegations/{id}/revoke` | `self` (delegator atau admin) | Cabut delegasi yang masih `ACTIVE` |
| `GET` | `/api/v1/approvals/inbox` | `self` | Daftar permintaan `PENDING` yang dapat diputuskan pengguna saat ini (langsung atau delegasi) |
| `GET` | `/api/v1/approvals/requests` | `self` (semua tenant jika admin) | Daftar permintaan approval; filter opsional `status`, `document_type`, `document_id`, `limit` (1..200) |
| `GET` | `/api/v1/approvals/requests/{id}` | `self` (requester, partisipan, kandidat aktif, atau admin) | Detail permintaan beserta snapshot langkah dan riwayat aksi |
| `POST` | `/api/v1/approvals/requests/{id}/approve` | `self` (kandidat aktif, bukan requester) | Setujui langkah aktif (`version` wajib, `note` opsional) |
| `POST` | `/api/v1/approvals/requests/{id}/reject` | `self` (kandidat aktif, bukan requester) | Tolak langkah aktif (`version` dan `note` wajib) |

### Pemetaan kode error utama

| Error domain | HTTP | Kode `error` |
|---|---|---|
| `*approvals.ValidationError`, `ErrNoteRequired` | `422` | `validation_failed` (dengan `fields`) |
| `ErrNotFound` | `404` | `not_found` |
| `ErrSelfApproval` | `403` | `self_approval_forbidden` |
| `ErrNotApprover`, `ErrForbidden` | `403` | `forbidden` |
| `ErrVersionConflict` | `409` | `version_conflict` |
| `ErrAlreadyPending` | `409` | `already_pending` |
| `ErrNotPending` | `409` | `not_pending` |
| `ErrBusy` | `503` | `busy` (`Retry-After: 1`) |
| `context.Canceled`, `context.DeadlineExceeded` | `503` | `unavailable` |
