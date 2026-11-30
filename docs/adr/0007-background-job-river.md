# ADR-0007: Background job dengan River (antrean berbasis PostgreSQL)

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Dibutuhkan job untuk generator WO terjadwal, pengingat dan eskalasi approval, import Excel, dan notifikasi. Job sering harus dibuat bersamaan dengan perubahan data, dan tidak boleh hilang atau jalan dobel walaupun server lebih dari satu.

## Keputusan

Memakai River (MPL-2.0) sebagai antrean job di PostgreSQL. Job dimasukkan dalam transaksi yang sama dengan perubahan datanya. Setiap job membawa `tenant_id` dan harus idempoten. River Pro (berbayar) tidak dipakai.

## Alternatif yang dipertimbangkan

### Redis + Asynq
- **Kekurangan**: tambah satu layanan, dan job tidak bisa ikut transaksi database
- **Kenapa tidak**: berisiko ada data tanpa job, atau job tanpa data

### Temporal
- **Kekurangan**: operasionalnya berat untuk kebutuhan MVP
- **Kenapa tidak**: berlebihan untuk sekarang

## Konsekuensi

### Positif
- Tidak ada layanan tambahan, dan job atomik dengan datanya
- Cocok dengan instance khusus yang sederhana

### Negatif
- Beban antrean ada di database utama

### Risiko
- Kewajiban MPL-2.0 → hanya berlaku kalau file kode River dimodifikasi, dan kita memakainya tanpa modifikasi
- Job berjalan tanpa konteks tenant → mitigasi: argumen job wajib punya `tenant_id`, dan worker memakai helper transaksi tenant
