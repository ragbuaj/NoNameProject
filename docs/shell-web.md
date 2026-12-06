# Shell web

Kerangka aplikasi web (`web/src/shell`): layout desktop, shell mobile, PWA, dan komponen dasar bersama. Dasar keputusannya ada di [ADR-0018](adr/0018-ux-mobile-seperti-aplikasi.md) dan spek §10.1.

## Struktur

```
web/src/
  App.tsx                 RouterProvider > PermissionsProvider > Shell
  shell/
    routes.tsx            DAFTAR SEMUA LAYAR: path, judul, grup menu, izin
    pages.tsx             id route -> komponen halaman
    Shell.tsx             DesktopShell (sidebar) dan MobileShell (< 768 px), cek izin per route
    Nav.tsx / navState.ts sidebar, daftar menu, route yang boleh dilihat
    permissions.tsx       ambil GET /api/v1/me/permissions
    permState.ts          tipe state izin dan allows()
    router.tsx            router kecil (path + query), Link
    BottomSheet.tsx       pengganti modal di HP
    Banners.tsx           banner Offline dan "Versi baru tersedia"
    Placeholder.tsx       layar untuk modul yang belum dibangun
  components/
    DataTable.tsx         tabel (desktop) / kartu (tablet, HP) generik + Pager
    FilterBar.tsx         kolom cari + tombol Filter + chip + panel samping
    Overlay.tsx           modal / drawer / bottom sheet (FormDialog)
    KpiCard.tsx           kartu ringkasan berwarna
    tree/TreeSelect.tsx   pilih satu data dari pohon (sudah dipakai lokasi, organisasi, aset, kategori)
    ui/skeleton.tsx       placeholder loading
  fields/DynamicFields.tsx  renderer field dinamis kategori
  pwa/register.ts         daftar service worker, update, hapus cache saat logout
web/public/
  sw.js  manifest.webmanifest  icons/
web/e2e/                  Playwright (HP 390x844 dan desktop)
```

## Dua shell

Di bawah 768 px (`useIsMobile`) yang tampil `MobileShell`: top app bar (judul, tombol kembali di layar dalam, tombol Masuk bila belum login, tombol Menu), bottom navigation 5 tab (Beranda, Aset, **Scan** di tengah, Tugas, Akun), dan bottom sheet "Menu" berisi semua menu yang boleh dilihat. Sheet dibuka lewat `?sheet=menu` di URL, jadi tombol kembali browser menutupnya. Dari 768 px ke atas yang tampil `DesktopShell` dengan sidebar. Halaman data memakai komponen yang sama di keduanya.

## Izin dan menu

Menu mengikuti izin dari `GET /api/v1/me/permissions` (hanya untuk menyembunyikan; API tetap mengecek setiap request). Setiap route punya `access`:

- `'public'`: siapa saja, termasuk yang belum login (Dashboard, Akun)
- `'signed-in'`: semua yang sudah login (Approval dan Tugas, karena belum ada izin khusus untuk melihatnya di katalog)
- `['asset.read', ...]`: cukup satu izin dalam daftar

Kode izin harus sama dengan `backend/internal/authz/catalog.go`. Selama izin dimuat, menu yang butuh izin disembunyikan; kalau gagal dimuat, layar menampilkan "Izin tidak bisa diperiksa" dengan tombol coba lagi. Membuka alamat yang tidak diizinkan menampilkan "Anda tidak punya akses".

## Menambah menu atau halaman

1. Tambah satu baris di `shell/routes.tsx` (`id`, `path`, `label`, `title`, `section`, `icon`, `access`).
2. Tambah `case` dengan id yang sama di `render()` pada `shell/pages.tsx`. Bungkus dengan `AuthedPage` supaya judul dan pesan "Masuk dulu" konsisten.
3. Modul yang belum ada: beri `placeholder: true`, tidak perlu langkah 2. Hapus flag itu saat modulnya jadi.
4. Daftar memakai `DataTable` (kartu otomatis di bawah 1024 px). Form ikut aturan modal vs halaman di bawah. Tambahkan test e2e di `web/e2e` (definition of done ADR-0018).

## Komponen bersama

- **DataTable**: lihat "Tabel dan kartu". Dipakai di semua daftar: Aset, Vendor, Pegawai, Kategori, Departemen, Role, Penugasan, baris galat impor.
- **FilterBar**: lihat "Filter".
- **Overlay / FormDialog**: lihat "Form: modal atau halaman".
- **TreeSelect** dan **DynamicFields** sudah ada dan dipakai bersama sebelum issue ini; tidak diubah.
- **BottomSheet**: dialog modal dari bawah, Esc/tap luar/tombol Tutup menutup, fokus dijaga di dalam dan dikembalikan ke pembuka. Dipakai oleh `Overlay` di HP.

