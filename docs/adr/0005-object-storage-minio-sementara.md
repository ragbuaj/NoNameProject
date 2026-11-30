# ADR-0005: Object storage MinIO (sementara) di balik abstraksi S3

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Aset butuh foto dan dokumen. Di cloud bersama bisa memakai S3/R2, tapi untuk development dan instance khusus butuh storage S3-compatible yang bisa di-host sendiri. MinIO berlisensi AGPL-3.0, community edition-nya masuk maintenance mode sejak Desember 2025, dan tidak lagi merilis binary/Docker image resmi yang baru.

## Keputusan

MinIO tetap dipakai untuk sementara, dengan syarat:
1. Aplikasi hanya mengakses storage lewat interface `FileStorage` dengan SDK S3 standar, tanpa fitur khusus MinIO
2. MinIO tidak dimodifikasi dan berjalan sebagai layanan terpisah
3. Versi di-pin (tidak memakai `latest`) dan CVE-nya dipantau
4. Object key diawali tenant: `tenants/{tenant_id}/...`

MinIO harus diganti paling lambat sebelum pelanggan instance khusus/on-prem pertama.

## Alternatif yang dipertimbangkan

### SeaweedFS (Apache-2.0)
- **Kelebihan**: lisensi permisif, masih aktif dikembangkan
- **Kekurangan**: setup dan operasional lebih rumit
- **Kenapa tidak (untuk sekarang)**: MinIO lebih cepat dipakai di tahap awal. SeaweedFS tetap jadi kandidat pengganti utama

### Langsung S3 / Cloudflare R2
- **Kenapa tidak**: tidak bisa dipakai untuk instance on-prem, dan kurang praktis untuk development lokal

## Konsekuensi

### Positif
- Setup development cepat
- Penggantian nanti cukup lewat konfigurasi endpoint

### Negatif
- Patch keamanan MinIO tidak dijamin rutin

### Risiko
- Celah keamanan tanpa patch → mitigasi: MinIO tidak diekspos langsung ke internet, dan akses file lewat presigned URL berumur pendek
- Tim legal pelanggan korporat menolak komponen AGPL → mitigasi: ganti ke SeaweedFS/S3 sebelum onboarding mereka
