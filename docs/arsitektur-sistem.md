# Arsitektur Sistem & Diagram Integrasi — NoNameProject

Dokumen ini merangkum arsitektur infrastruktur, keamanan multi-tenant, integrasi antar modul bisnis, model data inti, dan alur kerja utama **NoNameProject (ERP SaaS — Modul Asset Management)** dalam bentuk diagram visual.

Referensi terkait: [Daftar ADR](adr/README.md) · [Panduan Deploy & Backup](deploy.md) · [Stok Spare Part](stok-spare-part.md) · [Stock Opname](stock-opname.md) · [Mutasi Aset](mutasi-aset.md) · [Penghapusan Aset](penghapusan-aset.md) · [Jadwal PM](jadwal-pm.md)

---

## 1. Arsitektur Infrastruktur & Deployment (ADR-0001, ADR-0020, ADR-0021)

Satu artefak container (`nonameproject-backend` dan `nonameproject-web`) dipakai identik untuk **Cloud Bersama (Shared SaaS)**, **Staging**, maupun **Instance Khusus (Dedicated)** di wilayah Indonesia (`ap-southeast-3` / DC lokal).

```mermaid
flowchart TB
    subgraph Client["Perangkat Pengguna (Web & Mobile PWA 390x844)"]
        Browser["Browser Desktop / Mobile PWA"]
        IDB["IndexedDB Offline Queue (Khusus Scan Opname)"]
        Browser <--> IDB
    end

    subgraph Edge["Reverse Proxy & Static SPA"]
        TLS["TLS Ingress / Load Balancer (HTTPS)"]
        Web["Container web (nginx:1.28-alpine)"]
        EnvJS["Runtime /env-config.js (OIDC_AUTHORITY & CLIENT_ID)"]
        Web --- EnvJS
    end

    subgraph App["Container backend (alpine:3.23, non-root uid 10001)"]
        API["/usr/local/bin/api (HTTP API + Access Log tenant_id)"]
        River["River Background Workers (Import, SLA Approval, Hold WO, PM Cron)"]
        Migrate["/usr/local/bin/migrate (One-Shot Job via Advisory Lock)"]
    end

    subgraph Data["Lapisan Data — Region Indonesia (ap-southeast-3)"]
        PG[("PostgreSQL 18 (Shared Tables + FORCE RLS + GiST)")]
        WAL[("Backup WAL PITR (RPO <= 15m, Snapshot 30 hari)")]
        S3[("Object Storage S3 / MinIO (Lampiran Foto & PDF, Versioning)")]
        KC["Keycloak OIDC (Authorization Code + PKCE S256, JWKS)"]
    end

    Browser -->|HTTPS| TLS
    TLS --> Web
    Web -->|"/api/*, /healthz, /readyz"| API
    Browser <-->|"Login OIDC (PKCE)"| KC

    API -->|"JWKS Verify"| KC
    API -->|"Role app_runtime (NON-OWNER, RLS Aktif)"| PG
    River -->|"Job Queue & Periodic PM"| PG
    Migrate -->|"Role DB_MIGRATE_USER (Owner DDL)"| PG
    API -->|"Presigned URL & Magic-Byte Sniffing"| S3
    PG -->|"Continuous WAL Archiving"| WAL
```

### Poin Kunci Infrastruktur
- **Pemisahan Role Database**: `migrate` memakai `DB_MIGRATE_USER` (pemilik tabel) dengan PostgreSQL advisory lock agar aman di banyak instance; `api` memakai `app_runtime` (`NOSUPERUSER NOBYPASSRLS`) sehingga RLS selalu berlaku.
- **Konfigurasi Runtime SPA**: `web` menyuntikkan `/env-config.js` saat container start sehingga image yang sama berjalan di staging, produksi cloud bersama, dan instance khusus pelanggan tanpa rebuild.
- **Target Pemulihan (ADR-0020)**: RPO ≤ 15 menit (WAL PITR), RTO ≤ 1 jam, snapshot harian retensi 30 hari, uji restore bulanan.

---

## 2. Alur Keamanan Request, Multi-Tenancy & Audit (ADR-0001, ADR-0015–0017)

Setiap request API wajib melewati verifikasi JWT Keycloak, resolusi izin RBAC + scope organisasi, transaksi terisolasi `db.InTx` (RLS `app.tenant_id`), dan pencatatan log terstruktur.

