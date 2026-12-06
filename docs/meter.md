# Meter aset (jam operasi, km)

Acuan: [spec §4.1](spec/asset-management.md), pemakai berikutnya: perawatan berbasis meter di Tahap 4 (§4.4). Migrasi: `00013_asset_meters.sql`. Kode: `internal/db/meters`, `internal/httpapi/meters.go`, `web/src/assets/MetersSection.tsx`.

## Model

Satu aset boleh punya sampai 10 meter, masing-masing dengan **nama** (unik per aset, tanpa membedakan huruf besar/kecil) dan **satuan** (`jam`, `km`, ...). Nama dan satuan tidak bisa diubah setelah dibuat: semua pembacaannya memakai satuan itu.

| Tabel | Isi |
|---|---|
| `asset_meters` | meter itu sendiri: `asset_id`, `name`, `unit`, `created_by` |
| `meter_readings` | log pembacaan, **hanya bisa ditambah**: `seq` (1, 2, 3 ... tanpa lubang), `kind` (`READING` atau `RESET`), `value`, `delta`, `read_at`, `reason` (khusus reset) |

Angka disimpan `numeric(14,2)` dan dikirim sebagai **string desimal** (`"1250.50"`), tidak pernah float: JSON number ditolak (`400 invalid_json`), dan semua hitungan dikerjakan PostgreSQL. Format yang diterima: sampai 12 digit di depan dan 2 di belakang titik, tanpa minus, tanpa notasi ilmiah.

## Aturan nilai mundur

- Pembacaan (`READING`) **tidak boleh lebih kecil** dari pembacaan sebelumnya (`422 validation_failed`, `fields.value = backwards`). Nilai sama boleh.
- Satu-satunya jalan turun adalah **reset** (`POST .../reset`): nilai baru **dan alasan** (3–200 karakter) wajib, dan reset hanya bisa dilakukan kalau meter sudah punya pembacaan. Reset masuk log seperti pembacaan lain, tidak menimpa apa pun.
- Koreksi salah ketik juga lewat pembacaan baru atau reset. Tidak ada `UPDATE` atau `DELETE`: role aplikasi tidak punya hak itu dan trigger menolaknya untuk pemilik tabel juga (`42501`).
- Waktu (`read_at`, kosong = sekarang) tidak boleh di masa depan (toleransi 1 menit) dan tidak boleh sebelum pembacaan sebelumnya (`read_at: before_previous`). Pembacaan dimasukkan berurutan.
- Aset `DIHAPUSKAN` tidak menerima meter atau pembacaan baru (`409 locked`); meter lama tetap bisa dibaca.

## Aman untuk input bersamaan

Dua lapis, dan lapis kedua tidak bergantung pada kode aplikasi:

1. **Kunci**: setiap penulisan mengunci baris aset (`FOR NO KEY UPDATE`, dengan `lock_timeout` 5 detik) sebelum membaca pembacaan terakhir. Penulis serentak antre, jadi masing-masing melihat hasil yang sebelumnya: yang nilainya kini terlalu kecil ditolak `backwards`, bukan diam-diam disimpan.
2. **Constraint di tabel**: tiap pembacaan menunjuk pendahulunya lewat FK komposit `(tenant_id, meter_id, prev_seq, prev_value, prev_read_at)`, dan `UNIQUE (tenant_id, meter_id, prev_seq)` menjamin satu pembacaan hanya punya satu penerus. `CHECK` memastikan `value >= prev_value` untuk `READING`, `seq = prev_seq + 1`, waktu tidak mundur, dan `delta` sama dengan selisihnya. Penulis yang melewati aplikasi dan membangun baris di atas pembacaan terakhir yang sama akan **menunggu yang pertama commit, lalu gagal** dengan `23505`. `ErrConflict` (`409 meter_changed`) hanya muncul kalau itu terjadi.

Buktinya ada di `internal/db/meters/*_integration_test.go`: 24 penulis serentak per ronde (log tetap rantai lurus, tiap penulis tersimpan atau ditolak `backwards`, tidak ada error lain), 16 penulis dengan nilai sama (semua masuk), reset yang berebut dengan pembacaan, dan insert mentah lewat role aplikasi yang menunggu lalu kalah.

## Kontrak untuk perawatan berbasis meter (Tahap 4)

Paket `internal/db/meters`. Dua fungsi berjalan di dalam transaksi pemanggil (`db.InTx`, jadi RLS membatasinya ke tenant) **tanpa cek scope aset**, untuk kode yang bertindak atas nama sistem seperti penjadwal PM:

