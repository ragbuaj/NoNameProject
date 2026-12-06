# Impor Excel / CSV

Acuan: [spec §4.1](spec/asset-management.md), [ADR-0007](adr/0007-background-job-river.md), [lampiran-label.md](lampiran-label.md) (storage). Migrasi: `00014_imports.sql`. Kode: `internal/importfile` (baca file), `internal/db/imports` (aturan, job, store), `internal/httpapi/imports.go`, `web/src/imports`.

## Cakupan

| Jenis | Izin |
|---|---|
| `ASSET` (kode dibuat generator tenant) | `asset.manage` |
| `LOCATION` | `location.manage` |
| `EMPLOYEE` | `masterdata.manage` |
| `VENDOR` | `masterdata.manage` se-tenant |
| `STOCK` | **belum ada**: modul stok belum dibuat, jadi belum ada tabel yang bisa diisi. API menjawab `kind: not_available_yet`, layar web menampilkannya nonaktif ("menunggu modul stok"). Jenis ini ditambah bersama modul stok |

Izin per jenis sama dengan menambah satu data lewat API, dan diperiksa lagi oleh job dengan grant pengunggah **saat itu** (dicabut di tengah jalan = `FAILED forbidden`, tidak ada yang dibuat).

## Alur

1. `GET /api/v1/import-templates/{jenis}`: template CSV, baris judul saja.
2. `POST /api/v1/imports` (`kind`, `file_name`, `content_type`, `size`): catatan `UPLOADING` dan presigned PUT yang terikat ke tipe dan ukuran. Key objek dibuat server: `tenants/{tenant}/imports/{id}/source`.
3. Klien `PUT` file ke storage, lalu `POST /imports/{id}/validate`: status `VALIDATING` dan job `import.validate` masuk antrean di transaksi yang sama.
4. Job membaca file dan menjalankan **dry run** tiap baris, lalu menyimpan verdict: `VALIDATED` dengan jumlah baris benar dan salah. **Belum ada data yang dibuat.**
5. `GET /imports/{id}/rows?status=ERROR&cursor=&limit=`: pratinjau baris salah (nomor baris, kolom, kode, pesan).
6. `POST /imports/{id}/apply` (`skip_error_rows`): ada baris salah dan flag bukan `true` = `409 has_errors`. Status `APPLYING`, job `import.apply` diantrekan.
7. `APPLIED` (atau `FAILED` dengan `failure_code`). `GET /imports/{id}/result` mengunduh CSV hasil per baris.

Perpindahan status memakai `UPDATE ... WHERE status = <asal>`, jadi klik ganda tidak menjadwalkan dua job. Impor hanya terlihat oleh pengunggahnya (`404` untuk orang lain).

## Keamanan file dan data

| Hal | Cara |
|---|---|
| Batas | 5 MiB, 2000 baris, 80 kolom, 1000 karakter per sel. Tipe diikat di presigned URL, byte awal dicek, ekstensi harus cocok |
| Zip bomb | XLSX dibaca dengan anggaran hasil dekompresi (32 MiB per bagian, 64 MiB total, maks. 200 entri) |
| Makro | `vbaProject`, `macroEnabled`, tautan luar, objek tertanam = `macro_not_allowed`; DOCTYPE di XML ditolak |
| Rumus | Tidak pernah dievaluasi: hanya nilai tersimpan yang dibaca |
| CSV hasil | Sel yang diawali `=`, `+`, `-`, `@`, tab, atau CR diberi apostrof (`importfile.SafeCell`, lihat [vendor.md](vendor.md)) |
| Data pribadi | Isi baris tidak disalin ke database. `import_rows` hanya berisi nomor baris, status, kolom, dan kode galat; pesan adalah teks tetap, tidak dirangkai dari isi sel. Tidak ada NPWP atau kontak di log dan audit |
| Tenant | RLS FORCE di `import_jobs` dan `import_rows`, FK komposit `(tenant_id, ...)`, key berawalan tenant (juga `CHECK` DB). Job membawa `tenant.Job`; worker memulai dengan `args.Context(ctx)` sehingga `app.tenant_id` terisi di tiap transaksi |

## Aturan sama dengan API biasa

