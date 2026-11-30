# ADR-0012: Hasil stock opname lewat rekonsiliasi dan approval

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Stock opname mengecek apakah lokasi dan kondisi aset sesuai data. Hasil hitung bisa salah (salah scan, petugas keliru), dan perubahan data master aset berdampak ke riwayat, biaya, dan audit.

## Keputusan

Hasil opname tidak pernah langsung mengubah data master. Sistem membuat rekonsiliasi otomatis (sesuai, pindah lokasi, tidak ditemukan, tidak terdaftar, kondisi berbeda). Usulan penyesuaian lalu melewati approval sebelum diterapkan dan dicatat di riwayat aset.

## Alternatif yang dipertimbangkan

### Scan langsung memperbarui lokasi/kondisi
- **Kelebihan**: cepat
- **Kenapa tidak**: kesalahan petugas langsung merusak data, dan tidak ada kontrol

## Konsekuensi

### Positif
- Data master terlindungi, dan setiap penyesuaian bisa ditelusuri

### Negatif
- Ada langkah tambahan sebelum data benar-benar ter-update

### Risiko
- Penyesuaian menumpuk tanpa diproses → mitigasi: timeout dan eskalasi approval (ADR-0009)
