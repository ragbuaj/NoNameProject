# Kategori aset dan field tambahan

Spesifikasi: [spec §4.1 dan §8](spec/asset-management.md#41-fondasi). Model aset: [ADR-0010](adr/0010-model-aset-komponen-stok.md). Izin: [authz.md](authz.md).

Tiap tenant membuat kategori asetnya sendiri, dan tiap kategori boleh punya **field tambahan**. Contoh: kategori Kendaraan punya "No. Rangka" (teks, wajib), kategori Laptop punya "MAC Address".

## Tabel

Migrasi `00006_asset_categories.sql`, mengikuti pola RLS di [multi-tenancy.md](multi-tenancy.md). Kategori berlaku **se-tenant**, tidak per perusahaan atau site.

| Kolom | Keterangan |
|---|---|
| `code` | unik per tenant |
| `name` | maks. 200 karakter |
| `fields` | jsonb: array definisi field, maks. 50 (termasuk yang diarsipkan) dan 64 KB |
| `is_active`, `version` | optimistic locking |

Maks. 500 kategori per tenant (`409 limit_reached`), karena daftarnya tidak dipaginasi.

## Definisi field

```json
{ "key": "fuel", "label": "Bahan bakar", "type": "choice", "required": true, "options": ["Bensin", "Solar"], "archived": false }
```

| `type` | Nilai di `custom_fields` | Aturan |
|---|---|---|
| `text` | string | maks. 500 karakter, tanpa karakter kontrol/tak terlihat |
| `number` | number | desimal biasa (bukan `1e3`), maks. 15 digit dan 6 angka di belakang koma |
| `date` | `"YYYY-MM-DD"` | tanggal yang benar-benar ada |
| `choice` | string | salah satu `options` (maks. 100) |
| `boolean` | `true`/`false` | `false` tetap dihitung terisi |

`key`: huruf kecil, angka, garis bawah, diawali huruf, maks. 40. `constructor` dan `prototype` ditolak (bentrok dengan objek JavaScript).

## Kalau definisi diubah setelah dipakai

| Perubahan | Hasil |
|---|---|
| Ganti label, urutan, wajib/opsional, daftar pilihan | boleh |
| Tambah field | boleh |
| Ganti `key` atau `type` | ditolak (`fields: removed` / `immutable`) |
| Hapus field | ditolak; **arsipkan** |
| Arsipkan | hilang dari form, nilai lama tetap tersimpan dan tidak bisa diubah |
| Hapus sebuah pilihan | nilai lama tetap sah selama tidak diubah |
| Jadikan wajib | berlaku saat aset itu disimpan berikutnya; data lama tidak diubah |

Aturan ini berlaku sejak field disimpan, walau belum ada aset yang memakainya. Field salah ketik: arsipkan.

## Dipakai modul aset (#12)

Kolom `assets.custom_fields jsonb` diisi lewat `internal/customfields`. Di dalam **satu transaksi**:

```go
cat, err := categories.LockForUse(ctx, tx, categoryID) // definisi tidak bisa berubah sampai commit
// tolak aset baru kalau !cat.IsActive
values, problems := customfields.ValidateValues(cat.Fields, body, stored) // stored = nil untuk aset baru
// problems: key field -> required | invalid | too_long | invalid_characters | archived | unknown
// atau "_" -> too_many kalau key yang dikirim lebih dari 50
// simpan values apa adanya
```

- Set `lock_timeout` di transaksi itu dan jaga tetap pendek (import: per batch kecil). Share lock yang terus tumpang tindih bisa membuat edit kategori selalu `busy`.
- `body` adalah seluruh objek `custom_fields` (ganti penuh). Field kosong tidak disimpan.
- Kalau aset pindah kategori, tentukan dulu nilai lama mana yang ikut; `stored` hanya boleh berisi key milik kategori tujuan.
- FK `(tenant_id, category_id)` ke `asset_categories (tenant_id, id)` membuat kategori yang dipakai tidak bisa dihapus (`409 in_use`). Beri index `(tenant_id, category_id)`.

## Di web

`web/src/fields/`: `DynamicFields` (input sesuai definisi) dengan `toFormValues`, `validateValues`, `toStoredValues`. Server tetap penentu. Angka boleh diketik dengan koma (`149,5`); `1.500` ditolak karena bisa berarti seribu lima ratus.

## API (`/api/v1`)

| Endpoint | Izin |
|---|---|
| `GET /asset-categories`, `GET /asset-categories/{id}` | punya `asset.read`, `asset.manage`, atau `masterdata.manage` di cakupan mana pun |
| `POST`, `PUT /{id}`, `DELETE /{id}` | `masterdata.manage` se-tenant |

`PUT` wajib mengirim `version`, `is_active`, dan `fields` lengkap. Error mengikuti bentuk umum `{ "error", "fields" }`, misalnya `{"error":"validation_failed","fields":{"fields.0.options":"required"}}`.
