# Otorisasi: `authz.Can` dan `authz.Filter`

Acuan: [ADR-0015](adr/0015-role-dan-hak-akses.md), [ADR-0016](adr/0016-scope-data-organisasi-departemen.md), [ADR-0017](adr/0017-model-izin-dan-site-bertingkat.md), [spec §3.9 dan §9](spec/asset-management.md). Role dan penugasan: [hak-akses.md](hak-akses.md).

Semua keputusan "boleh atau tidak" dan "baris mana yang terlihat" ada di `backend/internal/authz`. Jangan menulis aturan scope sendiri di handler atau repository.

## Aturan

Tolak secara default: tanpa grant yang cocok, jawabannya tidak.

| Lapis | Apa | Di mana |
|---|---|---|
| 1. Tenant | baris tenant lain tidak ada | Row-Level Security (`db.InTx`) |
| 2. Aksi | punya permission-nya | aturan route (`httpapi/routes.go`) |
| 3. Data | organisasi **dan** departemen **dan** kepemilikan | `authz.Can` / `authz.Filter` |
| 4. Field sensitif | misalnya biaya aset | `Can`/`Filter` dengan permission field-nya (lihat bawah) |
| 5. Status data | misalnya WO tertutup tidak bisa diubah | di domain masing-masing (belum ada) |
| 6. Pemisahan tugas | pembuat tidak boleh menyetujui | di domain masing-masing (belum ada) |

Lapis 3 dihitung **per grant** (satu penugasan × satu permission). Cukup satu grant yang meloloskan, tetapi bagian dari grant berbeda tidak pernah digabung. Contoh: IT @ Pusat + Keuangan @ Cabang **tidak** memberi IT @ Cabang.

| Bagian grant | Meloloskan |
|---|---|
| `TENANT` | semua data tenant |
| `COMPANY` | data perusahaan itu |
| `SITE` | data di site itu (plus bawahannya jika "beserta bawahan"). Data tanpa site tidak, kecuali baris konteks `ReadableFromSite` (perusahaan dan departemennya, hanya untuk baca) |
| Departemen `ALL` | semua, termasuk data tanpa departemen |
| Departemen `FIXED` / `FOLLOW_EMPLOYEE` | hanya data dengan departemen yang sama. Data **tanpa** departemen (stok, sesi opname, lokasi) tidak pernah. Akun tanpa pegawai aktif tidak mendapat apa pun dari `FOLLOW_EMPLOYEE` |
| `OWN` | hanya data yang pemiliknya pegawai milik akun itu |

## Cara pakai

### 1. Route

Setiap route `/api` didaftarkan lewat `routes.handle` dengan sebuah aturan:

```go
rs.handle("GET /api/v1/assets", held(authz.AssetRead), plain(h.list))           // punya di mana saja; handler yang menyempitkan
rs.handle("POST /api/v1/categories", tenantWide(authz.MasterdataManage), ...)   // data tingkat tenant
rs.handle("GET /api/v1/me", self(), ...)                                        // hanya data diri sendiri
```

`handle` menaruh grant pemanggil di `ctx`. Test `TestEveryRouteDeniesWithoutGrants` dan `TestRoutesAreRegisteredWithARule` gagal kalau ada route tanpa aturan.

`held` saja **bukan** cek data. Handler tetap wajib memakai `Filter` atau `Can`.

### 2. Daftar, pencarian, hitungan: `Filter`

Di repository, sebutkan kolom mana yang menyimpan apa:

```go
func Data(alias string) authz.DataType {
	return authz.DataType{
		Companies:  []string{alias + ".company_id"},
		Sites:      []string{alias + ".site_id"},
		Department: alias + ".department_id",          // "" = data tanpa departemen
		Owner:      alias + ".custodian_id = {me}",    // "" = data tanpa pemilik
	}
}
```

Query menerima `authz.Scoped` dan meng-`AND`-kannya, termasuk di subquery cursor:

