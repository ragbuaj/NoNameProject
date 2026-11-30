# ADR-0011: Semua pekerjaan lewat Work Order, dengan jalur darurat retroaktif

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Perbaikan, perawatan, dan pengecekan ada yang terjadwal dan ada yang spontan, dan semuanya harus dimulai dari rencana kerja. Tapi kejadian darurat (misalnya pipa bocor tengah malam) tidak bisa menunggu rencana dan approval.

## Keputusan

Laporan kerusakan (spontan) dan jadwal perawatan (terjadwal) sama-sama menghasilkan Work Order berisi rencana kerja (tugas, estimasi part/alat/teknisi/biaya) yang melewati approval. WO darurat boleh langsung dikerjakan, lalu rencananya dilengkapi dan approval berjalan retroaktif, dengan tanda `is_emergency`. Status dan transisi WO didefinisikan eksplisit di satu tempat.

## Alternatif yang dipertimbangkan

### Rencana wajib tanpa pengecualian
- **Kenapa tidak**: operasional macet di kondisi darurat, dan user akan mencatat di luar sistem

### Perbaikan spontan tanpa WO
- **Kenapa tidak**: riwayat aset dan pemakaian part jadi tidak lengkap

## Konsekuensi

### Positif
- Satu sumber riwayat untuk semua pekerjaan
- Estimasi dan aktual bisa dibandingkan

### Negatif
- Jalur darurat bisa disalahgunakan

### Risiko
- Penyalahgunaan WO darurat → mitigasi: laporan dan audit WO darurat per site