```mermaid
sequenceDiagram
    autonumber
    participant U as Browser / Mobile
    participant N as Nginx (web)
    participant A as Go API (auth.Middleware)
    participant K as Keycloak JWKS
    participant Z as Access Resolver (RBAC)
    participant P as PostgreSQL 18 (RLS)

    U->>N: Request /api/v1/... + Bearer JWT
    N->>A: Proxy + X-Forwarded-For
    A->>K: Verifikasi Signature RS256, aud, exp (cached JWKS)
    K-->>A: Claims valid (sub, tenant_id)
    A->>P: db.InTx -> set_config("app.tenant_id", tid, true)
    P-->>A: Resolve user aktif di tenant tersebut
    A->>Z: Muat authz.Grants (Role + Scope Company/Site/Dept)
    Z-->>A: Scoped SQL Filter + Permission Set
    Note over A: Cek RBAC (403 jika kurang izin, redaksi biaya tanpa asset.cost.read)
    A->>P: Query / Mutasi dengan Scope Filter + FORCE RLS
    P->>P: Tulis asset_events & audit_log dalam transaksi yang sama
    P-->>A: Commit & kembalikan hasil
    A-->>U: JSON Response (Cache-Control: no-store) + Log JSON (tenant_id, status, duration_ms)
```

---

## 3. Peta Integrasi Antar Modul Bisnis

Diagram ini menunjukkan bagaimana seluruh 14 modul saling terhubung — dengan **Aset**, **Approval Engine**, dan **Audit Trail** sebagai tulang punggung utama.

```mermaid
flowchart LR
    subgraph Master["Fondasi & Master Data"]
        Org["Organisasi (Company, Site, Dept)"]
        Loc["Lokasi & Gudang (GUDANG)"]
        Emp["Pegawai & Custodian"]
        Ven["Vendor & Supplier"]
        Cat["Kategori & Custom Fields"]
    end

    subgraph Core["Inti Aset"]
        Asset["Aset & Pohon Komponen"]
        Meter["Meter & Bacaan"]
        Attach["Lampiran & Label QR"]
        Events["Riwayat Aset (asset_events)"]
    end

    subgraph Ops["Operasional & Perawatan"]
        WR["Laporan Kerusakan"]
        JT["Template Pekerjaan"]
        WO["Work Order & Pinjam Alat"]
        PM["Jadwal PM & Generator River"]
        Stock["Stok Spare Part & Saldo Gudang"]
    end

    subgraph Gov["Kontrol, Opname & Siklus Akhir"]
        Opname["Stock Opname & Scan QR Offline"]
        Transfer["Mutasi Aset Antar Site"]
        Disposal["Penghapusan Aset (Disposal)"]
        Approval["Approval Engine Berlapis (SLA & Delegasi)"]
        Audit["Audit Log Immutable"]
    end

    Org --> Loc
    Org --> Emp
    Loc --> Asset
    Cat --> Asset
    Emp --> Asset
    Ven --> Asset

    Asset --- Meter
    Asset --- Attach
    Asset --> Events

    WR -->|"Verifikasi & Konversi"| WO
    JT -->|"Prefill Tugas, Part, Alat"| WO
    PM -->|"Cron River Otomatis / Manual"| WO
    Meter -->|"Trigger PM Berbasis Meter"| PM
    Stock -->|"Pemakaian Part"| WO
    Loc -->|"Lokasi Tipe GUDANG"| Stock
    Asset -->|"Reservasi & Pinjam Alat (GiST)"| WO

    WO -->|"DocWorkOrder / DocEmergencyWO"| Approval
    Transfer -->|"DocTransfer (Approval Site Tujuan)"| Approval
    Disposal -->|"DocDisposal"| Approval
    Opname -->|"DocStocktakeAdjustment (ADR-0012)"| Approval

    Approval -->|"Hook APPROVED: Mutasi Subtree Lokasi"| Asset
    Approval -->|"Hook APPROVED: Status DIHAPUSKAN"| Asset
    Approval -->|"Hook APPROVED: Terapkan Penyesuaian Opname"| Asset
    Approval -->|"Hook APPROVED: Buat Laporan Kerusakan"| WR

    WO --> Events
    Transfer --> Events
    Disposal --> Events
    Opname --> Events

    Core -.-> Audit
    Ops -.-> Audit
    Gov -.-> Audit
```

---

## 4. Model Data Inti (Entity-Relationship Diagram)

Semua tabel bisnis membawa `tenant_id` dengan **composite foreign key** `(tenant_id, ...)` untuk mencegah referensi silang antar tenant bahkan di level database.

