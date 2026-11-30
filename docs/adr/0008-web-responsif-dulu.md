# ADR-0008: MVP memakai web responsif, aplikasi mobile native menyusul

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Pekerjaan lapangan (stock opname, mengerjakan WO, lapor kerusakan) dilakukan di HP, kadang di tempat dengan sinyal buruk. Aplikasi native dengan offline penuh butuh waktu dan proses rilis ke store.

## Keputusan

MVP hanya web responsif. Halaman lapangan didesain mobile-first. Scan QR lewat kamera browser (wajib HTTPS) dengan cadangan input manual. Hasil scan opname disimpan dulu di IndexedDB lalu dikirim per batch. Sejak awal API memakai versi (`/api/v1`) dan idempotency key, supaya aplikasi React Native (Expo) nanti memakai API yang sama.

## Alternatif yang dipertimbangkan

### Aplikasi native offline sejak MVP
- **Kelebihan**: andal di lokasi tanpa sinyal
- **Kekurangan**: dua aplikasi dibangun sekaligus, rilis via store, plus sinkronisasi dan resolusi konflik
- **Kenapa tidak**: memperlambat MVP

### PWA offline penuh
- **Kenapa tidak**: kompleksitas sinkronisasi hampir sama dengan native, dan dukungan iOS terbatas

## Konsekuensi

### Positif
- Satu codebase, rilis cepat

### Negatif
- Selain opname, fitur tidak bisa dipakai tanpa koneksi

### Risiko
- Data opname dobel saat dikirim ulang → mitigasi: idempotency key per hasil scan
