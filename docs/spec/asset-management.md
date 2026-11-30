# Spec: Modul Asset Management (MVP)

**Status**: disetujui untuk MVP
**Tanggal**: 2026-11-30
**Keputusan terkait**: [docs/adr](../adr/README.md)

Modul pertama dari ERP NoNameProject. Produk SaaS untuk banyak perusahaan, dan setiap perusahaan bisa punya satu atau banyak kantor.

---

## 1. Tujuan

Sistem harus bisa menjawab pertanyaan berikut:

1. Aset X **ada di mana**, **siapa penanggung jawabnya**, dan **bagaimana kondisinya** sekarang?
2. Apa saja **komponen** aset X, dan komponen mana yang pernah diganti?
3. Apa **riwayat perbaikan, perawatan, dan pengecekan** aset X?
4. Untuk pekerjaan Y, **alat** apa yang dipakai dan **part** apa yang diganti?
5. Perawatan apa yang **jatuh tempo** minggu ini?
6. Apakah data lokasi dan kondisi **sesuai kenyataan** (hasil stock opname)?

## 2. Di luar cakupan MVP

- Aplikasi mobile native dan mode offline penuh (lihat ADR-0008)
- Penyusutan dan integrasi akuntansi (field nilai perolehan tetap disimpan)
- Metrik MTBF/MTTR dan dashboard analitik
- Kontrak vendor/SLA, klaim garansi otomatis
- RFID
- Approval paralel, kondisi approval berupa rumus bebas, desainer alur visual

---

## 3. Konsep domain

### 3.1 Hierarki organisasi

```
Tenant (pelanggan yang berlangganan)
  └─ Perusahaan (grup usaha bisa punya beberapa PT)
       └─ Kantor/Site
            └─ Lokasi (pohon: gedung > lantai > ruang)
```

Pelanggan dengan satu kantor tetap punya satu site, jadi tidak ada mode khusus. Lihat ADR-0001 dan ADR-0002.

### 3.2 Aset vs stok

| Jenis | Ciri | Contoh |
|---|---|---|
| **Aset** (serialized) | Satu record per unit, punya identitas dan riwayat | Genset GS-001, Laptop SN 5CD123 |
| **Item stok** (berbasis jumlah) | Dihitung per jumlah per gudang/site | Filter oli 24 pcs, baut M8 300 pcs |

### 3.3 Komponen

- **Komponen serialized** = aset anak (`parent_asset_id`). Bisa dilepas, diperbaiki, dan dipasang ke aset lain, dan riwayatnya ikut terbawa.
- **Komponen habis pakai** = item stok. Pemakaian mengurangi saldo stok.

Contoh: ganti mesin genset → event `LEPAS` Mesin #M-77 dari GS-001 (status jadi *Perlu Perbaikan*) dan event `PASANG` Mesin #M-91. Ganti filter → transaksi stok keluar 1 pcs.

### 3.4 Alat (tools)

Alat adalah aset dengan flag `is_tool`. Alurnya: **dipesan** untuk WO → **dipinjam** (check-out) → **dikembalikan** (check-in). Satu alat tidak boleh dipesan dua WO di rentang waktu yang tumpang tindih (dijaga constraint database). Alat ukur bisa punya jadwal kalibrasi, dan itu berupa jadwal perawatan biasa.

### 3.5 Lokasi, penanggung jawab, pusat biaya

Tiga atribut terpisah:
- **Lokasi**: posisi fisik
- **Custodian**: orang yang memegang
- **Departemen / pusat biaya**: yang menanggung biaya

### 3.6 Status vs kondisi

- **Status siklus hidup**: `DIPESAN` → `AKTIF` ⇄ `DALAM_PERBAIKAN` ⇄ `IDLE` ⇄ `DIPINJAM` → `HILANG` / `DIHAPUSKAN`
- **Kondisi**: `BAIK` / `RUSAK_RINGAN` / `RUSAK_BERAT`. Daftarnya bisa dikonfigurasi per tenant.

---

## 4. Fitur MVP

### 4.1 Fondasi
- Onboarding tenant: buat perusahaan, site pertama, undang user
- CRUD perusahaan, site, pohon lokasi, departemen
- Kategori aset + **field tambahan per tenant** (mis. "No. Rangka", "MAC Address")
- Aset + pohon komponen, label **QR**, foto dan dokumen
- **Riwayat aset** dalam satu linimasa (append-only)
- Meter aset (jam operasi, km) untuk pemicu perawatan
- **Import Excel/CSV** untuk aset, lokasi, dan stok
- Role per site: Admin Tenant, Manajer Site, Supervisor, Teknisi, Petugas Opname, Viewer
- Konfigurasi per tenant: format kode aset (`{SITE}-{KATEGORI}-{NO}`), kode kerusakan, daftar kondisi

