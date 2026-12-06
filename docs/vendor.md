# Master vendor / supplier

Keputusan arsitekturnya ada di [ADR-0014](adr/0014-gudang-lokasi-master-pegawai-vendor.md). Spesifikasinya di [spec §3.8 dan §8](spec/asset-management.md#38-vendor--supplier). Izin: [authz.md](authz.md).

**Vendor** = pihak luar tempat tenant membeli (`SUPPLIER`) atau yang dipekerjakan (`SERVICE`), atau keduanya. Contoh: "PT Lift Jaya" mengerjakan servis lift (`SERVICE`).

Kontrak, SLA, dan purchase order di luar MVP.

## Tabel

Migrasi `00008_vendors.sql`, mengikuti pola RLS di [multi-tenancy.md](multi-tenancy.md). Vendor berlaku **se-tenant**.

| Kolom | Keterangan |
|---|---|
| `name` | maks. 200; unik per tenant tanpa membedakan huruf besar/kecil, spasi ganda dirapatkan |
| `name_key` | `lower(name)`, dihitung database; urutan daftar dan cursor |
| `is_supplier`, `is_service` | minimal satu `true`; di API menjadi `roles` |
| `tax_id` | opsional, maks. 40; tidak hanya NPWP (vendor luar negeri formatnya lain); boleh sama antar vendor |
| `contact_name`, `contact_phone`, `contact_email` | opsional, satu kontak kerja |
| `is_active`, `version` | optimistic locking |

## Data pribadi

- Hanya satu kontak (nama, telepon, email). Tanpa alamat, tanpa daftar kontak, tanpa catatan bebas.
- Kontak dan `tax_id` (untuk usaha perorangan bisa sama dengan NIK) hanya dikirim ke pemegang `masterdata.manage`, `asset.manage`, `stock.move`, atau `wo.create`. Pembaca lain tidak menerima field itu sama sekali.
- Izin itu berlaku walau hanya dimiliki di satu site atau departemen, karena vendor data se-tenant. Role custom bercakupan sempit dengan `stock.move` atau `wo.create` tetap melihat kontak semua vendor.
- Pencarian hanya mencocokkan nama, jadi kontak yang disembunyikan tidak bisa ditebak lewat `?q=`.
- Nilai tidak ditulis ke log atau pesan error. Respons memakai `Cache-Control: no-store`.
- Permintaan hapus data: hapus vendornya; kalau sudah dirujuk, kosongkan kontak (dan `tax_id`) lalu nonaktifkan.

## Nonaktif dan hapus

- `DELETE` hanya berhasil kalau belum ada yang merujuk (untuk salah entri). Kalau sudah dirujuk: `409 in_use`, nonaktifkan.
- Menonaktifkan atau mencabut peran tidak mengubah referensi yang sudah ada.

## Wajib untuk modul berikutnya

Aset (#12: supplier, vendor servis), penerimaan stok, dan Work Order:

1. FK komposit `(tenant_id, vendor_id)` ke `vendors (tenant_id, id)`, tanpa `ON DELETE CASCADE`/`SET NULL` (`RESTRICT` atau bawaan sama-sama jadi `409 in_use`), plus index `(tenant_id, vendor_id)`.
2. Saat membuat referensi **baru**, panggil di transaksi yang sama (set `lock_timeout`, tx pendek):

   ```go
   err := vendors.LockForUse(ctx, tx, vendorID, vendors.RoleSupplier) // atau RoleService
   // vendors.ErrNotFound | ErrInactive | ErrWrongRole
   ```

3. Pilihan di UI memakai `?role=SUPPLIER&active=true` (atau `SERVICE`).
4. `vendors.Store` selalu mengembalikan kontak dan `tax_id`. Endpoint atau export yang menyertakan data vendor wajib menyaringnya seperti `vendorView` di `httpapi/vendors.go`; jangan menyerialkan `vendors.Vendor` langsung.
5. Export CSV/Excel wajib meng-escape nilai yang diawali `=`, `+`, `-`, atau `@` (formula injection).

## API (`/api/v1`)

| Endpoint | Izin |
|---|---|
| `GET /vendors?role=&active=&q=&cursor=&limit=`, `GET /vendors/{id}` | punya `asset.read`, `wo.read`, `asset.manage`, `stock.move`, `wo.create`, atau `masterdata.manage` di cakupan mana pun |
| `POST`, `PUT /{id}`, `DELETE /{id}` | `masterdata.manage` se-tenant |

- Daftar urut nama; `limit` 1–200 (default 50); `next_cursor` `null` di halaman terakhir. Cursor yang barisnya sudah dihapus menghasilkan halaman kosong.
- Body: `{name, roles, tax_id, contact: {name, phone, email}, is_active}`. `PUT` wajib mengirim `version`, `is_active`, `tax_id`, dan ketiga field `contact`.
- Error field kontak memakai kunci `contact_name`, `contact_phone`, `contact_email`.
- Error 409: `name_taken`, `version_conflict`, `in_use`.

## Layar web

Menu **Vendor** (`/master/vendor`): daftar dengan pencarian, filter peran dan status. Form tambah/ubah/hapus hanya untuk pemegang `masterdata.manage` se-tenant.

## Belum dicakup

- Audit log perubahan vendor belum ditulis (store belum menerima aktor), lihat [riwayat-audit.md](riwayat-audit.md). Kontak dan NPWP tidak boleh masuk payload audit.
- Retensi/anonimisasi otomatis. Import Excel vendor sudah ada: [import.md](import.md).
