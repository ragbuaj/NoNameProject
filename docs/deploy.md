# Panduan Deployment, Backup, dan Uji Restore

Dokumen ini menjelaskan cara merilis, memantau, mencadangkan, dan memulihkan aplikasi di lingkungan **staging**, **produksi cloud bersama (shared)**, dan **instance khusus pelanggan (dedicated)**.

Referensi keputusan arsitektur:
- [ADR-0001](adr/0001-hybrid-multi-tenant.md): satu artefak container untuk cloud bersama dan instance khusus.
- [ADR-0020](adr/0020-rto-rpo-dan-strategi-backup.md): target RPO ≤ 15 menit, RTO ≤ 1 jam, backup harian 30 hari, uji restore bulanan.
- [ADR-0021](adr/0021-lokasi-penyimpanan-data.md): lokasi penyimpanan data default di wilayah Indonesia (`ap-southeast-3` Jakarta atau data center lokal Indonesia).

---

## 1. Artefak Tunggal (ADR-0001)

Setiap rilis membangun tepat dua image container di GitHub Container Registry (GHCR) melalui `.github/workflows/deploy.yml`:

- `ghcr.io/<owner>/nonameproject-backend:<IMAGE_TAG>` — berisi biner `/usr/local/bin/api` dan `/usr/local/bin/migrate`.
- `ghcr.io/<owner>/nonameproject-web:<IMAGE_TAG>` — berisi bundle SPA statis dan reverse proxy nginx yang menerima konfigurasi runtime (`API_UPSTREAM`, `OIDC_AUTHORITY`, `OIDC_CLIENT_ID`).

Aturan tag:
- Setiap push ke `main` memublikasikan `sha-<short>` dan `staging`.
- Setiap tag rilis `v*` (mis. `v1.2.0`) memublikasikan `sha-<short>` dan `v1.2.0`.
- Mode cloud bersama (`DEPLOYMENT_MODE=shared`) dan instance khusus (`DEPLOYMENT_MODE=dedicated`) memakai **image dan tag yang sama persis** tanpa build ulang. Perbedaan lingkungan diatur sepenuhnya lewat variabel lingkungan.

---

## 2. Alur Migrasi One-Shot (`migrate up`)

File `deploy/docker-compose.deploy.yml` memisahkan layanan `migrate` dan `api`:

1. Layanan `migrate` menjalankan `/usr/local/bin/migrate up` sekali per deploy (`restart: "no"`) dengan akun pemilik tabel (`DB_MIGRATE_USER` / `DB_MIGRATE_PASSWORD`).
2. `db.Migrate` mengambil **PostgreSQL advisory lock** sebelum menjalankan migrasi `goose`, sehingga aman jika beberapa instance atau orkestrator memicu deploy secara bersamaan.
3. Layanan `api` hanya mulai setelah `migrate` selesai dengan status berhasil (`condition: service_completed_successfully`).
4. Layanan `api` terhubung memakai akun runtime non-owner (`DB_USER` / `DB_PASSWORD`) agar Row-Level Security (RLS) berlaku untuk setiap kueri. `APP_ENV=production` menolak `DB_SSLMODE=disable`, `AUTH_AUTO_CREATE_USERS=true`, `S3_AUTO_CREATE_BUCKET=true`, dan client `nonameproject-dev-cli`.

---

## 3. Healthcheck dan Observabilitas

| Layanan | Endpoint | Fungsi |
|---|---|---|
| `api` | `GET /healthz` | Liveness — proses HTTP aktif. |
| `api` | `GET /readyz` | Readiness — memverifikasi koneksi database aktif. Dipakai healthcheck Docker dan load balancer. |
| `web` | `GET /nginx-health` | Readiness kontainer nginx + reverse proxy. |

Logging:
- Layanan `api` menulis log JSON terstruktur ke `stdout` (level dikendalikan oleh `LOG_LEVEL`, default `info`).
- Setiap request terautentikasi menyertakan `tenant_id` pada entri log untuk memudahkan penelusuran insiden lintas tenant tanpa membocorkan token atau rahasia.
- Semua kontainer di `deploy/docker-compose.deploy.yml` memakai rotasi log `json-file` agar disk host tidak penuh.

---

## 4. Prosedur Deploy

### 4.1 Staging (Shared Cloud)

1. Salin template konfigurasi dan isi rahasia dari secret manager (jangan commit file `.env.*`):
   ```bash
   cp deploy/.env.staging.example deploy/.env.staging
   ```
2. Pastikan `IMAGE_TAG` menunjuk ke `sha-<short>` (atau `staging`), `APP_ENV=staging`, `DEPLOYMENT_MODE=shared`, dan `DATA_REGION=ap-southeast-3`.
3. Tarik image terbaru dan jalankan stack:
   ```bash
   docker compose -f deploy/docker-compose.deploy.yml --env-file deploy/.env.staging pull
   docker compose -f deploy/docker-compose.deploy.yml --env-file deploy/.env.staging up -d
   ```