```go
func (s *Store) List(ctx context.Context, scope authz.Scoped, f Filter) (Page, error) {
	where = append(where, scope.SQL(arg)) // "TRUE", "FALSE", atau OR dari klausa per grant
}

// handler
store.List(ctx, authz.Filter(ctx, authz.AssetRead, assets.Data("a")), f)
```

`authz.Scoped{}` (nilai nol) tidak mencocokkan apa pun. `TestReadsTakeAScope` gagal kalau ada `List*`/`Get*`/`Search*`/`Find*`/`Count*`/`Export*` di `internal/db` yang tidak menerima `authz.Scoped` dan tidak tercatat beserta alasannya.
Test itu hanya memeriksa nama fungsi dan adanya parameter, bukan apakah scope-nya dipakai di query: nama lain (`All*`, `Lookup*`) lolos, jadi tetap perlu direview.

Nama kolom di `DataType` adalah konstanta kode, bukan input pengguna.

### 3. Satu record: `Can`, atau `Get` dengan scope

Untuk baca, pakai scope di query `Get`. Record di luar scope menjadi "tidak ditemukan" (404), sama persis dengan id yang tidak ada.

Untuk tulis:

```go
cur, err := store.Get(ctx, scope, id)            // di luar scope -> 404
if !authz.Can(ctx, authz.AssetUpdate, cur.Record()) { /* 403 */ }
if !authz.Can(ctx, authz.AssetUpdate, nilaiBaru) { /* 403: tidak boleh memindahkan keluar cakupan */ }
```

Bangun `Record` dari baris yang dibaca dari database, bukan dari body request.

Untuk membuat sesuatu **di bawah** sebuah site, pakai `Grants.CanBelow`: grant site tanpa "beserta bawahan" tidak mencakup anak baru.

### 4. Job, export, notifikasi

Di luar HTTP tidak ada grant di `ctx`. Muat grant pengguna yang diwakili, lalu pakai fungsi yang sama:

```go
g, err := resolver.Grants(ctx, userID)
ctx = authz.WithGrants(ctx, g)
```

Export dan notifikasi memakai `Filter` yang sama dengan daftar di layar.

## Pola yang perlu diingat untuk modul berikutnya

- **Aksi dua pihak** (transfer): `Record` boleh berisi asal dan tujuan. Kalau aksinya hanya hak satu pihak (terima di tujuan), isi `Record` dengan pihak itu saja.
- **`OWN` untuk membuat atau mengajukan**: pemiliknya adalah pegawai yang mengajukan.
- **Field sensitif** (`asset.cost.read`): kosongkan di respons kalau `Can` menolak. Kalau kolom biaya dipakai di `WHERE`, `ORDER BY`, atau agregat, `AND`-kan juga `Filter(authz.AssetCostRead, ...)`, supaya angka tidak bocor lewat urutan atau total.
- **Data referensi tingkat tenant** (kategori): baca = `Grants.Has`, kelola = `tenantWide`.
- Query "siapa saja yang mencakup record ini" (untuk notifikasi) belum ada.

## Penerapan di endpoint yang sudah ada

