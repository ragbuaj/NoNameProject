# Konfigurasi tenant

Tiga pengaturan per tenant, dari [spec §3.6 dan §4.1](spec/asset-management.md#36-status-vs-kondisi): **format kode aset**, **daftar kondisi aset**, dan **kode kerusakan** (gejala → penyebab → tindakan). Izin: [authz.md](authz.md). Pola RLS: [multi-tenancy.md](multi-tenancy.md).

Migrasi `00009_tenant_config.sql`. Kode di `backend/internal/db/tenantconfig`, handler di `httpapi/tenantconfig.go`, halaman web di `web/src/tenantconfig`.

## 1. Format kode aset

Contoh `{SITE}-{KATEGORI}-{NO}` menghasilkan `HQ-IT-0001`. Tenant yang belum mengatur apa pun memakai format itu dengan nomor 4 digit.

| Aturan | Isi |
|---|---|
| Token | `{SITE}` (kode site), `{KATEGORI}` (kode kategori), `{NO}` (nomor urut) |
| `{NO}` | wajib, tepat sekali. `{SITE}` dan `{KATEGORI}` boleh tidak ada atau berulang |
| Karakter lain | huruf, angka, `.`, `_`, `/`, `-`; maks. 60 karakter format |
| `no_width` | 1–10; nomor diberi nol di depan sampai selebar ini, nomor yang lebih panjang tidak dipotong |
| Perubahan | berlaku untuk aset yang dibuat **sesudahnya**; kode aset lama tidak ditulis ulang |

Tabel `asset_code_formats` (satu baris per tenant; tanpa baris = default, `version` 0) dan `asset_code_counters` (nomor terakhir per **awalan**).

### Kontrak generator, untuk #12 (aset)

```go
code, err := tenantconfig.NextAssetCode(ctx, tx, site.Code, category.Code)
// ErrBadCodePart | ErrCodeTooLong | ErrBusy
```

1. Panggil **di transaksi yang sama** dengan `INSERT` aset (`db.InTx`, set `lock_timeout`). Jangan di luar: nomor yang terpakai oleh aset yang gagal dibuat ikut dibatalkan bersama transaksinya, sehingga tidak ada lubang nomor.
2. Argumennya kode site dan kode kategori aset itu (bentuk `^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$`, sama dengan kode di tabel site dan kategori). Kode lain ditolak `ErrBadCodePart`.
3. **Awalan** = format dengan `{SITE}` dan `{KATEGORI}` diisi dan `{NO}` dibiarkan, misalnya `HQ-IT-{NO}`. Nomor berjalan terpisah per awalan, mulai dari 1, tidak pernah dipakai ulang. Format `AST-{SITE}-{NO}` berbagi satu penghitung untuk semua kategori di site itu. Format baru otomatis mulai dari 1 untuk awalannya sendiri.
4. Baris penghitung terkunci sampai transaksi aset selesai, jadi dua pembuatan aset bersamaan pada awalan yang sama diserialkan dan tidak pernah mendapat kode yang sama. Pembuatan aset di awalan lain tidak saling menunggu.
5. Kode maksimal `tenantconfig.MaxCodeLen` (100). Lebih dari itu `ErrCodeTooLong`.
6. `UNIQUE (tenant_id, asset_code)` di tabel aset tetap wajib sebagai pagar terakhir, misalnya untuk kode yang diketik atau diimpor.
7. Pratinjau memakai `Format.Render` yang sama dengan generator, jadi apa yang terlihat di layar adalah yang akan keluar.

## 2. Daftar kondisi aset

Tabel `asset_conditions`: `code` (huruf besar, angka, `_`, maks. 30; tidak bisa diubah setelah dibuat), `name` (maks. 100), `severity` 0–100 (0 terbaik; mengurutkan daftar), `is_active`, `version`.

- Tenant baru otomatis mendapat `BAIK` (0), `RUSAK_RINGAN` (1), `RUSAK_BERAT` (2) lewat trigger pada `tenants`; tenant lama diisi oleh migrasi. Isinya boleh diubah dan ditambah.
- Hapus hanya berhasil kalau belum ada yang merujuk (`409 in_use`), kalau sudah dipakai: nonaktifkan. Menonaktifkan tidak mengubah referensi yang sudah ada.
- Daftarnya pendek, jadi tanpa paging.

### Wajib untuk modul berikutnya

Aset (#12), laporan kerusakan, dan hasil Work Order:

1. FK komposit `(tenant_id, condition_id)` ke `asset_conditions (tenant_id, id)`, tanpa `CASCADE`/`SET NULL`, plus index `(tenant_id, condition_id)`.
2. Saat membuat atau mengubah referensi **baru**, di transaksi yang sama: `tenantconfig.LockConditionForUse(ctx, tx, id)` (`ErrNotFound`, `ErrInactive`).
3. Tenant boleh menghapus atau menonaktifkan semua kondisi. Aset yang kondisinya belum diisi harus tetap bisa dibuat, jadi kolom kondisi di aset boleh `NULL`; jangan mengandalkan kode `BAIK` ada.
4. Pilihan di UI memakai `GET /asset-conditions?active=true`.

## 3. Kode kerusakan

Tabel `failure_codes`, satu tabel tiga tingkat: `kind` = `SYMPTOM` (gejala) → `CAUSE` (penyebab) → `ACTION` (tindakan).

- Induk harus tepat satu tingkat di atas: penyebab di bawah gejala, tindakan di bawah penyebab, gejala tanpa induk. Dijaga **database** lewat FK komposit `(tenant_id, parent_id, parent_kind)` dan CHECK, bukan hanya kode.
- `code` (maks. 30) unik **di antara saudaranya** (satu induk), jadi penyebab `C01` boleh ada di bawah dua gejala. Dua gejala tidak boleh sama kodenya.
- `kind` dan induk tidak bisa diubah setelah dibuat; `code`, `name`, dan `is_active` bisa.
- Hapus ditolak (`409 in_use`) selama masih punya turunan atau sudah dirujuk. Hapus dari bawah ke atas, atau nonaktifkan.
- Daftar API memuat semuanya (maks. 5000), urut gejala, penyebab, tindakan, lalu kode. Susunan pohon dibuat klien dengan `parent_id`.

### Wajib untuk modul berikutnya

Laporan kerusakan dan Work Order: FK komposit `(tenant_id, failure_*_id)` ke `failure_codes (tenant_id, id)` (RESTRICT) dan index. Pastikan tingkatnya cocok dengan kolomnya (kolom gejala hanya menerima `SYMPTOM`, dan seterusnya), mis. dengan FK ke `(tenant_id, id, kind)` ditambah kolom `kind` konstan.

## API (`/api/v1`)

| Endpoint | Izin |
|---|---|
| `GET /asset-code-format` | punya `asset.read`, `asset.manage`, atau `tenant.settings.manage` di cakupan mana pun |
| `PUT /asset-code-format`, `POST /asset-code-format/preview` | `tenant.settings.manage` se-tenant |
| `GET /asset-conditions[?active=]`, `GET /asset-conditions/{id}` | punya `asset.read`, `asset.manage`, `wo.read`, `damage_report.create`, atau `tenant.settings.manage` di cakupan mana pun |
| `GET /failure-codes[?kind=&parent_id=&active=]`, `GET /failure-codes/{id}` | punya `damage_report.create`, `wo.read`, `wo.create`, `wo.execute`, atau `tenant.settings.manage` di cakupan mana pun |
| `POST`, `PUT /{id}`, `DELETE /{id}` untuk kondisi dan kode kerusakan | `tenant.settings.manage` se-tenant |

- Format: `{format, no_width, version}`. `version` 0 berarti masih default dan membuat barisnya; selanjutnya wajib versi terakhir (`409 version_conflict` kalau basi). Respons juga memuat `configured` dan `example` (kode pertama untuk site `HQ`, kategori `IT`).
- Pratinjau: `{format, no_width, site_code?, category_code?}` → `{code, next}`, tidak menyimpan apa pun.
- Kondisi: `{code, name, severity, is_active}`; `PUT` wajib `version` dan `is_active`, dan tidak menerima `code`.
- Kode kerusakan: buat dengan `{kind, parent_id, code, name, is_active}`; `PUT` hanya `{code, name, is_active, version}` (mengirim `kind` atau `parent_id` ditolak `422 not_allowed`).
- Error: `422 validation_failed` (isi `fields`), `409 code_taken | version_conflict | in_use`, `503 busy` (coba lagi).

## Layar web

Menu **Konfigurasi tenant** (`/pengaturan/konfigurasi`): tiga bagian di satu halaman. Format dengan pratinjau langsung, daftar kondisi dengan form tambah/ubah/hapus, dan pohon kode kerusakan dengan tombol tambah turunan. Pembaca tanpa `tenant.settings.manage` hanya melihat.

## Belum dicakup

- Audit log perubahan konfigurasi belum ditulis (store belum menerima aktor), lihat [riwayat-audit.md](riwayat-audit.md).
- Token lain (tahun, departemen) dan penghitung yang di-reset per tahun.
- Penulisan ulang kode aset lama setelah format berubah.
