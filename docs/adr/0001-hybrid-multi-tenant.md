# ADR-0001: Multi-tenant hybrid (tabel bersama + RLS, opsi instance khusus)

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Produk ini SaaS untuk banyak perusahaan. Sebagian besar pelanggan UKM–menengah butuh biaya rendah dan update cepat, sedangkan pelanggan korporat/BUMN sering menuntut data dan server terpisah. Kode single-tenant sangat mahal diubah jadi multi-tenant belakangan, sedangkan kode multi-tenant bisa dijalankan sebagai instance dengan satu tenant.

## Keputusan

Kode ditulis multi-tenant: semua tabel bisnis punya `tenant_id` dan dilindungi PostgreSQL Row-Level Security. Kode yang sama di-deploy dengan dua cara: cloud bersama (mayoritas pelanggan) dan instance khusus per pelanggan (paket premium, berisi satu tenant).

## Alternatif yang dipertimbangkan

### Satu instance untuk semua (murni multi-tenant)
- **Kelebihan**: operasional dan biaya paling ringan
- **Kekurangan**: tidak bisa melayani pelanggan yang menuntut data terpisah
- **Kenapa tidak**: menutup pasar korporat

### Instance per perusahaan (murni single-tenant)
- **Kelebihan**: kode sederhana, isolasi fisik
- **Kekurangan**: biaya server per pelanggan, deploy/migrasi/monitoring N kali, makin berat seiring jumlah pelanggan
- **Kenapa tidak**: tidak skalabel secara operasional, dan sulit pindah ke multi-tenant nanti

### Schema atau database per tenant dalam satu deployment
- **Kelebihan**: isolasi lebih kuat
- **Kekurangan**: migrasi harus dijalankan ke ratusan schema/DB
- **Kenapa tidak**: kompleksitas operasional tinggi, dan kebutuhan isolasi kuat sudah terjawab oleh opsi instance khusus

## Konsekuensi

### Positif
- Biaya per pelanggan rendah di cloud bersama
- Pelanggan bisa dipindah ke instance khusus dengan export/import berdasarkan `tenant_id`
- Satu codebase, satu skema

### Negatif
- Setiap query, job, cache key, object key, dan log wajib sadar tenant
- Butuh disiplin: akses DB hanya lewat helper transaksi yang menjalankan `set_config('app.tenant_id', ..., true)`

### Risiko
- Kebocoran data antar tenant karena bug → mitigasi: RLS di database (bukan hanya filter di aplikasi), test isolasi tenant otomatis, dan `SET LOCAL` di dalam transaksi supaya tidak bocor lewat connection pool
- Noisy neighbor → mitigasi: kuota dan antrean job per tenant
