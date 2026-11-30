# ADR-0015: Role berbasis permission dengan scope site, custom role di MVP

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

Melengkapi ADR-0001 (isolasi tenant), ADR-0006 (Keycloak), dan ADR-0009 (engine approval).

## Konteks

Satu orang sering punya tanggung jawab yang berbeda di site yang berbeda. Contohnya, Andi adalah Supervisor di Jakarta tapi hanya boleh melihat di Surabaya. Setiap pelanggan juga punya struktur kerja sendiri, misalnya "Teknisi Senior" yang boleh membuat WO. Pelanggan korporat biasanya menolak sistem yang role-nya kaku.

## Keputusan

- **Role = kumpulan permission** dari katalog yang ditetapkan sistem. Format permission `resource.action`, contoh `asset.read`, `wo.create`, `stock.adjust.request`
- **Penugasan role selalu punya scope**: seluruh tenant, satu perusahaan, atau site tertentu. Hak efektif user adalah gabungan semua penugasannya
- **7 role bawaan** (Admin Tenant, Manajer Site, Supervisor, Teknisi, Petugas Gudang, Petugas Opname, Viewer) terkunci, tapi bisa diduplikasi
- **Custom role masuk MVP**: Admin Tenant menyusun role dari katalog permission
- Beberapa permission punya **cakupan data**: `semua di scope` atau `hanya miliknya` (contoh: `wo.execute` hanya untuk WO yang ditugaskan ke dia)
- **Permission sensitif** (kelola pengguna dan role, aturan approval, pengaturan tenant) hanya boleh ada di role yang scope penugasannya seluruh tenant
- Hak menyetujui dokumen **tidak** diatur lewat permission, melainkan lewat aturan approval (role + site per langkah, ADR-0009)
- Keycloak hanya untuk autentikasi. Token berisi `user_id` dan `tenant_id`. Role dan permission disimpan di database aplikasi dan dicache sebentar (±1 menit), supaya pencabutan akses cepat berlaku

Pengaman:
- Deny by default, dan semua pengecekan dilakukan di server
- User tidak bisa memberi permission yang tidak ia miliki (mencegah eskalasi hak akses)
- Minimal satu Admin Tenant aktif
- Role yang masih dipakai tidak bisa dihapus. Mengubah role menampilkan jumlah user yang terdampak
- Semua perubahan role dan penugasan dicatat di audit log
- Akses tim dukungan vendor SaaS hanya dengan izin Admin Tenant, berbatas waktu, dan tercatat

## Alternatif yang dipertimbangkan

### Role preset saja di MVP
- **Kelebihan**: lebih cepat dibangun dan diuji, risiko salah konfigurasi kecil
- **Kenapa tidak**: pelanggan korporat butuh role yang sesuai struktur mereka, dan ini sering jadi syarat pembelian

### Role disimpan di token Keycloak
- **Kenapa tidak**: token membengkak karena role per site, dan role yang dicabut tetap berlaku sampai token kedaluwarsa

### Role global tanpa scope site
- **Kenapa tidak**: user multi-site perlu beberapa akun, atau malah mendapat akses ke semua site

## Konsekuensi

### Positif
- Satu model akses untuk pelanggan satu kantor maupun banyak kantor
- Pelanggan bisa menyesuaikan role tanpa perubahan kode

### Negatif
- Katalog permission harus dijaga stabil, karena mengganti nama permission berarti migrasi data role milik pelanggan
- Kombinasi role × scope × cakupan data memperbanyak skenario test

### Risiko
- Admin pelanggan salah menyusun role sehingga data bocor antar site → mitigasi: permission sensitif dibatasi, ada pratinjau "apa yang bisa dilakukan user ini", dan audit log
- Pengecekan izin terlewat di endpoint baru → mitigasi: middleware wajib di semua route dengan daftar permission per endpoint, plus test otomatis yang memastikan setiap route punya aturan