```mermaid
erDiagram
    TENANTS ||--o{ COMPANIES : "memiliki"
    COMPANIES ||--o{ SITES : "memiliki"
    COMPANIES ||--o{ DEPARTMENTS : "memiliki"
    SITES ||--o{ LOCATIONS : "memiliki"
    LOCATIONS ||--o{ LOCATIONS : "hierarki parent"

    ASSET_CATEGORIES ||--o{ ASSETS : "mengkategorikan"
    LOCATIONS ||--o{ ASSETS : "menempatkan"
    DEPARTMENTS ||--o{ ASSETS : "menanggung biaya"
    EMPLOYEES ||--o{ ASSETS : "custodian"
    ASSETS ||--o{ ASSETS : "pohon komponen (parent_asset_id)"
    ASSETS ||--o{ ASSET_METERS : "memiliki"
    ASSET_METERS ||--o{ METER_READINGS : "mencatat"
    ASSETS ||--o{ ASSET_EVENTS : "riwayat immutable"
    ASSETS ||--o{ ATTACHMENTS : "lampiran S3"

    STOCK_UOMS ||--o{ STOCK_ITEMS : "satuan dasar (ADR-0019)"
    STOCK_ITEMS ||--o{ STOCK_BALANCES : "saldo per gudang (qty >= 0)"
    LOCATIONS ||--o{ STOCK_BALANCES : "lokasi GUDANG"
    STOCK_ITEMS ||--o{ STOCK_TRANSACTIONS : "ledger immutable"

    ASSETS ||--o{ WORK_REQUESTS : "dilaporkan rusak"
    ASSETS ||--o{ WORK_ORDERS : "dikerjakan"
    MAINTENANCE_SCHEDULES ||--o{ WORK_ORDERS : "menghasilkan WO"
    WORK_ORDERS ||--o{ WO_TASKS : "daftar tugas"
    WORK_ORDERS ||--o{ WO_PARTS : "rencana & aktual part"
    WORK_ORDERS ||--o{ WO_TOOLS : "reservasi & pinjam alat (GiST)"
    WORK_ORDERS ||--o{ WO_LABOR : "jam kerja teknisi"

    STOCKTAKES ||--o{ STOCKTAKE_ASSIGNEES : "petugas"
    STOCKTAKES ||--o{ STOCKTAKE_COUNTS : "scan QR idempoten"
    STOCKTAKES ||--o{ STOCKTAKE_RECONCILIATIONS : "5 jenis temuan"

    TRANSFERS ||--o{ TRANSFER_LINES : "daftar aset mutasi"
    ASSETS ||--o{ DISPOSALS : "pengajuan disposal"

    APPROVAL_RULES ||--o{ APPROVAL_RULE_STEPS : "langkah berjenjang"
    APPROVAL_REQUESTS ||--o{ APPROVAL_REQUEST_STEPS : "status per langkah"
    APPROVAL_REQUESTS ||--o{ APPROVAL_ACTIONS : "jejak keputusan"
```

---

## 5. Siklus Hidup Dokumen Utama (State Machines)

### 5.1 Siklus Work Order (ADR-0011)
```mermaid
stateDiagram-v2
    [*] --> DRAFT: Buat WO (Manual / Dari WR / Dari PM)
    DRAFT --> MENUNGGU_APPROVAL: Ajukan Approval
    DRAFT --> DIKERJAKAN: Jalur Darurat (Emergency WO, Approval Retroaktif)
    DRAFT --> DIBATALKAN: Batalkan

    MENUNGGU_APPROVAL --> DISETUJUI: Disetujui (Approval Engine)
    MENUNGGU_APPROVAL --> DRAFT: Ditolak (Revisi & Ajukan Ulang)

    DISETUJUI --> DIKERJAKAN: Mulai Pekerjaan (Checkout Alat)
    DISETUJUI --> MENUNGGU_APPROVAL: Edit Total Melebihi Rencana (Re-Approval)
    DISETUJUI --> DIBATALKAN: Batalkan

    DIKERJAKAN --> DITUNDA: Tunda (Wajib Alasan + Timer Hold River)
    DITUNDA --> DIKERJAKAN: Lanjutkan Pekerjaan
    DIKERJAKAN --> SELESAI: Selesaikan (Failure Code + Kondisi Pasca-Kerja)

    SELESAI --> DITUTUP: Tutup WO (Advance Jadwal PM Floating)
    DITUTUP --> [*]
    DIBATALKAN --> [*]
```

### 5.2 Siklus Stock Opname & Proteksi Master Data (ADR-0012)
Hasil scan dan rekonsiliasi **tidak pernah** langsung mengubah `public.assets`; perubahan master data baru dieksekusi atomik oleh approval hook saat status menjadi `SELESAI`.

