# ADR-0017: Model izin enam lapis dan site bertingkat

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

Mengubah sebagian ADR-0002 (site kini bisa bertingkat). Memperluas ADR-0009, ADR-0015, dan ADR-0016.

## Konteks

- Pelanggan seperti bank dan BUMN punya kantor bawahan: Kantor Pusat → Kanwil → Cabang → Capem. Manajer Kanwil harus melihat semua kantor di bawahnya tanpa didaftarkan satu per satu. ADR-0002 belum mengizinkan site punya induk
- Model izin sudah tersebar di ADR-0015 dan 0016, tapi belum dicatat sebagai satu model utuh, termasuk aturan mana yang **bukan** izin
- Ada dua celah: filter departemen bernilai tetap jadi basi saat pegawai pindah departemen, dan pemilihan approver belum menghormati filter departemen

## Keputusan

### Model izin: RBAC dengan scope + atribut terbatas, enam lapis

| Lapis | Contoh | Tempat |
|---|---|---|
| 1. Tenant | PT A tidak melihat PT B | RLS PostgreSQL |
| 2. Izin (role) | Teknisi tidak punya `wo.create` | Authz service |
| 3. Scope (organisasi, departemen, kepemilikan) | Hanya site Jakarta, dept IT, WO miliknya | Authz service → filter SQL |
| 4. Field | Nilai perolehan butuh `asset.cost.read` | Penyusun response |
| 5. Status data | WO `DITUTUP` tidak bisa diedit | Domain / state machine |
| 6. Pemisahan tugas | Tidak boleh approve dokumen sendiri | Engine approval |

Lapis 5 dan 6 sengaja **bukan** izin, jadi tidak bisa dibuka lewat custom role, termasuk oleh Admin Tenant.

Lapis 2 dan 3 dijawab oleh satu sumber dengan dua fungsi: `Can(ctx, aksi, data)` untuk satu data dan `Filter(ctx, aksi, jenis)` untuk daftar (menghasilkan potongan `WHERE`). Repository data bisnis wajib menerima hasil `Filter`. Semua ini ditulis di Go tanpa layanan eksternal.

### Site bertingkat

- `sites.parent_site_id` dengan kedalaman bebas, dan closure table `site_paths (ancestor_id, descendant_id, depth)` yang diperbarui dalam transaksi yang sama dengan perubahan induk
- Induk site harus di perusahaan yang sama
- Penugasan role bisa memilih **"beserta bawahan"**. Saat login, scope diturunkan menjadi daftar site lalu dicache, jadi filter SQL tetap `site_id = ANY($allowed_sites)`
- Memindah cabang ke induk lain langsung mengubah akses (paling lambat saat cache ±1 menit habis)

### Filter departemen dinamis

Filter departemen pada penugasan punya dua mode: **departemen tertentu**, atau **ikuti departemen pegawai** (dibaca dari pegawai yang tertaut ke akun). Mode kedua jadi default, supaya akses otomatis ikut saat pegawai pindah departemen.

### Approver menghormati scope penugasan

- Kandidat approver untuk suatu langkah = pengguna dengan role yang diminta, yang penugasannya mencakup **site dan departemen dokumen** (penugasan tanpa filter departemen mencakup semua departemen)
- Langkah approval bisa menunjuk site relatif: **site dokumen**, **kantor induk site dokumen** (naik N tingkat), atau **site tertentu**. Contoh: WO di Capem Sidoarjo → Supervisor Capem → Manajer di kantor induk (Cabang Surabaya) → Manajer Kanwil Jatim, dengan satu aturan untuk semua cabang
- Kalau tidak ada kandidat di suatu langkah, langkah itu dieskalasi sesuai aturan, tidak dilewati diam-diam

## Alternatif yang dipertimbangkan

### ReBAC (OpenFGA/SpiceDB) untuk hierarki kantor
- **Kelebihan**: relasi bertingkat dan berbagai jenis hubungan bisa dimodelkan langsung
- **Kenapa tidak**: kebutuhan MVP masih berupa pohon (site, lokasi, departemen) plus kepemilikan. ReBAC butuh layanan terpisah dan sinkronisasi data, dan menyaring daftar ribuan aset jadi lambat. Akan ditinjau ulang kalau ada portal vendor atau berbagi aset per objek

### ABAC penuh (OPA/Cedar)
- **Kenapa tidak**: aturan bebas sulit dipahami admin pelanggan dan sulit dites. Atribut yang kita butuhkan sudah terbatas dan bisa ditulis langsung di kode

### Level "region" tetap di antara perusahaan dan site
- **Kenapa tidak**: jumlah tingkat tiap pelanggan berbeda (2 sampai 4 tingkat). Pohon dengan kedalaman bebas lebih umum

## Konsekuensi

### Positif
- Satu model akses untuk kantor tunggal, multi-cabang, maupun bertingkat
- Aturan approval berjenjang cukup satu untuk semua cabang
- Akses tidak basi saat pegawai pindah departemen atau cabang pindah induk

### Negatif
- Closure table harus selalu konsisten dengan `parent_site_id`
- Resolusi approver lebih rumit (site relatif + departemen)

### Risiko
- Penugasan "beserta bawahan" di kantor pusat tanpa sengaja membuka seluruh perusahaan → mitigasi: pratinjau akses yang menampilkan jumlah site dan aset yang tercakup sebelum disimpan
- Gabungan beberapa penugasan membuka lebih luas dari maksud admin → mitigasi: pratinjau akses gabungan per pengguna, dengan peringatan kalau ada penugasan yang lebih luas dari yang lain
