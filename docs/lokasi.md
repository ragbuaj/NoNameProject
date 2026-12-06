# Pohon lokasi

Acuan: [ADR-0002](adr/0002-hierarki-organisasi.md), [ADR-0014](adr/0014-gudang-lokasi-master-pegawai-vendor.md), [ADR-0017](adr/0017-model-izin-dan-site-bertingkat.md), [spec §3.1, §3.9, §8](spec/asset-management.md#31-hierarki-organisasi).

Lokasi adalah tempat di dalam satu site, bertingkat. Contoh: `Kantor Pusat › Gedung A › Gudang Teknik › Rak T1`. Tipe: `GEDUNG`, `LANTAI`, `RUANGAN`, `AREA`, `GUDANG`. Gudang bukan master terpisah. Urutan tipe tidak dipaksa (area boleh di bawah apa saja).

## Aturan (dijaga di database, migrasi `00007_locations.sql`)

| Aturan | Penjaga | Hasil di API |
|---|---|---|
| Induk di site yang sama | FK `locations_parent_fk (tenant_id, site_id, parent_location_id)` | `422`, `parent_location_id = not_found` |
| Tanpa siklus | trigger `locations_check_tree` | `422`, `parent_location_id = cycle` |
| Maksimal 16 tingkat | trigger yang sama | `422`, `parent_location_id = too_deep` |
| Lokasi tidak pindah site | tanpa grant `UPDATE (site_id)` | `422`, `site_id = not_allowed` |
| Kode unik per site | `locations_code_key` | `409 code_taken` |
| Lokasi yang punya bawahan, atau site yang punya lokasi, tidak bisa dihapus | FK tanpa `ON DELETE` | `409 in_use` |

Perubahan struktur satu site berjalan bergantian lewat advisory lock per site (`locations_lock_for_change`), diambil store sebelum mengunci baris. Hanya `READ COMMITTED`.

## "Gudang atau turunannya"

Kolom `warehouse_location_id` berisi gudang terdekat di atas lokasi itu (atau lokasi itu sendiri), `NULL` kalau tidak ada. Diisi trigger di transaksi yang sama saat lokasi dibuat, dipindah, atau ganti tipe; nilai yang dikirim penulis selalu diganti.

```sql
SELECT warehouse_location_id IS NOT NULL FROM locations WHERE id = $1;
```

## Wajib untuk modul berikutnya

**#22 stok**

- Saldo hanya boleh di lokasi dengan `warehouse_location_id IS NOT NULL`.
- Tambahkan juga penjaga di sisi lokasi: pindah atau ganti tipe yang mengubah gudang lokasi bersaldo harus ditolak (trigger saat `OLD.warehouse_location_id IS DISTINCT FROM NEW.warehouse_location_id`, termasuk pindah dari gudang A ke gudang B). Tanpa itu, saldo bisa tertinggal di lokasi biasa atau pindah gudang tanpa catatan mutasi.
- Saat menulis saldo, kunci baris lokasinya (`FOR SHARE`) lalu cek lagi, supaya tidak balapan dengan perubahan tipe.
- Petugas Gudang membaca lokasi lewat `org.read`.

**#12 aset dan #22**

- FK `(tenant_id, location_id)` ke `locations (tenant_id, id)` tanpa `ON DELETE`, plus index. Lokasi yang dirujuk otomatis tidak bisa dihapus (`409 in_use`).
- Site data aset = `site_id` lokasinya (spec §3.9). Lokasi tidak punya departemen.
- Nonaktif (`is_active = false`) berarti tidak boleh dipilih untuk data baru, data lama tetap. Tanda ini **tidak turun** ke bawahan di database, jadi saat memvalidasi pilihan cek juga leluhurnya.
- Web: pakai `TreeSelect` (`web/src/components/tree/`).

## API (`/api/v1`)

| Method | Path | Keterangan |
|---|---|---|
| GET | `/locations?site_id=` | seluruh pohon satu site, datar |
| POST | `/locations` | `site_id`, `type`, `code`, `name` wajib; `parent_location_id` boleh `null` |
| GET / PUT / DELETE | `/locations/{id}` | `PUT` mengganti seluruh record: `parent_location_id`, `is_active`, `version` wajib |

Izin: baca butuh `org.read` atau `location.manage` atas site-nya; tulis butuh `location.manage` atas site-nya (Manajer Site: lokasi di site-nya). Di luar scope dijawab `404` (atau `site_id = not_found`). Grant yang dibatasi departemen tidak menjangkau lokasi.

## Layar web

Menu **Lokasi** (`/master/lokasi`): pilih perusahaan dan site, pohon lokasi, form detail dengan tipe dan pilihan induk. Layar ini juga butuh `org.read` untuk memuat daftar perusahaan dan site (semua role bawaan punya); custom role yang hanya punya `location.manage` cuma bisa memakai API.

## Belum dicakup

- Audit log dan pagination (seluruh pohon satu site dikirim sekaligus).
- Import Excel lokasi sudah ada: [import.md](import.md).
- Batas jumlah lokasi per site dan `statement_timeout`.
- Membuat atau memindah lokasi di bawah site atau induk yang nonaktif masih diterima.
- Cek izin tulis memakai grant yang di-cache (maks. ±1 menit), sama seperti master organisasi.