```go
err := database.InTx(ctx, func(ctx context.Context, tx db.Tx) error {
	last, err := meters.LatestReading(ctx, tx, schedule.MeterID) // meters.ErrNoReadings kalau belum ada
	if err != nil { return err }

	// Pemakaian sejak servis terakhir. Simpan Seq pembacaan saat servis di jadwal.
	acc, err := meters.AccumulatedSince(ctx, tx, schedule.MeterID, meters.Since{Seq: &schedule.LastServiceSeq})
	if err != nil { return err }
	// acc.Total = "237.50" (string desimal, satuan meter), acc.ToSeq = last.Seq
	// jatuh tempo kalau acc.Total >= interval; bandingkan di SQL (numeric), bukan float.
	return nil
})
```

`Store.Latest` dan `Store.Accumulated` adalah versi yang memeriksa scope `asset.read` untuk pemanggil dari HTTP.

**Pemakaian** adalah jumlah `delta`: selisih tiap pembacaan dengan sebelumnya. Pembacaan pertama (baseline) dan **reset menambah 0**, jadi reset tidak membuat total negatif dan bagian yang hilang karena meter diganti tidak ditebak. Contoh: 100 → 150 → 200 → reset ke 10 → 40 memberi pemakaian 50 + 50 + 0 + 30 = **130**; sejak pembacaan ke-3 (200) = 30.

Titik awal (`Since`) salah satu:

- `Seq`: setelah pembacaan ber-`seq` itu (0 = dari awal). **Pilihan utama**: simpan `Seq` pembacaan saat servis terakhir, hasilnya tepat. `ErrNotFound` kalau `Seq` melewati log.
- `At`: setelah pembacaan terakhir yang `read_at`-nya ≤ waktu itu. Hanya seteliti pembacaan di sekitarnya (tidak ada interpolasi).

Hasil `Accumulation`: `Total`, `FromSeq`, `ToSeq`, dan `Resets` (jumlah reset di rentang itu, supaya pemanggil tahu meternya pernah diganti).

Catatan untuk Tahap 4: memicu WO dari meter harus idempoten per `(jadwal, ToSeq)` atau per jendela interval, karena pembacaan baru bisa datang kapan saja.

## API (`/api/v1`)

| Endpoint | Izin |
|---|---|
| `GET /assets/{id}/meters` (dengan pembacaan terakhir), `GET /assets/{id}/meters/{meterId}/readings?cursor=&limit=` (terbaru dulu, `cursor` = `seq` halaman sebelumnya) | `asset.read`, dibatasi scope data aset induk |
| `POST /assets/{id}/meters` (`name`, `unit`, `initial_value` opsional), `POST .../readings` (`value`, `read_at` opsional), `POST .../reset` (`value`, `reason`, `read_at` opsional) | `asset.manage`, dibatasi scope data aset induk |

Kesalahan: `404 not_found` (juga untuk di luar scope), `409` `locked` / `too_many_meters` / `meter_name_taken` / `meter_changed`, `422 validation_failed` dengan `fields` (`value`: `invalid`/`backwards`/`no_baseline`; `reason`: `required`/`too_short`/`too_long`; `read_at`: `future`/`before_previous`), `503 busy`.

## Riwayat dan audit

- Event aset: `METER_ADDED` dan `METER_RESET` (nama meter saja). Pembacaan biasa **tidak** jadi event, karena akan menenggelamkan linimasa; log meter sendiri adalah catatannya.
- Audit (`audit.Record`, entitas `asset_meter`): `meter.created` (satuan) dan `meter.reset` (nilai `from` dan `to`, tanpa alasan, karena alasan teks bebas dan tersimpan di pembacaannya). Pembacaan biasa tidak diaudit satu per satu (aturan 4 di [riwayat-audit.md](riwayat-audit.md)): `meter_readings` sudah append-only dan mencatat siapa (`recorded_by`) dan kapan (`recorded_at`).

## Web

Panel **Meter** di detail aset: nilai terakhir dan satuan, tombol **Catat** (pembacaan), **Reset** (nilai baru dan alasan), **Riwayat** (log, muat lagi), dan **Tambah meter** untuk pemegang `asset.manage`. Nilai dikirim sebagai string dan ditampilkan dengan format Indonesia (`1.250,5`) tanpa mengubahnya jadi float.

## Batasan sekarang

- Hanya `asset.manage` yang bisa mencatat. Teknisi (`wo.execute`) mengisi meter lewat WO di Tahap 4; izin tersendiri belum ada di katalog.
- Tidak ada impor massal pembacaan atau perangkat IoT; pembacaan harus berurutan waktu.
- Meter tidak bisa dihapus atau diganti nama. Meter yang salah dibuat dibiarkan tanpa pembacaan baru (atau direset).