## Form: modal atau halaman

Aturannya satu, supaya orang tahu apa yang terjadi saat menekan "Tambah" atau "Ubah":

| Jenis form | Tampil sebagai | Contoh |
|---|---|---|
| Sedikit isian biasa (sekitar 8 field atau kurang), tanpa daftar yang bisa bertambah, tanpa pratinjau | **Modal** (`FormDialog`); di HP **bottom sheet** | Perusahaan, Site, Departemen, Lokasi, Pegawai (+ tautan akun), Vendor, Kondisi aset, Kode kerusakan, Penugasan role, Catat/Reset/Tambah meter |
| Panjang atau kompleks: banyak field, field dinamis, daftar yang bisa bertambah, matriks, pratinjau, wizard | **Halaman sendiri** dengan rute sendiri dan tombol "Kembali ke daftar" | Aset: `/aset/baru`, `/aset/<id>/ubah`. Kategori aset: `/master/kategori/baru`, `/master/kategori/<id>`. Role: `/pengaturan/role/baru`, `/pengaturan/role/<id>`. Impor Excel/CSV: `/impor` (unggah, periksa, terapkan) |
| Pengaturan yang memang isi halamannya (satu form dengan tombol simpan, ada pratinjau langsung) | Tetap di halaman | Format kode aset di Konfigurasi tenant |
| Satu aksi tanpa isian | Tidak perlu form | Unggah lampiran (pemilih file bawaan browser) |

Cara kerja `Overlay`: di layar 768 px ke atas dialog Radix di tengah (fokus terkunci, Esc menutup, fokus kembali ke pembuka); di bawah 768 px bottom sheet, dan tombol kembali browser menutupnya (satu entri riwayat didorong saat terbuka). Judul tampil di header overlay, jadi judul form di dalamnya disembunyikan (`useInOverlay`). Halaman daftar tidak lagi menampilkan form di samping tabel; item pohon (Site, Lokasi) menampilkan ringkasan dan tombol "Ubah". Alamat halaman form dibaca di `shell/pages.tsx` dan dikirim ke halaman sebagai prop (`view`, `categoryId`, `roleId`).

## Filter

Pola tunggal `FilterBar` di semua daftar yang punya filter (Aset, Pegawai, Vendor):

- Yang selalu terlihat hanya kolom pencarian (pil hitam, token `search`) dan tombol **Filter**; tombol aksi halaman (Tambah, Export) di kanan.
- Tombol Filter membuka panel di sisi kanan (drawer 24 rem; **bottom sheet** di HP). Isinya semua filter selain pencarian, tiap filter berlaku langsung. Footer: **Reset** dan **Selesai**.
- Badge di tombol = jumlah filter aktif. Di bawah bar tampil **chip** per filter aktif (klik untuk menghapus satu) dan tombol **Reset filter**. Nilai bawaan (mis. hanya pegawai/vendor aktif) tidak dihitung sebagai filter aktif; Reset mengembalikan ke bawaan.
- Halaman memberi `chips` dan isi panel; `FilterField` memberi label + id untuk tiap kontrol.

## Tabel dan kartu

Satu breakpoint (`DESKTOP_QUERY`, `shell/hooks.ts`):

| Lebar | Daftar |
|---|---|
| ≥ 1024 px (desktop, Tailwind `lg`) | **Tabel** |
| 768–1023 px (tablet) dan < 768 px (HP) | **Kartu** |

(Overlay tetap modal/drawer di tablet; bottom sheet hanya di bawah 768 px.) `DataTable` mengerjakannya sendiri dari definisi kolom, jadi halaman tidak menulis kartu: kolom `primary` (bawaan: kolom pertama yang bukan aksi) jadi judul kartu, kolom lain jadi pasangan label–nilai (`cardHidden` menyembunyikan satu kolom di kartu), kolom `actions` jadi baris tombol di dasar kartu. Urutan memakai select "Urutkan" di kartu dan tombol header di tabel; keduanya memanggil `onSort({ key, order })`. Hanya satu bentuk yang dirender sekali (bukan dua-duanya disembunyikan CSS), jadi pembaca layar tidak membaca daftar ganda. Tanpa `matchMedia` (test jsdom) yang dipakai tabel.

## Warna

Semua warna lewat token CSS di `web/src/index.css` (Tailwind: `bg-primary`, `text-success`, ...); komponen tidak punya warna sendiri. Palet "NexaVerse" (referensi 1): sidebar navy, tombol biru-teal tua, kartu putih membulat di atas latar abu muda, judul navy tebal, pil pencarian hitam, kartu KPI solid. Mode gelap ada di blok `.dark` (belum ada tombol pengalih; token siap).

