# ADR-0002: Hierarki Tenant → Perusahaan → Site → Lokasi

**Tanggal**: 2026-11-30
**Status**: accepted, diubah sebagian oleh [ADR-0017](0017-model-izin-dan-site-bertingkat.md) (site bisa bertingkat)
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Pelanggan bisa punya satu kantor atau banyak kantor. Satu pelanggan juga bisa berupa grup usaha dengan beberapa PT yang pembukuannya terpisah, tapi asetnya bisa dimutasi antar PT. Lokasi fisik bertingkat (gedung > lantai > ruang).

## Keputusan

Hierarki tetap: Tenant → Perusahaan → Site/Kantor → Lokasi (pohon dengan `parent_location_id`). Pelanggan satu kantor tetap punya satu site. Lokasi, custodian (pemegang), dan departemen/pusat biaya disimpan sebagai tiga atribut terpisah di aset.

## Alternatif yang dipertimbangkan

### Tenant = perusahaan (tanpa level perusahaan)
- **Kelebihan**: lebih sederhana
- **Kekurangan**: grup usaha harus berlangganan per PT, dan mutasi antar PT jadi lintas tenant
- **Kenapa tidak**: tidak mendukung grup usaha, padahal penting untuk akuntansi ERP nanti

### Mode khusus "satu kantor" tanpa site
- **Kelebihan**: UI lebih sederhana untuk pelanggan kecil
- **Kekurangan**: dua jalur kode, dan data harus dimigrasi saat pelanggan menambah kantor
- **Kenapa tidak**: UI cukup menyembunyikan pemilih site kalau hanya ada satu

## Konsekuensi

### Positif
- Satu desain untuk satu kantor maupun banyak kantor
- Siap untuk modul akuntansi per PT

### Negatif
- Query lokasi butuh recursive CTE

### Risiko
- Pohon lokasi yang dalam bisa lambat → mitigasi: index pada `parent_location_id`, dan pertimbangkan kolom path materialized kalau perlu
