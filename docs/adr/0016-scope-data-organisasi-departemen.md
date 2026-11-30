# ADR-0016: Scope data berlapis: tenant, organisasi, departemen, kepemilikan

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

Memperluas ADR-0015 (role dan hak akses). Berhubungan dengan ADR-0001 (RLS tenant) dan ADR-0014 (pegawai).

## Konteks

ADR-0015 menetapkan scope penugasan per tenant, perusahaan, atau site. Tapi ada kebutuhan yang tidak tertangani: Kepala IT ingin melihat semua laptop milik departemen IT di semua site, tanpa melihat aset departemen lain. Tanpa scope departemen, ia harus diberi akses ke seluruh aset perusahaan.

## Keputusan

Akses ke sebuah data adalah irisan dari empat lapis:

```
Tenant (RLS) ∩ Organisasi (tenant/perusahaan/site) ∩ Departemen (opsional) ∩ Kepemilikan (semua/miliknya)
```

- **Penugasan role** = `(role, scope organisasi, departemen opsional)`. Contoh: Viewer @ PT Maju Jaya, departemen IT
- Departemen milik satu perusahaan, jadi filter departemen hanya sah kalau scope organisasinya ada di perusahaan itu
- **Data yang punya departemen**: aset (beserta komponennya), laporan kerusakan, Work Order, jadwal PM, mutasi, penghapusan aset, dan baris hasil opname. Departemen WO dan laporan diambil dari aset target
- **Data tanpa departemen** (saldo dan transaksi stok, sesi opname, lokasi): penugasan yang berfilter departemen **tidak** memberi akses ke data ini (deny by default). Kalau dibutuhkan, berikan penugasan terpisah tanpa departemen
- **Kepemilikan** ("hanya miliknya") per jenis data: WO = ditugaskan ke saya, laporan kerusakan = saya pelapornya, aset = saya custodian-nya, pengajuan = saya yang mengajukan. Karena itu akun harus ditautkan ke pegawai untuk memakai cakupan ini
- **Penerapan**: tenant lewat RLS. Organisasi, departemen, dan kepemilikan dicek di lapisan aplikasi lewat satu helper wajib yang menghasilkan filter query dari konteks login. Tabel transaksi menyimpan `site_id` dan `department_id` langsung supaya bisa di-index, dan disinkronkan lewat trigger saat aset pindah lokasi atau departemen
- Scope juga berlaku untuk pencarian, ekspor, laporan, notifikasi, cache, dan background job
- Hak menyetujui tetap mengikuti aturan approval (ADR-0009), bukan scope lihat

Kasus lintas site:
- Aset yang sedang dimutasi tetap milik site asal sampai berstatus `DITERIMA`. Site tujuan melihatnya sebagai "akan datang"
- Dokumen mutasi terlihat oleh site asal dan site tujuan
- Riwayat aset terlihat penuh oleh siapa pun yang boleh melihat aset itu sekarang

## Alternatif yang dipertimbangkan

### Departemen hanya sebagai filter tampilan
- **Kelebihan**: setiap query cukup mengecek satu dimensi, dan jumlah kombinasi test lebih sedikit
- **Kenapa tidak**: Kepala departemen harus diberi akses seluruh perusahaan, jadi melanggar least privilege

### Site dan departemen lewat RLS
- **Kenapa tidak**: aturannya per user, per permission, dan per penugasan. Policy database jadi rumit, lambat, dan sulit dites

## Konsekuensi

### Positif
- Least privilege bisa diterapkan untuk struktur matriks (site × departemen)
- Satu helper untuk semua filter, jadi aturan tidak tersebar

### Negatif
- Setiap query data berdepartemen mengecek dua dimensi organisasi
- Kolom `site_id` dan `department_id` diduplikasi di tabel transaksi dan harus dijaga konsisten

### Risiko
- Endpoint, ekspor, atau pencarian lupa memakai helper scope → mitigasi: query data bisnis hanya boleh lewat repository yang mewajibkan konteks scope, plus test otomatis "user scope A meminta data B → 404" untuk setiap endpoint
- Data lama tidak ikut pindah departemen saat aset dipindah departemen → mitigasi: trigger sinkronisasi dan event `DEPARTMENT_CHANGED` di riwayat aset
