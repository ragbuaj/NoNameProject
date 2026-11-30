# ADR-0013: Kebijakan lisensi dependency

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Produk ini komersial dan tertutup, dan akan di-deploy di instance khusus pelanggan. Beberapa library populer sudah berubah lisensi (PrimeVue 5.x, Zitadel v3, MinIO). Tim legal pelanggan korporat sering menolak komponen AGPL.

## Keputusan

- Dependency di dalam aplikasi hanya boleh berlisensi permisif (MIT, Apache-2.0, BSD, ISC, PostgreSQL) atau MPL-2.0 tanpa modifikasi
- AGPL/GPL tidak boleh masuk ke aplikasi. Layanan terpisah berlisensi AGPL yang tidak dimodifikasi hanya boleh sebagai pengecualian yang dicatat di ADR (saat ini: MinIO lewat build fork komunitas `pgsty/minio`, ADR-0005)
- Lisensi dicek dari file LICENSE pada versi yang dipakai, bukan dari ingatan atau artikel lama
- CI menjalankan pengecek lisensi (`go-licenses` untuk Go, `license-checker` untuk npm) dan gagal kalau ada lisensi di luar daftar

## Alternatif yang dipertimbangkan

### Cek manual saat menambah library
- **Kenapa tidak**: dependency transitif tidak terlihat, dan perubahan lisensi di versi baru mudah terlewat

## Konsekuensi

### Positif
- Aman dijual ke korporat, dan tidak ada biaya lisensi tersembunyi

### Negatif
- Beberapa library bagus tidak bisa dipakai

### Risiko
- Library berubah lisensi saat upgrade → mitigasi: versi di-pin, dan pengecek lisensi di CI berjalan di setiap upgrade
