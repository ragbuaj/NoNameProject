# ADR-0006: Identity provider Keycloak

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Login, reset password, MFA, dan SSO dengan akun kantor (sering diminta pelanggan korporat) berisiko kalau dibangun sendiri. Identity provider harus bisa di-host sendiri supaya ikut ke instance khusus (ADR-0001).

## Keputusan

Autentikasi memakai Keycloak (Apache-2.0) lewat OIDC. Token membawa identitas user dan tenant. Izin detail (role per site) dicek ke database aplikasi, tidak dibekukan di token.

## Alternatif yang dipertimbangkan

### Zitadel
- **Kelebihan**: modern, multi-tenant bawaan
- **Kekurangan**: pindah ke AGPL-3.0 sejak v3 (2025)
- **Kenapa tidak**: menghindari komponen AGPL (ADR-0013)

### Membangun auth sendiri
- **Kenapa tidak**: risiko keamanan tinggi, dan SSO/MFA butuh usaha besar

### Layanan auth SaaS (Auth0, Clerk)
- **Kenapa tidak**: tidak bisa ikut ke instance on-prem, dan ada biaya per user aktif

## Konsekuensi

### Positif
- SSO, MFA, dan kebijakan password tersedia tanpa kode tambahan
- Bisa di-host sendiri di instance khusus

### Negatif
- Keycloak berat (JVM) dan menambah satu layanan untuk dioperasikan

### Risiko
- Izin yang dicabut tidak langsung berlaku → mitigasi: access token berumur pendek, dan izin detail dicek ke database per request
