# NoNameProject

ERP SaaS. Modul pertama: asset management. Spesifikasi ada di [`docs/spec/asset-management.md`](docs/spec/asset-management.md) dan keputusan arsitektur di [`docs/adr/`](docs/adr/README.md).

## Isi repo

| Folder | Isi |
|---|---|
| `backend/` | API Go (pgx; sqlc, goose, dan River menyusul). Entry point di `cmd/api`, konfigurasi di `internal/config` |
| `web/` | SPA React + Vite + TypeScript + shadcn/ui (Tailwind v4) |
| `docs/` | Spesifikasi dan ADR |
| `docker-compose.yml` | PostgreSQL, Keycloak, MinIO untuk development |

## Yang perlu dipasang

- Go 1.27+
- Node.js 24+ (CI memakai 26)
- Docker dengan Compose v2
- `make` (Linux, macOS, Git Bash/WSL). Di PowerShell pakai `scripts/dev.ps1`.

## Menjalankan

```bash
cp .env.example .env          # isi nilai lokal; .env tidak di-commit
make up                       # PostgreSQL, Keycloak, MinIO + migrasi database
make dev                      # backend + web sekaligus, Ctrl+C menghentikan keduanya
```

`make up` sama dengan `docker compose up -d --wait` lalu `make migrate` (`go run ./cmd/migrate up` dan `seed-dev` untuk tenant demo). Migrasi berjalan sebagai pemilik tabel (`DB_MIGRATE_USER`), sedangkan backend login sebagai `DB_USER` yang tunduk pada Row-Level Security. Pola isolasi tenant dijelaskan di [docs/multi-tenancy.md](docs/multi-tenancy.md).

Login memakai Keycloak dengan realm dev yang di-import otomatis. Akun demo: `alice` / `dev-password-alice` (tenant demo-a) dan `bob` / `dev-password-bob` (tenant demo-b). Detail alur token dan setting ada di [docs/auth.md](docs/auth.md).

> Keycloak dari sebelum issue #3 sudah punya volume data tanpa realm ini? Hapus volume `nonameproject_keycloak-data` sekali supaya realm ter-import (langkahnya di docs/auth.md).

Master organisasi (perusahaan, site bertingkat, departemen) ada di menu **Organisasi** di web. Aturan pohon site dan API-nya dijelaskan di [docs/organisasi.md](docs/organisasi.md).

Role dan hak akses (role bawaan, custom role, penugasan per perusahaan/site/departemen) ada di menu **Role & hak akses**. Aturan dan API-nya di [docs/hak-akses.md](docs/hak-akses.md). Tenant baru butuh admin pertama: `go run ./cmd/migrate grant-admin <tenant-id> <user-id>`.

Master pegawai dan tautannya ke akun pengguna ada di menu **Pegawai**. Aturan dan API-nya di [docs/pegawai.md](docs/pegawai.md).

Kategori aset dan field tambahan per tenant ada di menu **Kategori aset**. Aturan dan API-nya di [docs/kategori-aset.md](docs/kategori-aset.md).

> Punya `.env` lama dari sebelum migrasi pertama? Salin ulang dari `.env.example`: `DB_USER` sekarang login aplikasi (`nonameproject_app`), dan akun pemilik pindah ke `DB_MIGRATE_USER`/`DB_MIGRATE_PASSWORD`.

Di Windows PowerShell, ganti `make dev` dengan:

```powershell
./scripts/dev.ps1
```

Setelah jalan:

| Layanan | Alamat |
|---|---|
| Web | http://localhost:5173 (menampilkan status backend dan database) |
| Backend | http://localhost:8080/healthz (proses hidup) dan `/readyz` (database terhubung) |
| Keycloak | http://localhost:8180 (admin dari `.env`) |
| MinIO console | http://localhost:9001 (root dari `.env`) |

Semua port hanya terbuka di `127.0.0.1`. Vite meneruskan `/api`, `/healthz`, dan `/readyz` ke backend, jadi web tidak butuh pengaturan CORS saat development.

## Konfigurasi

Backend membaca semua setelan dari environment variable di satu tempat (`backend/internal/config`), memvalidasinya saat start, dan berhenti dengan daftar semua kesalahan sekaligus kalau ada yang salah. Contoh:

```
ERROR backend stopped error="invalid configuration: DB_PORT must be a whole number, got \"abc\"
APP_ENV must be development, staging, or production, got \"prod\""
```

- Setelan biasa (port, host, timeout) dan secret (password) dipisah. Daftar lengkap beserta penjelasannya ada di [`.env.example`](.env.example).
- Secret bisa diisi langsung (`DB_PASSWORD`) atau dari file (`DB_PASSWORD_FILE=/run/secrets/db`) untuk Docker/Kubernetes secrets. Mengisi keduanya dianggap salah.
- Secret tidak pernah tercetak di log: tipe `config.Secret` selalu tampil sebagai `[redacted]`.
- `APP_ENV=production` menolak `DB_SSLMODE=disable`.

## Perintah lain

```bash
make help       # daftar perintah
make check      # lint + test + build + cek lisensi, sama dengan CI
make migrate    # terapkan migrasi database yang belum jalan
make test-integration  # test isolasi tenant terhadap PostgreSQL compose
make down       # hentikan layanan docker (data tetap ada)
```

## CI

`.github/workflows/ci.yml` berjalan di setiap PR dan push ke `main`:

- **Backend**: `go mod verify`, golangci-lint, `go test -race`, build, cek lisensi dengan `go-licenses`.
- **Web**: `npm ci` (patuh lockfile), oxlint, typecheck, Vitest, build, cek lisensi (`web/scripts/check-licenses.mjs`).
- **Services**: menolak image yang tidak di-pin, menjalankan `docker compose up --wait`, migrasi, test isolasi tenant (`-tags integration`), lalu memastikan backend bisa terhubung ke database lewat `/readyz`.

Semua action di-pin ke SHA commit, dan token CI hanya punya izin baca.

## Kebijakan lisensi

Sesuai [ADR-0013](docs/adr/0013-kebijakan-lisensi-dependency.md), dependency yang ikut ke aplikasi hanya boleh berlisensi MIT, Apache-2.0, BSD, ISC, 0BSD, PostgreSQL, atau MPL-2.0. CI gagal kalau ada lisensi di luar daftar itu, dan lisensi keluarga GPL ditolak, termasuk di tool development.

MinIO (AGPL-3.0) adalah pengecualian yang tercatat di [ADR-0005](docs/adr/0005-object-storage-minio-sementara.md). MinIO berjalan sebagai container terpisah yang tidak dimodifikasi dan hanya diakses lewat S3 API, jadi bukan dependency kode. Image resmi `minio/minio` sudah tidak bisa di-pull, jadi compose memakai build fork komunitas `pgsty/minio` yang versinya di-pin.
