# Spec: Modul Asset Management (MVP)

**Status**: disetujui untuk MVP
**Tanggal**: 2026-11-30 (diperbarui 2026-11-30: gudang sebagai lokasi, master pegawai dan vendor, ADR-0014; role dan custom role, ADR-0015; scope data departemen, ADR-0016; model izin dan site bertingkat, ADR-0017)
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
- Kontrak vendor/SLA, klaim garansi otomatis, purchase order (master vendor tetap ada, lihat 3.8)
- RFID
- Approval paralel, kondisi approval berupa rumus bebas, desainer alur visual

---

## 3. Konsep domain

### 3.1 Hierarki organisasi

```
Tenant (pelanggan yang berlangganan)
  └─ Perusahaan (grup usaha bisa punya beberapa PT)
       └─ Kantor/Site (pohon: pusat > kanwil > cabang > capem, kedalaman bebas)
            └─ Lokasi (pohon: gedung > lantai > ruang, termasuk gudang)
```

Pelanggan dengan satu kantor tetap punya satu site, jadi tidak ada mode khusus. Lihat ADR-0001 dan ADR-0002.

**Site bisa bertingkat** (ADR-0017). Contoh: Kantor Pusat › Kanwil Jatim › Cabang Surabaya › Capem Sidoarjo. Induk site harus di perusahaan yang sama. Tingkatan ini dipakai untuk scope akses ("beserta bawahan") dan untuk approval berjenjang ("manajer di kantor induk").

**Gudang adalah lokasi** dengan tipe `GUDANG`, bukan master terpisah (ADR-0014). Rak atau bin cukup jadi sublokasi di bawahnya. Contoh: `Kantor Pusat › Gudang Teknik › Rak T1`. Jadi hanya ada satu pohon tempat, dipakai bersama oleh aset dan stok.

Tipe lokasi: `GEDUNG`, `LANTAI`, `RUANGAN`, `AREA`, `GUDANG`. Hanya lokasi `GUDANG` (dan sublokasinya) yang boleh menyimpan saldo stok.

### 3.2 Aset vs stok

| Jenis | Ciri | Contoh |
|---|---|---|
| **Aset** (serialized) | Satu record per unit, punya identitas dan riwayat | Genset GS-001, Laptop SN 5CD123 |
| **Item stok** (berbasis jumlah) | Dihitung per jumlah per lokasi gudang | Filter oli 24 pcs di Gudang Teknik, baut M8 300 pcs |

### 3.3 Komponen

- **Komponen serialized** = aset anak (`parent_asset_id`). Bisa dilepas, diperbaiki, dan dipasang ke aset lain, dan riwayatnya ikut terbawa.
- **Komponen habis pakai** = item stok. Pemakaian mengurangi saldo stok.

Contoh: ganti mesin genset → event `LEPAS` Mesin #M-77 dari GS-001 (status jadi *Perlu Perbaikan*) dan event `PASANG` Mesin #M-91. Ganti filter → transaksi stok keluar 1 pcs.

### 3.4 Alat (tools)

Alat adalah aset dengan flag `is_tool`. Alurnya: **dipesan** untuk WO → **dipinjam** (check-out) → **dikembalikan** (check-in). Satu alat tidak boleh dipesan dua WO di rentang waktu yang tumpang tindih (dijaga constraint database). Alat ukur bisa punya jadwal kalibrasi, dan itu berupa jadwal perawatan biasa.

### 3.5 Lokasi, penanggung jawab, pusat biaya

Tiga atribut terpisah:
- **Lokasi**: posisi fisik
- **Custodian**: pegawai yang memegang (tidak harus punya akun login)
- **Departemen / pusat biaya**: yang menanggung biaya

### 3.6 Status vs kondisi

- **Status siklus hidup**: `DIPESAN` → `AKTIF` ⇄ `DALAM_PERBAIKAN` ⇄ `IDLE` ⇄ `DIPINJAM` → `HILANG` / `DIHAPUSKAN`
- **Kondisi**: `BAIK` / `RUSAK_RINGAN` / `RUSAK_BERAT`. Daftarnya bisa dikonfigurasi per tenant.

### 3.7 Pegawai vs pengguna