```mermaid
stateDiagram-v2
    [*] --> DRAFT: Buat Sesi (Cakupan Site/Lokasi/Kategori + Petugas)
    DRAFT --> BERJALAN: Mulai Sesi (Hitung expected_count)
    DRAFT --> DIBATALKAN: Batalkan

    BERJALAN --> BERJALAN: Scan QR Online / Batch Sync Offline (Idempoten)
    BERJALAN --> REKONSILIASI: Mulai Rekonsiliasi (Klasifikasi 5 Temuan)
    BERJALAN --> DIBATALKAN: Batalkan

    REKONSILIASI --> REKONSILIASI: Review & Ubah Usulan Tindakan
    REKONSILIASI --> MENUNGGU_APPROVAL: Ajukan Approval (STOCKTAKE_ADJUSTMENT)

    MENUNGGU_APPROVAL --> REKONSILIASI: Ditolak (Master Data Tetap Utuh)
    MENUNGGU_APPROVAL --> SELESAI: Disetujui (Terapkan ke assets + asset_events + work_requests)
    SELESAI --> [*]
    DIBATALKAN --> [*]
```

---

## 6. Alur Scan QR Mobile & Antrean Offline Idempoten (ADR-0008, ADR-0018)

Stock opname adalah satu-satunya fitur offline di MVP. Setiap scan disimpan ke **IndexedDB** dengan `idempotency_key` UUID terlebih dahulu sehingga nol data hilang saat sinyal putus atau retry ganda.

```mermaid
sequenceDiagram
    autonumber
    participant P as Petugas Lapangan (Mobile /scan)
    participant Q as IndexedDB (nonameproject-stocktake-queue)
    participant B as Browser Event (online/offline)
    participant API as POST /api/v1/stocktakes/{id}/counts/batch
    participant DB as PostgreSQL (stocktake_counts)

    P->>Q: Scan QR / Input Manual -> Simpan dengan UUID idempotency_key
    alt Sedang Offline
        Q-->>P: Badge Antrean Lokal (+1 Pending), Toast "Tersimpan di antrean offline"
        B->>Q: Koneksi Kembali Online (event "online")
    end
    Q->>API: Kirim batch (maks 50 item) dengan idempotency_key masing-masing
    API->>DB: INSERT ... ON CONFLICT (tenant_id, stocktake_id, idempotency_key) DO NOTHING
    DB-->>API: Kembalikan outcome per item (ACCEPTED atau DUPLICATE)
    API-->>Q: 200 OK (accepted_count, duplicate_count, registered status)
    Q->>Q: Hapus item ACCEPTED & DUPLICATE dari IndexedDB (item 5xx/offline tetap antre)
    Q-->>P: Perbarui daftar "Scan Tersinkron" & nolkan badge antrean
```

---

## 7. Alur Background Jobs (River di PostgreSQL — ADR-0007)

Seluruh pekerjaan latar belakang berjalan di dalam proses `api` menggunakan tabel `river_*` pada PostgreSQL yang sama (tanpa broker terpisah seperti Redis/RabbitMQ).

```mermaid
flowchart LR
    Cron["River Periodic Scheduler (Tiap 1 Jam)"] --> Dispatch["Job pm_wo_dispatch (List Tenant PM Aktif)"]
    Dispatch --> Gen["Job pm_wo_generate (Per Tenant, Idempoten via pm_generation_runs)"]
    Gen --> WO["Buat Work Order Otomatis"]

    ImportAPI["POST /api/v1/imports"] --> ImportJob["Job import_validate & import_apply"]
    ImportJob --> S3Read["Baca CSV/XLSX dari S3/MinIO"]
    ImportJob --> DBWrite["Insert Master Data / Aset dalam db.InTx"]

    AppSubmit["Approval Submitted"] --> SLAJob["Job approval_sla_timeout (Eskalasi Otomatis)"]
    WOHold["WO DITUNDA"] --> HoldJob["Job wo_hold_timeout (Notifikasi / Audit)"]
```

---

## 8. Cara Membaca & Menjalankan Pengujian Sistem

| Lapisan Pengujian | Perintah | Cakupan |
|---|---|---|
| Unit Test Backend | `cd backend && go test -race ./...` | Domain logic, validasi, RBAC, HTTP handlers |
| Integration & RLS Isolation | `cd backend && go test -tags integration -p 1 ./...` | PostgreSQL 18 nyata, isolasi lintas tenant & site |
| Load & Concurrency | `cd backend && go test -v -tags loadtest ./internal/db/loadtest/...` | 50 VU stock race, 20 VU batch sync, 20 VU tool lock, 10k aset RLS |
| Penetration Check | `cd backend && go test -v -tags pentest ./internal/db/pentest/...` | 40 subtest OWASP: IDOR, JWT tampering, SQLi, CSV, magic-byte upload |
| Unit & E2E Frontend | `npm --prefix web run test && npm --prefix web run test:e2e` | 41 suite Vitest + 32 skenario Playwright (Desktop & Mobile `390×844`) |
