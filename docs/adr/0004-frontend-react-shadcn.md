# ADR-0004: Frontend React + Vite (SPA) + shadcn/ui

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Aplikasi ERP ada di balik login, jadi tidak butuh SEO maupun server rendering. Isinya didominasi tabel, form, filter, dan tree. Aplikasi mobile native menyusul (ADR-0008), dan sebaiknya bisa berbagi pola dan skema dengan web.

## Keputusan

Web memakai React + TypeScript, dibangun sebagai SPA dengan Vite. Komponen UI pakai shadcn/ui (Radix + Tailwind), ditambah TanStack Table, TanStack Query, TanStack Router (atau React Router), React Hook Form, dan Zod. Hasil build bisa ditanam ke binary Go (`embed.FS`).

## Alternatif yang dipertimbangkan

### Vue 3 + PrimeVue
- **Kelebihan**: komponen ERP lengkap
- **Kekurangan**: PrimeVue 5.x memakai Community License dengan batas organisasi, dan di atas batas itu wajib lisensi komersial per developer
- **Kenapa tidak**: risiko biaya lisensi saat bisnis tumbuh

### Vue 3 + Element Plus
- **Kelebihan**: MIT, komponen ERP lengkap (tree select, tabel virtual)
- **Kenapa tidak**: dipilih React supaya satu ekosistem dengan React Native

### Next.js
- **Kenapa tidak**: server rendering tidak dibutuhkan, dan menambah satu server Node di setiap instance

## Konsekuensi

### Positif
- Kode komponen ada di repo kita, jadi tidak ada risiko perubahan lisensi
- Tipe dan skema Zod bisa dibagi dengan aplikasi React Native

### Negatif
- Harus merakit sendiri: data table generik, tree select, kalender jadwal, renderer field dinamis

### Risiko
- Komponen dasar dibangun terburu-buru lalu tidak konsisten → mitigasi: dibangun sekali di tahap fondasi, sebelum layar fitur
