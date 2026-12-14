# ADR-0021: Lokasi penyimpanan data (Data Residency) di Indonesia

**Tanggal**: 2026-12-15
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Item kesiapan produksi `mr-data-residency` (Issue #40) memerlukan keputusan apakah data pelanggan wajib disimpan di wilayah hukum Indonesia (UU PDP dan regulasi sektor strategis/BUMN), karena berpengaruh langsung pada pemilihan region cloud dan strategi deployment instance khusus.

## Keputusan

**Wilayah Indonesia (`ap-southeast-3` Jakarta atau data center lokal Indonesia)** ditetapkan sebagai **lokasi penyimpanan data default** untuk seluruh lingkungan produksi (PostgreSQL, WAL/backup, dan object storage S3).

1. Mode **cloud bersama (shared SaaS)** di-deploy di region Indonesia (`ap-southeast-3` / DC lokal Indonesia) dengan enkripsi in-transit (TLS) dan at-rest.
2. Mode **instance khusus (dedicated)** per ADR-0001 memakai **artefak image container yang sama persis** (`backend` dan `web`), sehingga dapat di-deploy di VPC/data center pelanggan sendiri di Indonesia tanpa build ulang.
3. Backup lintas-AZ dan uji restore wajib tetap berada di wilayah Indonesia.

## Alternatif yang dipertimbangkan

### Region Singapura (`ap-southeast-1`) untuk cloud bersama
- **Kelebihan**: Pilihan layanan terkelola lebih beragam dan harga sedikit lebih rendah.
- **Kenapa tidak**: Menghambat adopsi pelanggan yang tunduk pada ketentuan lokalisasi data Indonesia dan memaksa migrasi region di kemudian hari.

## Konsekuensi

### Positif
- Kepatuhan UU PDP dan kesiapan sektor BUMN/industri strategis terpenuhi sejak rilis pertama.
- Latensi akses dari pengguna di Indonesia lebih rendah.

### Negatif
- Pemilihan layanan cloud terkelola perlu menyesuaikan ketersediaan di region Jakarta (`ap-southeast-3`) atau provider lokal.
