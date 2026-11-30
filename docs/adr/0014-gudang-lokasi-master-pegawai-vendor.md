# ADR-0014: Gudang sebagai lokasi, master pegawai dan vendor

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

Melengkapi ADR-0002 (hierarki) dan ADR-0010 (model aset dan stok).

## Konteks

Saat membuat wireframe, ada tiga celah di model data:
- Saldo stok dicatat per site, padahal satu site bisa punya beberapa gudang
- Custodian aset dirujuk ke akun pengguna (`custodian_user_id`), padahal banyak pemegang aset tidak perlu login. Contohnya staf pemegang laptop atau OB pemegang kunci gudang
- Tidak ada tempat untuk mencatat pihak luar: asal pembelian aset/stok dan vendor yang mengerjakan perbaikan

## Keputusan

- **Gudang adalah lokasi** dengan tipe `GUDANG` di pohon lokasi yang sama. Rak/bin menjadi sublokasi. Saldo stok dicatat per lokasi (`stock_balances.location_id`), dan hanya lokasi `GUDANG` beserta sublokasinya yang boleh menyimpan stok
- **Master pegawai** (`employees`) terpisah dari pengguna (`users`). Pegawai bisa ditautkan ke satu akun pengguna, tapi tidak wajib. Custodian aset dan tenaga kerja WO merujuk ke pegawai. Pegawai yang keluar dinonaktifkan, tidak dihapus
- **Master vendor** (`vendors`) dengan peran supplier, penyedia jasa, atau keduanya. Dirujuk oleh aset, penerimaan stok, dan Work Order. Kontrak, SLA, dan purchase order tetap di luar MVP

## Alternatif yang dipertimbangkan

### Gudang sebagai master terpisah
- **Kelebihan**: atribut khusus gudang (kepala gudang, kapasitas) punya tempat sendiri
- **Kenapa tidak**: ada dua pohon tempat yang mirip. Saat opname dan mutasi, user bingung memilih "lokasi" atau "gudang". Atribut khusus bisa ditaruh di kolom opsional lokasi

### Custodian tetap merujuk ke pengguna
- **Kenapa tidak**: setiap pemegang aset harus dibuatkan akun. Biaya lisensi per user naik, dan akun tidak terpakai jadi risiko keamanan

### Vendor cukup teks bebas
- **Kenapa tidak**: nama vendor yang sama ditulis berbeda-beda ("PT Lift Jaya", "Lift Jaya"), jadi riwayat biaya per vendor tidak bisa dihitung

## Konsekuensi

### Positif
- Satu pohon tempat untuk aset dan stok. Opname dan transfer stok memakai konsep yang sama
- Aset bisa dipegang siapa saja tanpa akun
- Biaya dan riwayat pekerjaan per vendor bisa dilacak

### Negatif
- Aturan "hanya lokasi `GUDANG` yang boleh menyimpan stok" harus dijaga di lapisan aplikasi dan dicek lewat constraint/trigger
- Data pegawai adalah data pribadi, jadi wajib diminimalkan dan diberi akses terbatas (KanonGrid modul privacy)

### Risiko
- Pegawai keluar masih memegang aset → mitigasi: daftar "perlu serah terima" saat pegawai dinonaktifkan
- Data pegawai dobel dengan sistem HR pelanggan → mitigasi: import Excel sekarang, integrasi HR menyusul