- **Pegawai** = orang di perusahaan pelanggan: nomor induk, nama, jabatan, departemen, site. Dipakai sebagai custodian aset, teknisi di WO, dan pelapor kerusakan.
- **Pengguna** = akun login (Keycloak) dengan role per site. Satu pengguna bisa ditautkan ke satu pegawai.
- Tidak semua pegawai punya akun. Contoh: OB pemegang 3 kunci gudang dan staf pemegang laptop tetap bisa jadi custodian, tanpa harus login.
- Pegawai yang keluar **dinonaktifkan**, tidak dihapus, supaya riwayat aset tetap utuh. Aset yang masih dipegangnya muncul di daftar "perlu serah terima".
- Data pegawai adalah data pribadi, jadi yang disimpan secukupnya saja (tanpa NIK KTP, tanggal lahir, atau alamat rumah).

### 3.8 Vendor / supplier

Satu master untuk pihak luar, dengan peran: **supplier** (asal pembelian aset dan item stok), **penyedia jasa** (mengerjakan WO dari luar, misalnya servis lift), atau keduanya.

Dipakai di:
- Aset: supplier pembelian dan vendor servis/garansi
- Penerimaan stok: dari supplier mana
- Work Order: dikerjakan teknisi internal atau vendor eksternal, beserta biaya jasanya

Kontrak, SLA, dan purchase order belum masuk MVP.

### 3.9 Role dan hak akses

```
Pengguna ──► Penugasan = (role, scope organisasi: tenant / perusahaan / site [± beserta bawahan],
                          departemen: semua / tertentu / ikuti departemen pegawai)
Role     ──► daftar permission dari katalog sistem (+ cakupan data: semua / hanya miliknya)
```

Contoh:
- Andi = Supervisor @ Jakarta + Viewer @ Surabaya. Satu akun, hak berbeda per site
- Kepala IT = Viewer @ PT Maju Jaya, departemen IT. Melihat aset IT di semua site, tapi tidak melihat aset departemen lain
- Hendra = Manajer Site @ Kanwil Jatim beserta bawahan. Melihat Kanwil Jatim, Cabang Surabaya, Capem Sidoarjo, Cabang Malang, termasuk cabang baru yang ditambahkan nanti
- Dewi = Supervisor @ Jakarta, departemen "ikuti pegawai". Saat Dewi dipindah dari IT ke Keuangan, aksesnya ikut pindah tanpa diubah admin

**Model izin** (ADR-0017) terdiri dari enam lapis:

| Lapis | Contoh | Bisa diatur lewat custom role? |
|---|---|---|
| 1. Tenant | PT A tidak melihat PT B | Tidak |
| 2. Izin (role) | Teknisi tidak punya `wo.create` | Ya |
| 3. Scope | Site, departemen, kepemilikan | Ya, lewat penugasan |
| 4. Field | Nilai perolehan butuh `asset.cost.read` | Ya |
| 5. Status data | WO `DITUTUP` tidak bisa diedit | Tidak (aturan domain) |
| 6. Pemisahan tugas | Tidak boleh approve dokumen sendiri | Tidak |

**Scope data** (ADR-0016) adalah irisan empat lapis:

```
Tenant (RLS) ∩ Organisasi ∩ Departemen (kalau diisi) ∩ Kepemilikan
```

Pengecekan, semuanya di server:
1. **Tenant**: RLS PostgreSQL. Data tenant lain tidak terlihat sama sekali (404)
2. **Permission + organisasi**: user punya permission itu di site milik data?
3. **Departemen**: kalau penugasan berfilter departemen, data harus milik departemen itu
4. **Kepemilikan**: untuk permission "hanya miliknya", data harus milik/ditugaskan ke user

Site dan departemen setiap data:

| Data | Site dari | Departemen dari |
|---|---|---|
| Aset, komponen | Lokasi aset saat ini (komponen ikut induk) | Departemen aset |
| Laporan kerusakan, WO, jadwal PM | Aset target | Aset target |
| Mutasi | Site asal **dan** tujuan | Aset |
| Penghapusan aset, baris hasil opname | Aset | Aset |
| Stok (saldo, transaksi) | Lokasi gudang | — (tidak ada) |
| Sesi opname, lokasi | Site-nya | — |
| Pegawai | Site tempat bekerja | Departemen pegawai |
| Kategori, template, kode kerusakan, vendor, aturan approval, role | Seluruh tenant | — |

Penugasan berfilter departemen **tidak** memberi akses ke data tanpa departemen (stok, sesi opname, lokasi). Kalau dibutuhkan, beri penugasan terpisah.

