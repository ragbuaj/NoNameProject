# ADR-0018: Tampilan mobile berperilaku seperti aplikasi (shell mobile + PWA installable)

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

Melengkapi ADR-0008 (web responsif dulu). Batasan offline di ADR-0008 tetap berlaku.

## Konteks

Teknisi, petugas gudang, petugas opname, dan approver memakai sistem lewat HP. Kalau halaman desktop hanya "dipersempit" (sidebar ditumpuk di atas, tabel di-scroll ke samping, dialog di tengah layar), sistem terasa seperti situs web yang dipaksa muat, bukan aplikasi. Akibatnya pengguna lapangan malas mencatat, dan data jadi tidak lengkap. Aplikasi native baru menyusul setelah MVP (ADR-0008), jadi pengalaman aplikasi harus didapat dari web.

## Keputusan

- Di layar < 768 px, frontend memakai **shell mobile tersendiri**, bukan sekadar CSS responsif dari layout desktop. Komponen data dan API tetap sama
- Pola wajib di shell mobile:
  - **Bottom navigation** maksimal 5 tab: Beranda, Aset, **Scan** (tombol tengah), Tugas, Akun. Tidak ada sidebar
  - **Top app bar** dengan judul, tombol kembali, dan maksimal 2 aksi ikon
  - **Daftar berupa kartu**, bukan tabel. Filter lewat chip yang bisa di-scroll horizontal dan bottom sheet
  - **Bottom sheet** menggantikan dialog/modal. Form panjang dibuka sebagai layar penuh
  - **Tombol aksi utama menempel di bawah** (zona jempol), misalnya "Setujui", "Selesaikan WO", "Simpan & scan berikutnya"
  - Target sentuh minimal 44×44 px, font input minimal 16 px (supaya iOS tidak zoom otomatis), dan `inputmode` sesuai isian (angka, desimal)
  - Kamera langsung dari input foto (`capture`), dan scan QR selalu bisa dijangkau satu ketukan dari mana saja
  - Tombol kembali browser/gesture menutup sheet atau kembali satu layar, jadi state layar disimpan di URL
  - Memakai safe area (`env(safe-area-inset-*)`) dan tinggi `dvh`, bukan `100vh`
  - Loading berupa skeleton, ada pull-to-refresh di daftar, infinite scroll, dan pembaruan optimistis untuk aksi cepat seperti mencentang tugas
  - Beranda menyesuaikan role: teknisi melihat "Tugas saya hari ini" lebih dulu, approver melihat "Menunggu persetujuan"
- **PWA installable**: web app manifest (`display: standalone`, ikon, `theme_color`) dan service worker yang menyimpan app shell (HTML, JS, CSS, font). Jadi aplikasi bisa di-pasang ke layar utama, dibuka tanpa address bar, dan tetap tampil walaupun sinyal putus
- **Offline tetap terbatas** seperti ADR-0008: hasil scan opname masuk antrean IndexedDB. Fitur lain menampilkan banner "Offline" dan tombol simpan dinonaktifkan dengan jelas, tidak gagal diam-diam
- Halaman admin (master data, aturan approval, role, laporan besar) tetap desktop-first. Di HP, halaman ini cukup bisa dibaca, tanpa harus nyaman untuk diedit

## Alternatif yang dipertimbangkan

### CSS responsif dari layout desktop saja
- **Kelebihan**: satu layout, lebih cepat dibuat
- **Kenapa tidak**: hasilnya terasa seperti situs web yang menyempit. Tabel, sidebar, dan dialog di tengah tidak cocok untuk penggunaan satu tangan di lapangan

### Langsung aplikasi native (Expo) di MVP
- **Kenapa tidak**: sudah ditolak di ADR-0008 karena memperlambat MVP. Shell mobile web justru jadi purwarupa alur yang nanti dipindah ke Expo

## Konsekuensi

### Positif
- Pengguna lapangan mendapat pengalaman seperti aplikasi tanpa menunggu rilis store
- Alur dan komponen mobile jadi cetak biru untuk aplikasi Expo nanti

### Negatif
- Ada dua shell UI (desktop dan mobile) yang harus dijaga konsisten
- Batasan iOS: push notification web hanya jalan kalau PWA sudah di-install (iOS 16.4+), dan background sync tidak didukung. Jadi antrean opname dikirim saat aplikasi dibuka atau saat koneksi kembali, bukan di belakang layar

### Risiko
- Fitur baru hanya dibuat versi desktop → mitigasi: definition of done untuk halaman lapangan wajib menyertakan versi mobile, ditambah test e2e di viewport 390×844
- Cache service worker menyajikan versi lama setelah deploy → mitigasi: versi aset di nama file dan banner "Versi baru tersedia, muat ulang"