| Data | Baca | Tulis |
|---|---|---|
| Perusahaan, site, departemen | `org.read` atau `org.manage`, sesuai scope | `org.manage`; buat perusahaan butuh se-tenant; pindah site dan kelola departemen butuh cakupan se-perusahaan |
| Lokasi | `org.read` atau `location.manage`, sesuai site ([lokasi.md](lokasi.md)) | `location.manage` atas site-nya |
| Pegawai | `masterdata.manage`, sesuai scope | `masterdata.manage` atas nilai lama dan baru; tautkan akun butuh `user.manage` se-tenant |
| Role, penugasan, pengguna | `role.manage` se-tenant | sama |
| Kategori aset | `asset.read`, `asset.manage`, atau `masterdata.manage` di cakupan mana pun (`heldAny`) | `masterdata.manage` se-tenant |
| Vendor ([vendor.md](vendor.md)) | `asset.read`, `wo.read`, `asset.manage`, `stock.move`, `wo.create`, atau `masterdata.manage` di cakupan mana pun; kontak dan NPWP hanya untuk empat yang terakhir | `masterdata.manage` se-tenant |
| Konfigurasi tenant: format kode aset, kondisi, kode kerusakan ([konfigurasi-tenant.md](konfigurasi-tenant.md)) | format: `asset.read`, `asset.manage`, atau `tenant.settings.manage`; kondisi: tambah `wo.read`, `damage_report.create`; kode kerusakan: `damage_report.create`, `wo.read`, `wo.create`, `wo.execute`, atau `tenant.settings.manage`, semua di cakupan mana pun (`heldAny`) | `tenant.settings.manage` se-tenant (termasuk pratinjau format) |
| Aset dan komponennya ([aset.md](aset.md)) | `asset.read`, sesuai scope data (tenant, organisasi, departemen, kepemilikan); biaya perolehan hanya untuk pemegang `asset.cost.read` | `asset.manage` atas aset yang ditulis (dan lokasi tujuannya); pasang/lepas komponen sama |
| Lampiran dan label QR aset ([lampiran-label.md](lampiran-label.md)) | `asset.read` atas aset induknya: daftar, unduh, label | `asset.manage` atas aset induknya: unggah, selesai, hapus |
| Meter aset dan pembacaannya ([meter.md](meter.md)) | `asset.read` atas aset induknya: daftar meter dan log pembacaan | `asset.manage` atas aset induknya: tambah meter, catat pembacaan, reset |
| Impor Excel/CSV ([import.md](import.md)): template, daftar, buat, detail, validasi, baris, terapkan, hasil | `asset.manage`, `location.manage`, atau `masterdata.manage` di cakupan mana pun (`heldAny`); impor hanya terlihat oleh pengunggahnya | sama; jenis yang diimpor memakai izin tulis jenisnya (aset `asset.manage`, lokasi `location.manage`, pegawai `masterdata.manage`, vendor `masterdata.manage` se-tenant), diperiksa lagi oleh job |
| `/me`, `/me/permissions` | semua yang login | - |

Konsekuensi yang disengaja:

- Grant yang dibatasi departemen (termasuk default `FOLLOW_EMPLOYEE`) tidak bisa membaca perusahaan dan site, karena keduanya data tanpa departemen. Pengguna seperti itu melihat halaman organisasi kosong.
- Grant `SITE` tidak melihat site di atasnya.
- Email dan nama akun yang tertaut ke pegawai hanya ditampilkan ke pemegang `masterdata.manage` se-tenant atau `user.manage`.
- Nomor pegawai unik per perusahaan, jadi error "sudah dipakai" bisa menandakan nomor yang ada di luar scope.

## Kapan perubahan berlaku

Grant di-cache paling lama 1 menit, dengan kunci (tenant, user). Perubahan role, penugasan, site, dan pegawai lewat API menghapus cache tenant itu di instance yang menanganinya. Instance lain menyusul lewat TTL (paling lama ±1 menit).

Penulisan pegawai membaca ulang grant di dalam transaksinya. Penulisan organisasi dicek di handler memakai grant yang di-cache.

## Biaya query

Diukur dengan `EXPLAIN ANALYZE` sebagai role aplikasi (RLS aktif), 1 tenant, 5 perusahaan, 200 site, 100.000 pegawai, halaman 51 baris, cache hangat:

| Scope | Rencana | Waktu |
|---|---|---|
| se-tenant | `employees_name_idx` | 0,1 ms |
| satu perusahaan | `employees_name_idx` + filter | 0,3 ms |
| satu site | `employees_site_idx` + sort | 0,7 ms |
| 5 site + 1 departemen | `employees_department_idx` + filter | 0,5 ms |
| dua grant (`OR`) | `employees_name_idx` + filter | 1,2 ms |
| daftar site untuk grant site | `sites_pkey` | 0,04 ms |

Belum perlu index tambahan. Scope yang sangat jarang cocok pada tabel besar perlu diukur ulang saat tabel aset ada.