Tiap baris memanggil pembuat yang dipakai API (`CreateIn` di `vendors`, `locations`, `employees`, `assets`) di transaksi job, jadi aturannya satu: nama vendor unik per tenant, induk lokasi di site yang sama, nomor pegawai unik per perusahaan, kode aset dari generator tenant, `categories.LockForUse` dan `customfields.ValidateValues` untuk kolom `cf_*`, vendor harus aktif dan berperan, rantai lokasi aktif, `acquisition_cost` hanya untuk pemegang `asset.cost.read`. Scope pengimpor ikut: baris di luar scope menjadi `forbidden`.

Dry run memakai SAVEPOINT per baris di satu transaksi yang akhirnya di-rollback. Baris yang menyebut vendor atau lokasi dari baris sebelumnya di file yang sama tetap dinilai benar, dan tidak ada yang tersisa.

## Idempoten

River mengirim job minimal sekali.

- Antrean: unik per argumen (impor), 3 percobaan; setelah yang terakhir gagal impor menjadi `FAILED internal_error`. Validate yang datang saat status bukan `VALIDATING` tidak melakukan apa-apa.
- Apply memakai **satu transaksi per baris**: record dan penanda `import_rows.entity_id` (`APPLIED`) tersimpan bersama. Job yang diulang melewati baris yang sudah punya `entity_id`, jadi tidak ada data ganda.
- `sha256` file dihitung ulang sebelum menerapkan. Beda dari saat validasi = `FAILED file_changed`.
- Galat tak terduga di satu baris menjadi `unexpected` untuk baris itu; galat sementara (kunci, deadlock) membuat job diulang.

Audit lewat `audit.Record`: `import.created`, `import.validated`, `import.applied` (jumlah dan id impor), dan `<entitas>.created` dengan `import_id` untuk tiap record. Aset juga menulis event riwayat.

## Format file

Baris pertama adalah judul kolom (huruf besar kecil bebas). Kolom wajib hilang, kolom tak dikenal, atau kolom ganda membuat seluruh file `FAILED` (`missing_column`, `unknown_column`, `duplicate_column`). Nomor baris di hasil sama dengan nomor baris di Excel.

| Jenis | Kolom (`*` = wajib) |
|---|---|
| `VENDOR` | `name*`, `roles*` (`SUPPLIER`, `SERVICE`, pisah koma), `tax_id`, `contact_name`, `contact_phone`, `contact_email`, `is_active` |
| `LOCATION` | `company_code*`, `site_code*`, `parent_code`, `type*`, `code*`, `name*`, `is_active` |
| `EMPLOYEE` | `company_code*`, `site_code*`, `department_code*`, `employee_no*`, `name*`, `position`, `is_active` |
| `ASSET` | `name*`, `category_code*`, `company_code*`, `site_code*`, `location_code*`, `department_code*`, `status`, `custodian_employee_no`, `supplier_name`, `service_vendor_name`, `condition_code`, `is_tool`, `acquisition_cost`, `acquired_at`, dan `cf_<kunci>` untuk field tambahan kategori |

Boolean: `true/false`, `1/0`, `ya/tidak`, `y/n`, `aktif/nonaktif` (kosong = bawaan). Tanggal: `YYYY-MM-DD`; nomor seri tanggal Excel juga dikenali. CSV: UTF-8 (BOM boleh), pemisah `,` atau `;`. XLSX: sheet pertama.

## Menjalankan dan layar web

`cmd/migrate up` menjalankan goose, lalu migrasi River sendiri (di bawah advisory lock) dan memberi grant `river_*` ke `app_runtime`. `cmd/api` menjalankan worker (4 bersamaan) dan menghentikannya setelah server HTTP berhenti. Tabel `river_*` tidak punya `tenant_id`; test isolasi memastikan itu ([multi-tenancy.md](multi-tenancy.md)).

Menu **Impor** (`/impor`): pilih jenis, unduh template, unggah, lihat baris yang salah (isi sel tidak ditampilkan), centang "lewati baris yang salah" bila perlu, **Terapkan**, unduh hasil per baris.

## Belum dicakup

- **Stok**: menunggu modul stok. Bentuknya sama: kolom dan satu fungsi `apply` di `spec.go`.
- File sumber tidak dihapus setelah selesai dan bisa berisi data pribadi; perlu lifecycle rule bucket atau job pembersih.
- Dry run aset memegang kunci penghitung kode aset selama validasi (hingga 2000 baris), jadi pembuatan aset lain di tenant itu bisa menjawab `busy` sebentar.
- Hanya membuat data baru; tidak memperbarui yang sudah ada. Satu antrean `default`, belum ada batas impor bersamaan per tenant.
