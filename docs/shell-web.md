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
    DataTable.tsx         tabel generik + kartu di HP + Pager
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
4. Untuk halaman lapangan, tambahkan versi mobile (kartu lewat `renderCard`) dan test e2e di `web/e2e` (definition of done ADR-0018).

## Komponen bersama

- **DataTable**: `columns` (`id`, `header`, `cell`, `sortKey` opsional), `rows`, `rowKey`, `loading`, `sort`/`onSort` (urut di server), `renderCard` (kartu di bawah 768 px; tanpa ini tabel dipakai di semua lebar). Skeleton saat load pertama, `aria-busy` saat load berikutnya. Filter, ekspor, dan paging tetap di halaman karena itu query server tiap daftar; `Pager` untuk tombol offset. Dipakai di Aset, Vendor, Pegawai. Tabel kecil di dalam form (departemen, penugasan role, baris galat impor) memang belum dipindah.
- **TreeSelect** dan **DynamicFields** sudah ada dan dipakai bersama sebelum issue ini; tidak diubah.
- **BottomSheet**: dialog modal dari bawah, Esc/tap luar/tombol Tutup menutup, fokus dijaga di dalam dan dikembalikan ke pembuka.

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

- `npm test`: Vitest (DataTable, BottomSheet, Shell untuk izin dan shell mobile, service worker).
- `npm run test:e2e`: Playwright dengan Chromium terhadap build produksi (`vite preview`). API dan login Keycloak di-mock di browser (`e2e/support.ts`), jadi tidak butuh backend atau Keycloak. Proyek `mobile` memakai viewport 390x844. Pertama kali: `npx playwright install chromium`. Berjalan di job `web` pada CI.
