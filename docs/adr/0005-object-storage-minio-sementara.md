# ADR-0005: Object storage MinIO (sementara) di balik abstraksi S3

**Tanggal**: 2026-11-30 (diperbarui 2026-12-01, lihat [Riwayat perubahan](#riwayat-perubahan))
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Aset butuh foto dan dokumen. Di cloud bersama bisa memakai S3/R2, tapi untuk development dan instance khusus butuh storage S3-compatible yang bisa di-host sendiri. MinIO berlisensi AGPL-3.0, community edition-nya masuk maintenance mode sejak Desember 2025, dan tidak lagi merilis binary/Docker image resmi yang baru.

Per 2026-12-01, image resmi juga sudah tidak bisa di-pull: `minio/minio` di Docker Hub hilang (404), dan `quay.io/minio/minio` meminta login. Yang masih tersedia untuk umum:
- `pgsty/minio`: fork komunitas (dirawat tim Pigsty) yang masih merilis build baru dan menambal CVE. Lisensinya tetap AGPL-3.0, dan rilis terakhirnya `RELEASE.2026-08-04T00-00-00Z`.
- `bitnamilegacy/minio`: build lama yang dibekukan di 2025.7.23, sehingga tidak dapat patch keamanan sesudahnya.

## Keputusan

MinIO tetap dipakai untuk sementara, dengan syarat:
1. Aplikasi hanya mengakses storage lewat interface `FileStorage` dengan SDK S3 standar, tanpa fitur khusus MinIO
2. MinIO berjalan sebagai layanan terpisah, dan kita tidak memodifikasi kodenya. Image yang dipakai adalah build fork komunitas `pgsty/minio` apa adanya, tanpa patch atau build ulang dari kita
3. Versi di-pin (tidak memakai `latest`), saat ini `pgsty/minio:RELEASE.2026-08-04T00-00-00Z`, dan CVE-nya dipantau dari rilis fork tersebut
4. Object key diawali tenant: `tenants/{tenant_id}/...`

MinIO harus diganti paling lambat sebelum pelanggan instance khusus/on-prem pertama.

## Alternatif yang dipertimbangkan

### SeaweedFS (Apache-2.0)
- **Kelebihan**: lisensi permisif, masih aktif dikembangkan
- **Kekurangan**: setup dan operasional lebih rumit
- **Kenapa tidak (untuk sekarang)**: MinIO lebih cepat dipakai di tahap awal. SeaweedFS tetap jadi kandidat pengganti utama

### Langsung S3 / Cloudflare R2
- **Kenapa tidak**: tidak bisa dipakai untuk instance on-prem, dan kurang praktis untuk development lokal

### Image `bitnamilegacy/minio` (build lama yang dibekukan)
- **Kelebihan**: build dari kode MinIO asli
- **Kekurangan**: berhenti di 2025.7.23, jadi CVE yang ditemukan sesudahnya tidak akan ditambal
- **Kenapa tidak**: lebih berisiko daripada fork yang masih dirawat

### Build sendiri dari source MinIO
- **Kekurangan**: kita jadi ikut merawat pipeline build dan patch keamanan untuk komponen yang akan diganti
- **Kenapa tidak**: biayanya tidak sebanding untuk solusi sementara

## Konsekuensi

### Positif
- Setup development cepat
- Penggantian nanti cukup lewat konfigurasi endpoint

### Negatif
- Patch keamanan MinIO tidak dijamin rutin

### Risiko
- Celah keamanan tanpa patch → mitigasi: MinIO tidak diekspos langsung ke internet, dan akses file lewat presigned URL berumur pendek
- Tim legal pelanggan korporat menolak komponen AGPL → mitigasi: ganti ke SeaweedFS/S3 sebelum onboarding mereka
- Fork `pgsty/minio` berhenti dirawat atau tag-nya hilang → mitigasi: versi di-pin, job `services` di CI langsung gagal kalau image tidak bisa di-pull, dan penggantian ke SeaweedFS dipercepat
- Fork dipegang pihak ketiga, bukan vendor resmi → mitigasi: hanya dipakai untuk development dan CI, tidak di production. Instance production menunggu keputusan pengganti (lihat spec, bagian pertanyaan terbuka)

## Riwayat perubahan

- **2026-12-01**: image resmi `minio/minio` tidak bisa di-pull lagi. Syarat 2 dan 3 diperbarui: compose memakai build fork komunitas `pgsty/minio` yang di-pin, tanpa modifikasi dari kita. Ditambahkan alternatif dan risiko terkait fork. Diterapkan di `docker-compose.yml` (isu #1).