"Hanya miliknya" berarti: WO ditugaskan ke saya, laporan kerusakan saya yang lapor, aset saya custodian-nya, pengajuan saya yang ajukan. Akun harus ditautkan ke pegawai untuk memakai cakupan ini.

Kasus lintas site:
- Aset yang sedang dimutasi tetap milik site asal sampai `DITERIMA`, dan site tujuan melihatnya sebagai "akan datang"
- Riwayat aset terlihat penuh oleh siapa pun yang boleh melihat aset itu sekarang
- Approver lintas site bisa menyetujui karena aturan approval, tanpa perlu scope lihat ke site tersebut

Scope juga wajib diterapkan di pencarian, ekspor, laporan, notifikasi, cache, dan background job.

Role bawaan (terkunci, bisa diduplikasi jadi custom role):

| Hak akses | Admin Tenant | Manajer Site | Supervisor | Teknisi | Petugas Gudang | Petugas Opname | Viewer |
|---|---|---|---|---|---|---|---|
| Lihat aset & riwayat | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Lihat nilai/biaya aset | ✓ | ✓ | ✓ | – | – | – | – |
| Tambah/ubah aset | ✓ | ✓ | ✓ | – | – | – | – |
| Ajukan mutasi/penghapusan | ✓ | ✓ | ✓ | – | – | – | – |
| Lapor kerusakan | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| Buat & rencanakan WO | ✓ | ✓ | ✓ | – | – | – | – |
| Kerjakan WO (isi aktual) | – | – | ✓ | miliknya | – | – | – |
| Stok masuk/keluar/transfer | ✓ | ✓ | – | – | ✓ | – | – |
| Penyesuaian stok | ✓ | ✓ | – | – | ajukan | – | – |
| Buat sesi & rekonsiliasi opname | ✓ | ✓ | ✓ | – | – | – | – |
| Scan opname | ✓ | ✓ | ✓ | – | ✓ | ✓ | – |
| Jadwal PM & template | ✓ | ✓ | ✓ | – | – | – | – |
| Master data | ✓ | lokasi di site-nya | – | – | – | – | – |
| Pengguna, role, aturan approval, pengaturan tenant | ✓ | – | – | – | – | – | – |

Aturan:
- Hak **menyetujui** dokumen diatur oleh aturan approval (bagian 7), bukan oleh permission
- Permission sensitif (baris terakhir tabel) hanya boleh diberikan dengan scope seluruh tenant
- User tidak bisa memberi permission yang tidak ia miliki
- Minimal satu Admin Tenant aktif; role yang masih dipakai tidak bisa dihapus
- Perubahan role dan penugasan masuk audit log, dan berlaku paling lambat ±1 menit
- Keycloak hanya untuk login; role dan permission disimpan di database aplikasi

---

## 4. Fitur MVP

### 4.1 Fondasi
- Onboarding tenant: buat perusahaan, site pertama, undang user
- CRUD perusahaan, site, pohon lokasi (termasuk gudang), departemen
- Master **pegawai** (bisa ditautkan ke akun pengguna) dan **vendor/supplier**
- Kategori aset + **field tambahan per tenant** (mis. "No. Rangka", "MAC Address")
- Aset + pohon komponen, label **QR**, foto dan dokumen
- **Riwayat aset** dalam satu linimasa (append-only)
- Meter aset (jam operasi, km) untuk pemicu perawatan
- **Import Excel/CSV** untuk aset, lokasi, stok, pegawai, dan vendor
- Role dan hak akses per site, termasuk **custom role** (lihat 3.9 dan ADR-0015)
- Konfigurasi per tenant: format kode aset (`{SITE}-{KATEGORI}-{NO}`), kode kerusakan, daftar kondisi

