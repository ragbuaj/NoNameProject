# ADR-0003: Backend Go + PostgreSQL (sqlc, pgx, goose)

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Desain multi-tenant bergantung pada Row-Level Security PostgreSQL (ADR-0001). Instance khusus butuh paket deploy yang ringan dan hemat resource. Migrasi harus bisa dijalankan otomatis ke banyak instance.

## Keputusan

Backend memakai Go dengan database PostgreSQL. Akses DB pakai sqlc (SQL ditulis langsung, kode Go type-safe digenerate) dan pgx. Migrasi pakai goose (MIT), dan policy RLS ditulis sebagai SQL biasa di file migrasi.

## Alternatif yang dipertimbangkan

### TypeScript (NestJS + Prisma)
- **Kelebihan**: satu bahasa dengan frontend
- **Kekurangan**: Prisma butuh trik untuk `SET LOCAL` per transaksi, dan RAM per instance lebih besar
- **Kenapa tidak**: kurang cocok dengan RLS dan model instance khusus

### Atlas untuk migrasi
- **Kelebihan**: migrasi deklaratif
- **Kekurangan**: menurut perbandingan pihak ketiga, dukungan RLS dan linting ada di versi Pro berbayar
- **Kenapa tidak**: RLS adalah inti desain kita

### ORM (GORM/ent)
- **Kekurangan**: query tersembunyi, jadi susah memastikan setiap akses lewat helper tenant
- **Kenapa tidak**: dengan sqlc setiap query terlihat dan bisa direview

## Konsekuensi

### Positif
- Satu binary kecil, mudah dibungkus untuk instance khusus
- SQL eksplisit, mudah diaudit untuk isolasi tenant

### Negatif
- Query dinamis (filter di tabel generik) perlu penanganan khusus di luar sqlc

### Risiko
- Developer menulis query di luar helper tenant → mitigasi: lint dan review, dengan RLS tetap sebagai pengaman terakhir