### 4.2 Stok spare part
- Item stok, saldo per site/gudang, transaksi masuk/keluar/penyesuaian
- Saldo tidak boleh minus (constraint database)

### 4.3 Laporan kerusakan & Work Order
Lihat bagian 5.

### 4.4 Perawatan terjadwal
- **Template pekerjaan**: checklist tugas + estimasi part, alat, durasi
- **Jadwal perawatan** per aset/kategori dengan pemicu:
  - berbasis waktu (tiap N hari/bulan), **tetap** atau **mengambang**
  - berbasis meter (tiap N jam/km)
- Generator WO otomatis (background job, idempoten, tidak dobel antar instance server)

### 4.5 Stock opname
Lihat bagian 6.

### 4.6 Mutasi antar site
- Dokumen mutasi dengan status `DIAJUKAN` → `DISETUJUI` → `DALAM_PERJALANAN` → `DITERIMA`
- Butuh approval (bagian 7)

### 4.7 Penghapusan aset (disposal)
- Dijual / dihibahkan / dibuang, dengan approval

---

## 5. Alur Work Order

```
[Laporan Kerusakan] (siapa saja bisa lapor, spontan)
        │ diverifikasi supervisor
        ▼
[Work Order] ◄── dibuat otomatis dari Jadwal Perawatan (terjadwal)

DRAFT → MENUNGGU_APPROVAL → DISETUJUI → DIJADWALKAN → DIKERJAKAN → SELESAI → DITUTUP
              │ ditolak                                  │
              └──► DRAFT                                 └──► DITUNDA (menunggu part) ──► DIKERJAKAN
```

**Isi rencana kerja:**
- Aset target, jenis (perbaikan / perawatan / pengecekan / kalibrasi), prioritas
- Checklist tugas (dari template atau manual)
- **Estimasi**: part (item stok atau komponen serialized), alat, teknisi, durasi, biaya

**Saat dikerjakan dan selesai, dicatat aktualnya:**
- Part yang dipakai → transaksi stok / event `PASANG`/`LEPAS` komponen
- Alat dipinjam dan dikembalikan
- Jam kerja per teknisi
- Hasil checklist, foto sebelum/sesudah
- **Kode kerusakan**: gejala → penyebab → tindakan
- Kondisi aset setelah pekerjaan

**WO Darurat**: boleh langsung `DIKERJAKAN` tanpa approval di awal. Rencananya dilengkapi setelah pekerjaan, lalu approval berjalan **retroaktif**. Ditandai `is_emergency` supaya bisa diaudit.

Aturan:
- Transisi status hanya lewat daftar transisi yang diizinkan, di satu tempat
- Status `DITUNDA` dan `MENUNGGU_APPROVAL` punya timeout dan eskalasi
- Perubahan material setelah disetujui (estimasi biaya naik, part bertambah) → approval ulang

## 6. Alur stock opname

```
DRAFT → BERJALAN → REKONSILIASI → MENUNGGU_APPROVAL → SELESAI
```

1. **Buat sesi**: cakupan (site/lokasi/kategori), petugas, periode
2. **Penghitungan**: scan QR lewat kamera browser, atau input kode manual. Hasil scan disimpan dulu di browser (IndexedDB) lalu dikirim per batch dengan **idempotency key**
3. **Rekonsiliasi otomatis**:

| Hasil | Tindak lanjut |
|---|---|
| Sesuai | — |
| Pindah lokasi | Usulan mutasi lokasi |
| Tidak ditemukan | Usulan status `HILANG` (setelah investigasi) |
| Tidak terdaftar | Usulan registrasi aset baru |
| Kondisi berbeda | Usulan ubah kondisi / buat laporan kerusakan |

4. **Approval**, lalu penyesuaian diterapkan ke data master dan dicatat di riwayat aset

Hasil opname **tidak pernah** langsung mengubah data master.

## 7. Engine approval

**Aturan approval** = jenis dokumen + kondisi + daftar langkah berurutan. Dikonfigurasi per tenant.

Contoh:
```
Work Order, biaya < Rp 5 jt    → Supervisor site
Work Order, biaya ≥ Rp 5 jt    → Supervisor site → Manajer site
Work Order, biaya ≥ Rp 50 jt   → Supervisor → Manajer → Direktur Operasional
Mutasi antar site               → Manajer site asal → Manajer site tujuan
Penyesuaian opname              → Manajer site → Finance
```

Dokumen yang butuh approval di MVP: Work Order, WO Darurat (retroaktif), mutasi antar site, penyesuaian opname, penghapusan aset.

| MVP | Menyusul |
|---|---|
| Langkah berurutan | Langkah paralel |
| Kondisi: biaya, site, kategori, prioritas | Kondisi rumus bebas |
| Approver: role + site, atau user tertentu | Approver dinamis ("atasan langsung") |
| Delegasi berperiode | Approval via email/WhatsApp |
| Pengingat + eskalasi | Desainer alur visual |

