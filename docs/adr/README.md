# Architecture Decision Records

Catatan keputusan arsitektur NoNameProject. Spec modul: [Asset Management](../spec/asset-management.md). Template: [template.md](template.md).

| ADR | Judul | Status | Tanggal |
|-----|-------|--------|---------|
| [0001](0001-hybrid-multi-tenant.md) | Multi-tenant hybrid (tabel bersama + RLS, opsi instance khusus) | accepted | 2026-11-30 |
| [0002](0002-hierarki-organisasi.md) | Hierarki Tenant → Perusahaan → Site → Lokasi | accepted, diubah sebagian oleh 0017 | 2026-11-30 |
| [0003](0003-backend-go-postgres.md) | Backend Go + PostgreSQL (sqlc, pgx, goose) | accepted | 2026-11-30 |
| [0004](0004-frontend-react-shadcn.md) | Frontend React + Vite (SPA) + shadcn/ui | accepted | 2026-11-30 |
| [0005](0005-object-storage-minio-sementara.md) | Object storage MinIO (sementara) di balik abstraksi S3 | accepted | 2026-11-30 |
| [0006](0006-identity-keycloak.md) | Identity provider Keycloak | accepted | 2026-11-30 |
| [0007](0007-background-job-river.md) | Background job dengan River | accepted | 2026-11-30 |
| [0008](0008-web-responsif-dulu.md) | MVP web responsif, mobile native menyusul | accepted | 2026-11-30 |
| [0009](0009-engine-approval-berlapis.md) | Engine approval berlapis per tenant | accepted | 2026-11-30 |
| [0010](0010-model-aset-komponen-stok.md) | Aset serialized vs item stok, komponen sebagai pohon aset | accepted | 2026-11-30 |
| [0011](0011-semua-pekerjaan-lewat-work-order.md) | Semua pekerjaan lewat Work Order, jalur darurat retroaktif | accepted | 2026-11-30 |
| [0012](0012-opname-rekonsiliasi-approval.md) | Hasil stock opname lewat rekonsiliasi dan approval | accepted | 2026-11-30 |
| [0013](0013-kebijakan-lisensi-dependency.md) | Kebijakan lisensi dependency | accepted | 2026-11-30 |
| [0014](0014-gudang-lokasi-master-pegawai-vendor.md) | Gudang sebagai lokasi, master pegawai dan vendor | accepted | 2026-11-30 |
| [0015](0015-role-dan-hak-akses.md) | Role berbasis permission dengan scope site, custom role di MVP | accepted | 2026-11-30 |
| [0016](0016-scope-data-organisasi-departemen.md) | Scope data berlapis: tenant, organisasi, departemen, kepemilikan | accepted | 2026-11-30 |
| [0017](0017-model-izin-dan-site-bertingkat.md) | Model izin enam lapis dan site bertingkat | accepted | 2026-11-30 |
| [0018](0018-ux-mobile-seperti-aplikasi.md) | Tampilan mobile berperilaku seperti aplikasi (shell mobile + PWA installable) | accepted | 2026-11-30 |
| [0019](0019-satuan-uom-item-stok.md) | Master satuan (UoM) dengan satu satuan dasar tetap per item stok | accepted | 2026-12-15 |
| [0020](0020-rto-rpo-dan-strategi-backup.md) | Target RTO/RPO (1 jam / 15 menit) dan strategi backup + uji restore | accepted | 2026-12-15 |
| [0021](0021-lokasi-penyimpanan-data.md) | Lokasi penyimpanan data (Data Residency) di Indonesia | accepted | 2026-12-15 |