4. Verifikasi migrasi selesai (`Exited (0)`) dan kedua layanan sehat:
   ```bash
   docker compose -f deploy/docker-compose.deploy.yml --env-file deploy/.env.staging ps
   curl -fsS http://127.0.0.1:8081/nginx-health
   ```
5. Untuk deploy otomatis dari GitHub Actions saat merge ke `main`, konfigurasi secret environment `staging`:
   - `STAGING_DEPLOY_WEBHOOK`: URL webhook penerima deploy.
   - `STAGING_DEPLOY_TOKEN` (opsional): Bearer token untuk autentikasi webhook.

### 4.2 Instance Khusus Pelanggan (Dedicated)

1. Salin template dedicated dan sesuaikan endpoint PostgreSQL, Keycloak, S3, dan domain publik pelanggan:
   ```bash
   cp deploy/.env.dedicated.example deploy/.env.dedicated
   ```
2. Pin `IMAGE_TAG` ke tag rilis teruji (mis. `v1.0.0`), pastikan `APP_ENV=production`, `DEPLOYMENT_MODE=dedicated`, `DB_SSLMODE=require` (atau `verify-full`), dan `DATA_REGION=ap-southeast-3`.
3. Jalankan stack dengan perintah compose yang sama:
   ```bash
   docker compose -f deploy/docker-compose.deploy.yml --env-file deploy/.env.dedicated pull
   docker compose -f deploy/docker-compose.deploy.yml --env-file deploy/.env.dedicated up -d
   ```
4. Pasang TLS termination (load balancer / reverse proxy seperti Caddy, Nginx, atau ALB) di depan port `WEB_BIND_ADDR:WEB_PORT` (default `127.0.0.1:8081`).

---

## 5. Data Residency Indonesia (ADR-0021)

- Seluruh penyimpanan data produksi (**PostgreSQL**, arsip **WAL & snapshot backup**, serta **bucket object storage S3**) wajib berada di wilayah Indonesia (`ap-southeast-3` Jakarta atau data center lokal Indonesia).
- Enkripsi wajib aktif baik saat transit (TLS / `DB_SSLMODE=require`+) maupun saat diam (encryption at rest).
- Untuk instance khusus di VPC atau data center pelanggan, replikasi backup dan lingkungan uji restore juga wajib tetap berada di wilayah hukum Indonesia.

---

## 6. Backup dan Uji Restore Bulanan (ADR-0020)

### 6.1 Target dan Kebijakan Backup

| Komponen | Strategi | Target |
|---|---|---|
| PostgreSQL | Continuous WAL archiving (PITR) ke bucket terenkripsi di Indonesia | **RPO ≤ 15 menit** |
| PostgreSQL | Snapshot / base backup otomatis harian | Retensi minimal **30 hari** |
| Object Storage (S3) | Bucket versioning aktif + replikasi lintas-AZ di Indonesia | Perlindungan hapus/timpa tidak sengaja |
| Pemulihan Layanan | Restore PITR + jalankan ulang stack `docker-compose.deploy.yml` | **RTO ≤ 1 jam** |

### 6.2 Prosedur Uji Restore Bulanan

Wajib dijalankan minimal **1 kali setiap bulan** (dan 1 kali sebelum rilis produksi pertama) ke instance database staging sementara di wilayah Indonesia:

1. **Catat waktu mulai** untuk memverifikasi durasi pemulihan tetap ≤ 1 jam (RTO).
2. **Pulihkan backup** (base backup terbaru + replay WAL hingga titik waktu target) ke database PostgreSQL staging sementara.
3. **Verifikasi integritas skema dan data**:
   - Pastikan tabel `goose_db_version` ada dan versi migrasi terakhir cocok dengan rilis aktif.
   - Cek jumlah baris pada tabel inti (mis. `tenants`, `users`, `assets`, `work_orders`) dan pastikan kebijakan RLS (`enable_tenant_rls`) tetap aktif.
4. **Jalankan kontainer aplikasi sementara** mengarah ke database hasil restore menggunakan `deploy/docker-compose.deploy.yml`, lalu pastikan:
   - `/healthz` mengembalikan `200 OK`.
   - `/readyz` mengembalikan `200 OK`.
   - `/nginx-health` mengembalikan `200 OK`.
   - Satu sampel lampiran dari bucket S3 terverifikasi masih dapat diakses lewat presigned URL.
5. **Catat hasil uji** (tanggal, titik waktu PITR, durasi total RTO, temuan/tindak lanjut) dan hapus lingkungan restore sementara setelah selesai.
