# Riwayat aset dan audit log

Acuan: [ADR-0010](adr/0010-model-aset-komponen-stok.md), [spec §8 dan §9](spec/asset-management.md). Migrasi: `00010_assets.sql` (`asset_events`) dan `00011_audit_log.sql` (`audit_log`).

Ada dua catatan, dengan pembaca yang berbeda:

| | `asset_events` | `audit_log` |
|---|---|---|
| Untuk siapa | orang yang membuka detail aset | auditor dan admin: siapa mengubah apa |
| Isi | kejadian satu aset (dibuat, dipindah, dipasang, ...) | perubahan apa pun yang penting: aset, role, penugasan, pegawai, ... |
| Milik | modul aset | semua modul, lewat satu helper |
| Tampil di | linimasa "Riwayat" di detail aset (`GET /api/v1/assets/{id}/events`) | belum ada layar atau API baca (lihat Batasan) |

Keduanya **hanya bisa ditambah**. Satu perubahan pada aset menulis keduanya di transaksi yang sama dengan perubahannya: kalau perubahan gagal atau dibatalkan, tidak ada baris yang tertinggal. Event pasang/lepas dari #12 dipakai apa adanya; tidak ada jalur kedua.

## Tidak bisa diubah, dijaga di database

Berlaku untuk `asset_events` dan `audit_log`, dan dibuktikan test integrasi (`audit_integration_test.go`, `TestDatabaseGuards` di test aset):

- Role aplikasi (`app_runtime`) hanya punya `SELECT` dan `INSERT` pada kolom yang boleh diisi. `UPDATE`, `DELETE`, dan `TRUNCATE` ditolak (`42501`).
- Trigger menolak `UPDATE`, `DELETE`, dan `TRUNCATE` untuk siapa pun, **termasuk pemilik tabel** (`42501`, "append-only").
- RLS `FORCE` per tenant. `tenant_id` tidak bisa diisi aplikasi; nilainya dari transaksi (`db.InTx`).
- Tabel uji boleh dibersihkan hanya dengan menonaktifkan trigger di dalam satu transaksi pemilik (pola `dropAudit` di test). Itu bukan jalur aplikasi.

## Tabel `audit_log`

| Kolom | Keterangan |
|---|---|
| `tenant_id` | dari transaksi |
| `actor_user_id` | pengguna yang mengubah; `NULL` = platform sendiri (bootstrap admin pertama). Tanpa FK: jejak harus hidup lebih lama dari baris pengguna |
| `action` | `benda.kata_kerja` huruf kecil, mis. `asset.updated` (dicek `CHECK`) |
| `entity_type`, `entity_id` | jenis dan id record yang berubah (`entity_id` boleh `NULL`) |
| `occurred_at` | waktu transaksi |
| `data` | objek JSON kecil, maks. 8 KB (dicek `CHECK`) |

### Aksi yang sudah ditulis

| Modul | Aksi |
|---|---|
| Aset | `asset.created`, `asset.updated` (jenis event yang ditulis, tanpa nilai), `asset.installed`, `asset.removed` |
| Lampiran aset | `attachment.added`, `attachment.removed` (tanpa nama file; juga event `ATTACHMENT_ADDED`/`ATTACHMENT_REMOVED` di riwayat aset) |
| Meter aset ([meter.md](meter.md)) | `meter.created`, `meter.reset` (nilai `from`/`to`, tanpa alasan; juga event `METER_ADDED`/`METER_RESET`; pembacaan biasa tidak diaudit satu per satu, log meter sudah append-only) |
| Role dan penugasan | `role.created`, `role.duplicated`, `role.updated` (sebelum/sesudah izin), `role.deleted`, `role_assignment.created`, `role_assignment.deleted` |
| Bootstrap admin | `role_assignment.created` dengan aktor platform (hanya kalau penugasan benar-benar baru) |
| Pegawai | `employee.created`, `employee.updated` (nama field saja), `employee.linked`, `employee.unlinked` |

## Kontrak untuk modul berikutnya

Paketnya `internal/db/audit`:

```go
err := s.db.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
	// ... ubah datanya ...
	return audit.Record(ctx, tx, audit.Entry{
		Actor:      actor,                 // pengguna dari request; uuid.Nil hanya untuk platform
		Action:     "work_order.closed",   // benda.kata_kerja
		EntityType: "work_order",
		EntityID:   wo.ID,
		Data:       map[string]any{"status": "CLOSED", "site_id": wo.SiteID.String()},
	})
})
```

Aturan:

1. **Panggil di transaksi yang sama** dengan perubahan, setelah perubahannya berhasil dan sebelum fungsi mengembalikan. Kalau `Record` gagal, kembalikan errornya: seluruh transaksi dibatalkan. Jangan menelan error audit.
2. **Aktor selalu pengguna yang login.** Store yang belum menerima `actor` harus diubah supaya menerimanya; jangan mengisi `uuid.Nil` untuk request.
3. **Data minimal.** Isi dengan id, kode, status, dan **nama** field yang berubah. Jangan nilai pribadi atau sensitif. `Record` menolak (`ErrSensitiveKey`) kunci yang mengandung `password`, `secret`, `token`, `npwp`, `tax`, `email`, `phone`, `contact`, `cost`, `nik`, `address` (di kedalaman berapa pun). Contoh: pada pembaruan vendor tulis `{"fields": ["name", "tax_id"]}`, bukan nilainya. Daftar ini penjaga terakhir, bukan izin untuk menaruh nilai pribadi di kunci lain.
4. **Satu aksi, satu baris.** Aksi yang menyentuh banyak baris (impor, aksi massal) mencatat ringkasan (jumlah, id batch), bukan satu baris per rekaman, kecuali tiap rekaman memang butuh jejak sendiri.
5. **Riwayat aset untuk orang** tetap di `asset_events`; modul yang mengubah aset (WO, mutasi, stocktake, penghapusan) menulis keduanya.
6. **Test**: setiap modul baru membuktikan baris audit muncul pada keberhasilan dan tidak ada pada kegagalan. Kalau test membersihkan tenant, pakai pola `dropAudit` (nonaktifkan trigger dalam satu transaksi pemilik).

## Batasan sekarang

- **Belum ada layar atau API baca `audit_log`.** Tabelnya sudah terisi dan terisolasi per tenant; endpoint baca butuh izin baru di katalog `internal/authz` dan satu baris di [authz.md](authz.md). PR ini tidak menambah route.
- **Vendor dan konfigurasi tenant belum tercatat.** Method store-nya belum menerima `actor` (sekitar 13 method dan banyak pemanggil test). Perlu diubah dulu; penjaga data sensitifnya sudah ada (kontak dan NPWP vendor ditolak helper).
- Kategori aset, lokasi, dan organisasi juga belum menulis audit.
- Nama aktor belum dipetakan di linimasa aset (hanya `actor_user_id`), menunggu daftar pengguna.
- Tidak ada retensi atau pengarsipan; tabel tumbuh terus. Partisi per waktu dibahas saat volumenya jelas.