Aturan:
- Approver ditentukan lewat **role + site**, bukan nama orang
- **Tidak boleh menyetujui dokumen sendiri**: langkah itu naik ke approver berikutnya
- Aturan **dipotret** saat dokumen diajukan, jadi perubahan aturan tidak memengaruhi dokumen yang sedang berjalan
- Ditolak → kembali ke pembuat, **alasan wajib diisi**, pengajuan ulang mulai dari langkah 1
- Semua keputusan dicatat: siapa, kapan, catatan, dan atas nama siapa (delegasi)

---

## 8. Model data utama (garis besar)

Semua tabel bisnis punya `tenant_id` dan dilindungi RLS (ADR-0001).

```
tenants
companies            (tenant_id)
sites                (company_id)
locations            (site_id, parent_location_id)
departments          (company_id)

asset_categories     (+ definisi field tambahan)
assets               (category_id, parent_asset_id, location_id, custodian_user_id,
                      department_id, status, condition, is_tool, acquisition_cost,
                      acquired_at, custom_fields jsonb, version)
asset_events         (append-only: CREATED, MOVED, INSTALLED, REMOVED,
                      CONDITION_CHANGED, STATUS_CHANGED, ...)
asset_meters / meter_readings
attachments          (object key di storage)

stock_items / stock_balances (site_id) / stock_transactions

job_templates (+ tasks, planned parts, planned tools)
maintenance_schedules (trigger: time fixed/floating, meter)

work_requests
work_orders          (is_emergency, status, version)
  wo_tasks / wo_parts (planned vs actual) / wo_tools (reservasi + pinjam)
  wo_labor / wo_status_history / failure_codes

transfers (+ lines)
stocktakes / stocktake_counts / stocktake_adjustments
disposals

approval_rules / approval_rule_steps
approval_requests (snapshot aturan) / approval_actions / delegations

audit_log (append-only)
```

Constraint penting:
- `UNIQUE (tenant_id, asset_code)`, yaitu kode unik per tenant
- Saldo stok `CHECK (qty >= 0)`
- Reservasi alat: exclusion constraint pada rentang waktu
- Kolom `version` untuk optimistic locking pada aset dan WO

---

## 9. Persyaratan non-fungsional

| Area | Persyaratan | Referensi KanonGrid |
|---|---|---|
| Isolasi tenant | RLS di semua tabel bisnis. Tenant dari token terverifikasi, dibawa ke job, cache key, object key, dan log. Akses DB hanya lewat helper transaksi `SET LOCAL` | multi-tenancy, authorization |
| Otorisasi | Deny by default, cek di server, cek level record (cegah IDOR), role per site | authorization |
| Workflow | Status dan transisi eksplisit, timeout per status menunggu, langkah idempoten, riwayat transisi | workflow |
| Konsistensi | Constraint DB untuk aturan bisnis, update atomik, optimistic locking | concurrency |
| Audit | Event audit ditulis di transaksi yang sama, append-only | audit-log |
| Job | Idempoten, retry terbatas, cron hanya jalan sekali antar instance | background-jobs |
| API | Versi `/api/v1`, idempotency key untuk aksi dari client | api-design, mobile-offline |
| Konfigurasi | Divalidasi saat startup, secret terpisah dari konfigurasi | configuration |
| Lisensi | Tidak ada dependency AGPL/GPL di aplikasi. Dicek otomatis di CI | supply-chain-security |

## 10. UI

- Halaman lapangan (scan opname, kerjakan WO, lapor kerusakan): **mobile-first**, tombol besar, sedikit ketik
- Halaman admin (master data, konfigurasi, laporan): desktop-first
- Komponen dasar yang dibangun sekali di awal: data table generik (filter/sort/paginasi server/export), tree select, kalender jadwal, renderer field dinamis

## 11. Tahapan MVP

1. **Fondasi**: tenant + RLS, auth (Keycloak), perusahaan/site/lokasi, role, aset + komponen + QR + riwayat, konfigurasi tenant, import Excel, pipeline deploy + migrasi
2. **Engine approval** + stok spare part
3. **Pekerjaan**: laporan kerusakan → WO (spontan + darurat), template, reservasi dan peminjaman alat
4. **Perawatan terjadwal**: jadwal waktu + meter, generator WO
5. **Stock opname** + mutasi antar site + disposal

## 12. Pertanyaan terbuka

- Hosting on-prem untuk pelanggan instance khusus: didukung atau hanya dedicated cloud?
- Penggantian MinIO: kapan, dan ke SeaweedFS atau S3 (ADR-0005)
- Model harga / batas paket langganan