| Token | Terang | Dipakai untuk |
|---|---|---|
| `background` / `card` | `#EFEFEF` / `#FFFFFF` | latar halaman / kartu, header, dialog |
| `foreground` / `heading` | `#0A0A0A` / `#052F5F` | teks / judul h1 h2 |
| `primary` | `#005377` (teks putih) | tombol utama, kartu KPI 1, fokus |
| `sidebar` | `#052F5F` (teks putih) | sidebar; menu aktif `sidebar-primary` amber `#F1A208` + teks `#0A0A0A` |
| `search` | `#0A0A0A` (teks putih) | pil pencarian |
| `kpi-1..4` | `#005377` putih, `#06A77D` / `#D5C67A` / `#F1A208` teks `#0A0A0A` | kartu KPI: hanya pembeda jenis metrik, **bukan** makna status |
| `success` `warning` `danger` `info` (+ `-soft`) | teks `#065F46` `#78350F` `#7F1D1D` `#0C4A6E` di latar `#D1FAE5` `#FEF3C7` `#FEE2E2` `#E0F2FE` | badge status dan banner |

Status aset (`assets/statusTones.ts`): Aktif success, Dipesan dan Dipinjam info, Dalam perbaikan warning, Hilang danger, Idle dan Dihapuskan netral. Badge selalu **ikon + kata** (`AssetStatusBadge`), warna bukan satu-satunya penanda. Hijau/amber kartu KPI tidak dipakai untuk badge. Warna teks hijau di atas putih memakai `#065F46`, bukan `#06A77D` (3,1:1).

Kontras: semua pasangan teks/latar terang dan gelap di atas diperiksa ≥ 4,5:1 (hasil: 24 pasangan x 2 mode lulus; batas kolom input ≥ 3:1). Pemeriksa kecil ada di riwayat PR; ulangi bila token berubah. Kontrol di atas sidebar navy memakai kelas `on-sidebar` yang memetakan ulang token, jadi tidak perlu warna sendiri.

## PWA

- `manifest.webmanifest`: `display: standalone`, ikon 192/512 dan maskable (dibuat `node web/scripts/gen-icons.mjs`, tanpa dependensi).
- `public/sw.js` (tulisan tangan, tanpa library): menyimpan hanya **app shell** (HTML `/`, file `/assets/*` berhash, ikon, manifest). Tidak pernah menyentuh `/api/`, `/auth/`, `/healthz`, `/readyz`, permintaan dengan header `Authorization`, non-GET, atau lintas origin: semuanya langsung ke jaringan, jadi data tenant dan token tidak masuk Cache Storage (dites di `src/pwa/sw.test.ts` dan e2e). Navigasi: jaringan dulu, cache shell hanya saat offline.
- Saat logout, `clearPwaCaches()` menghapus semua cache lalu meminta worker mengambil ulang shell publik.
- Versi baru: worker baru menunggu, banner "Versi baru tersedia" + tombol Muat ulang. Ubah `VERSION` di `sw.js` bila logikanya berubah.
- Worker hanya didaftarkan di build produksi. Server statis harus menyajikan `sw.js` dan `index.html` dengan `Cache-Control: no-cache` (belum ada konfigurasi server di repo ini; ikut saat deploy dibuat).
- Offline: banner "Offline" tampil di kedua shell. Antrean scan opname (IndexedDB, ADR-0008) belum ada; menyusul bersama modul opname. Tombol simpan belum otomatis nonaktif saat offline; hook `useOnline()` (`shell/hooks.ts`) tersedia untuk itu.

## Aksesibilitas dan sentuh

Fokus terlihat (`focus-visible` ring), landmark `nav`/`main`, tautan "Lewati ke konten", `aria-current`, `aria-sort`. Di layar sentuh tombol/field minimal 44 px; di bawah 768 px font field 16 px (`index.css`). Safe area dan `dvh` dipakai di shell mobile. Animasi dimatikan bila `prefers-reduced-motion`.

## Test

- `npm test`: Vitest (DataTable tabel dan kartu, Overlay, BottomSheet, Shell untuk izin dan shell mobile, service worker, tiap halaman).
- `npm run test:e2e`: Playwright dengan Chromium terhadap build produksi (`vite preview`). API dan login Keycloak di-mock di browser (`e2e/support.ts`), jadi tidak butuh backend atau Keycloak. Proyek `mobile` memakai viewport 390x844, `desktop` 1280x800 (plus satu test tablet 820 px). Pertama kali: `npx playwright install chromium`. Berjalan di job `web` pada CI.