### 4.2 Stok spare part
- Item stok, saldo per lokasi gudang, transaksi masuk (dari supplier) / keluar / transfer antar gudang / penyesuaian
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
- **Pelaksana**: teknisi internal (pegawai) atau vendor eksternal
- **Estimasi**: part (item stok atau komponen serialized), alat, teknisi, durasi, biaya (termasuk biaya jasa vendor)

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
- Approver ditentukan lewat **role + site**, bukan nama orang. Site bisa relatif: **site dokumen**, **kantor induk site dokumen** (naik N tingkat), atau **site tertentu**. Contoh satu aturan untuk semua cabang: Supervisor di site dokumen → Manajer di kantor induk → Manajer di kantor induk tingkat 2
- Kandidat approver hanya pengguna yang penugasannya mencakup **site dan departemen dokumen**. Supervisor yang dibatasi ke departemen IT tidak menerima approval WO departemen Umum
- Tidak ada kandidat di suatu langkah → langkah dieskalasi, tidak dilewati diam-diam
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
sites                (company_id, parent_site_id nullable)
site_paths           (ancestor_id, descendant_id, depth; closure table untuk "beserta bawahan")
locations            (site_id, parent_location_id, type: GEDUNG/LANTAI/RUANGAN/AREA/GUDANG)
departments          (company_id)
employees            (company_id, site_id, department_id, employee_no, name, position,
                      user_id nullable, is_active)
users                (akun Keycloak, employee_id nullable)
permissions          (katalog sistem, bukan per tenant: code, has_data_scope, is_sensitive)
roles                (tenant_id, name, is_builtin)
role_permissions     (role_id, permission_code, data_scope: ALL/OWN)
user_role_assignments (user_id, role_id, scope_type: TENANT/COMPANY/SITE, scope_id,
                      include_descendants, department_mode: ALL/FIXED/FOLLOW_EMPLOYEE,
                      department_id nullable)
vendors              (name, roles: SUPPLIER/SERVICE, tax_id, contact, is_active)

asset_categories     (+ definisi field tambahan)
assets               (category_id, parent_asset_id, location_id, custodian_employee_id,
                      department_id, supplier_vendor_id, service_vendor_id, status,
                      condition, is_tool, acquisition_cost, acquired_at,
                      custom_fields jsonb, version)
asset_events         (append-only: CREATED, MOVED, INSTALLED, REMOVED,
                      CONDITION_CHANGED, STATUS_CHANGED, ...)
asset_meters / meter_readings
attachments          (object key di storage)

stock_items / stock_balances (location_id, lokasi tipe GUDANG) /
stock_transactions (vendor_id untuk penerimaan)

job_templates (+ tasks, planned parts, planned tools)
maintenance_schedules (trigger: time fixed/floating, meter)

work_requests
work_orders          (is_emergency, status, vendor_id nullable, site_id, department_id,
                      version; site/departemen disalin dari aset untuk filter scope)
  wo_tasks / wo_parts (planned vs actual) / wo_tools (reservasi + pinjam)
  wo_labor (employee_id) / wo_status_history / failure_codes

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

- Halaman lapangan (scan opname, kerjakan WO, lapor kerusakan, approval, cari aset): **mobile-first**, tombol besar, sedikit ketik
- Halaman admin (master data, konfigurasi, role, aturan approval, laporan): desktop-first. Di HP cukup bisa dibaca

### 10.1 Pengalaman mobile (ADR-0018)

Di layar < 768 px dipakai **shell mobile tersendiri** yang berperilaku seperti aplikasi, bukan layout desktop yang menyempit.

| Pola desktop | Padanan di mobile |
|---|---|
| Sidebar | Bottom navigation: Beranda, Aset, **Scan** (tengah), Tugas, Akun |
| Tabel | Daftar kartu, dengan pull-to-refresh dan infinite scroll |
| Panel filter | Chip yang bisa di-scroll horizontal + bottom sheet filter |
| Dialog/modal | Bottom sheet; form panjang dibuka sebagai layar penuh |
| Tombol aksi di header | Tombol aksi utama menempel di bawah (zona jempol) |
| Breadcrumb | Top app bar dengan tombol kembali |

Aturan:
- Target sentuh ≥ 44×44 px, font input ≥ 16 px, `inputmode` sesuai jenis isian
- Scan QR bisa dijangkau satu ketukan dari layar mana pun
- Tombol kembali (browser atau gesture) menutup sheet atau kembali satu layar; state layar disimpan di URL
- Safe area dan tinggi `dvh`; loading berupa skeleton; aksi cepat (centang tugas) memakai pembaruan optimistis
- Beranda menyesuaikan role: teknisi → "Tugas saya hari ini", approver → "Menunggu persetujuan"
- **PWA installable**: manifest (`standalone`) + service worker untuk app shell. Offline tetap hanya untuk antrean scan opname (ADR-0008); fitur lain menampilkan banner "Offline" dan menonaktifkan tombol simpan dengan jelas
- Definition of done halaman lapangan: ada versi mobile dan test e2e di viewport 390×844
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
