# ADR-0020: Target RTO/RPO dan strategi backup serta uji restore

**Tanggal**: 2026-12-15
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Item kesiapan produksi `mr-rto-rpo` (Issue #39) mensyaratkan penetapan target pemulihan bencana (RTO/RPO), jadwal backup PostgreSQL dan object storage, serta prosedur uji restore sebelum rilis pertama.

## Keputusan

Sistem menetapkan target **Standar SaaS ERP**:

- **RPO (Recovery Point Objective)**: maksimal **15 menit**.
- **RTO (Recovery Time Objective)**: maksimal **1 jam**.

Strategi backup dan uji restore yang dijalankan:

1. **PostgreSQL (transaksi & data master)**:
   - Continuous WAL archiving (Point-in-Time Recovery / PITR) ke bucket backup terenkripsi agar potensi kehilangan data ≤ 15 menit.
   - Base backup / snapshot otomatis harian dengan retensi minimal **30 hari**.
2. **Object storage (lampiran foto, PDF, dokumen)**:
   - Mengaktifkan bucket versioning dan replikasi lintas-AZ pada layanan S3-compatible produksi.
3. **Uji restore berkala**:
   - Restore otomatis/terjadwal ke database staging sementara minimal **1 kali per bulan** (serta wajib 1 kali sebelum rilis produksi pertama), memverifikasi kelengkapan tabel, migrasi `goose_db_version`, dan fungsi `healthz`/`readyz`.

## Alternatif yang dipertimbangkan

### Hemat awal (RPO ≤ 24 jam, RTO ≤ 4 jam)
- **Kelebihan**: Biaya penyimpanan paling rendah.
- **Kenapa tidak**: Kehilangan hingga 1 hari penuh transaksi Work Order, stok, dan opname tidak dapat diterima untuk operasional harian.

### Ketat enterprise (RPO ≤ 5 menit, RTO ≤ 15 menit)
- **Kelebihan**: Failover hampir seketika.
- **Kenapa tidak**: Menambah biaya standby replica lintas-AZ sejak awal; dapat ditambahkan sebagai opsi tier enterprise / instance khusus nanti.

## Konsekuensi

### Positif
- Keseimbangan optimal antara biaya rilis awal dan keamanan data operasional ERP.
- Prosedur restore terdokumentasi dan teruji sebelum insiden nyata.

### Negatif
- Memerlukan konfigurasi WAL archiving dan jadwal uji restore bulanan pada lingkungan staging/produksi.
