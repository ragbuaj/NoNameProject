# ADR-0009: Engine approval berlapis yang dikonfigurasi per tenant (MVP)

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Setiap perusahaan punya aturan persetujuan berbeda (berdasarkan nilai biaya, site, atau jenis dokumen). Approval dibutuhkan untuk Work Order, WO darurat, mutasi antar site, penyesuaian opname, dan penghapusan aset.

## Keputusan

Membangun engine approval generik di MVP:
- Aturan = jenis dokumen + kondisi (biaya, site, kategori, prioritas) + langkah berurutan
- Approver ditentukan lewat role + site, atau user tertentu
- Ada delegasi berperiode, pengingat, dan eskalasi saat timeout
- Aturan dipotret saat dokumen diajukan
- Self-approval dilarang
- Perubahan material setelah disetujui memicu approval ulang

## Alternatif yang dipertimbangkan

### Approval satu tingkat yang di-hardcode
- **Kelebihan**: cepat dibuat
- **Kekurangan**: tidak sesuai kebutuhan pelanggan yang berbeda-beda
- **Kenapa tidak**: harus ditulis ulang begitu pelanggan kedua datang

### Workflow engine eksternal (Camunda, Temporal)
- **Kenapa tidak**: berlebihan dan berat untuk aturan berurutan sederhana

## Konsekuensi

### Positif
- Pelanggan mengatur sendiri tanpa perubahan kode
- Satu mekanisme untuk semua jenis dokumen

### Negatif
- Cakupan MVP bertambah. Langkah paralel, kondisi rumus bebas, dan desainer visual ditunda

### Risiko
- Dokumen macet karena approver tidak tersedia → mitigasi: delegasi, timeout, dan eskalasi
- Aturan diubah di tengah jalan → mitigasi: snapshot aturan per pengajuan
