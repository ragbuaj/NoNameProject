# Master pegawai dan tautan ke akun pengguna

Keputusan arsitekturnya ada di [ADR-0014](adr/0014-gudang-lokasi-master-pegawai-vendor.md). Spesifikasinya di [spec §3.7 dan §8](spec/asset-management.md#37-pegawai-vs-pengguna).

**Pegawai** = orang di perusahaan pelanggan. **Pengguna** = akun login. Contoh: OB pemegang kunci gudang adalah pegawai tanpa akun.

## Tabel

Migrasi `00005_employees.sql`, mengikuti pola RLS di [multi-tenancy.md](multi-tenancy.md).

| Kolom | Keterangan |
|---|---|
| `company_id` | tetap sejak dibuat |
| `site_id`, `department_id` | wajib, harus milik perusahaan yang sama (FK komposit) |
| `employee_no` | unik per perusahaan; boleh `/`, contoh `2020/001` |
| `name`, `position` | `position` boleh kosong |
| `is_active`, `version` | nonaktif, bukan hapus; optimistic locking |

Tautan akun hanya disimpan di **`users.employee_id`** (unik, jadi satu-ke-satu). Spec §8 juga menyebut `employees.user_id`; kolom itu sengaja tidak dibuat supaya tidak ada dua sumber yang bisa berbeda. API tetap mengembalikan akun tertaut di field `user`.

## Data pribadi

- Hanya nomor induk, nama, jabatan, dan tempat kerja. **Tanpa** NIK KTP, tanggal lahir, atau alamat rumah.
- Nama dan nomor induk tidak ditulis ke log atau pesan error.
- Akses tertutup secara default (lihat tabel izin di bawah). Respons memakai `Cache-Control: no-store`.
- `?q=` berisi potongan nama, jadi access log di proxy/load balancer sebaiknya tidak menyimpan query string.

## Izin

Semua dicek di handler (dari cache) dan, untuk tulis, dicek ulang di dalam transaksi.

| Aksi | Izin (harus seluruh tenant) |
|---|---|
| Lihat, tambah, ubah pegawai | `masterdata.manage` |
| Tautkan / lepas akun, daftar akun yang belum tertaut | `user.manage` |
| Ganti departemen atau status pegawai **yang sudah tertaut** | `masterdata.manage` **dan** `user.manage` |

Baris terakhir ada karena departemen pegawai menentukan cakupan penugasan `FOLLOW_EMPLOYEE`: tanpa aturan ini, pengelola master data bisa mengubah akses orang lain.

**Tidak bisa menaikkan hak.** Tautkan, lepas, atau ganti departemen/status pegawai berakun mengubah jangkauan penugasan `FOLLOW_EMPLOYEE` dan "hanya miliknya" akun itu. Jadi pelaku harus bisa memberikan permission tersebut sendiri (aturan yang sama seperti mencabut penugasan). Contoh: pemegang `user.manage` yang juga Supervisor dengan departemen "ikuti pegawai" tidak bisa menautkan dirinya ke pegawai Keuangan. Admin Tenant selalu bisa. Trigger database juga memaksa penulis mana pun mengambil `lock_tenant_authz`.

Akun nonaktif tidak bisa ditautkan (`409 user_inactive`).

## Pegawai nonaktif

- Tidak ada `DELETE`: app tidak punya grant-nya.
- Tidak bisa dipilih untuk hal baru. Penjaganya `employees.LockActive(ctx, tx, id)`: gagal kalau pegawai nonaktif, dan menahan barisnya sampai transaksi selesai. **Modul aset (custodian) dan WO (teknisi) wajib memanggilnya** saat membuat referensi baru. Pilihan di UI memakai `?active=true`.
- Tautan akun yang sudah ada tetap tersimpan. Akunnya **tidak** otomatis dinonaktifkan.

## API (`/api/v1`)

| Method | Path | Keterangan |
|---|---|---|
| GET | `/employees?company_id=&active=&q=&cursor=&limit=` | urut nama; `limit` 1–200 (default 50); `next_cursor` `null` di halaman terakhir |
| POST | `/employees` | `{company_id, site_id, department_id, employee_no, name, position, is_active}` |
| GET / PUT | `/employees/{id}` | `PUT` wajib `version`, `position`, `is_active`; `company_id` tidak boleh dikirim |
| PUT | `/employees/{id}/user` | `{user_id}`; mengirim pasangan yang sama dua kali aman |
| DELETE | `/employees/{id}/user` | lepas tautan; aman diulang |
| GET | `/employee-linkable-users` | akun aktif yang belum tertaut |

`cursor` yang tidak cocok dengan pegawai mana pun menghasilkan halaman kosong.

Kode error tambahan (409): `number_taken`, `employee_inactive`, `user_inactive`, `employee_linked`, `user_linked`.

Perusahaan, site, atau departemen yang masih punya pegawai tidak bisa dihapus (`409 in_use`).

## Layar web

Menu **Pegawai** (`/master/pegawai`): daftar dengan pencarian dan filter, form tambah/ubah, dan bagian **Akun pengguna** (hanya untuk pemegang `user.manage`).

## Belum dicakup

- Akses baca bercakupan (per site/departemen, "hanya miliknya") lewat `authz.Can`/`Filter`: #10. Di #10, penugasan `FOLLOW_EMPLOYEE` untuk akun tanpa pegawai **atau dengan pegawai nonaktif** harus dianggap tidak punya departemen.
- Daftar "perlu serah terima" saat pegawai dinonaktifkan: menunggu modul aset.
- Import Excel, retensi/anonimisasi, dan ekspor data milik pegawai.
- Audit log: #13.
