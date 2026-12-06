# Lampiran aset, storage S3, dan label QR

Acuan: [ADR-0005](adr/0005-object-storage-minio-sementara.md), [spec](spec/asset-management.md). Migrasi: `00012_attachments.sql`. Kode: `internal/storage`, `internal/db/attachments`, `internal/httpapi/attachments.go`, `internal/qrlabel`.

## Storage lewat satu interface

Kode bisnis hanya memakai `storage.FileStorage` (`PresignUpload`, `PresignDownload`, `Stat`, `Head`, `Delete`). Implementasinya `storage.S3`, memakai SDK S3 standar (`aws-sdk-go-v2`, Apache-2.0) tanpa fitur khusus MinIO. Mengganti MinIO dengan SeaweedFS, S3, atau R2 cukup mengubah konfigurasi:

| Variabel | Arti |
|---|---|
| `S3_ENDPOINT` | alamat service dari sisi backend |
| `S3_PUBLIC_ENDPOINT` | alamat di presigned URL, sebagaimana dilihat browser (kosong = `S3_ENDPOINT`) |
| `S3_REGION`, `S3_BUCKET`, `S3_PATH_STYLE` | region, nama bucket, bucket di path (MinIO/SeaweedFS) |
| `S3_ACCESS_KEY`, `S3_SECRET_KEY` | kredensial; boleh lewat `*_FILE`. Nilai dev ada di `.env.example`, tidak ada yang di-hardcode |
| `S3_AUTO_CREATE_BUCKET` | buat bucket saat start. Hanya `development` (config menolak di tempat lain) |
| `WEB_BASE_URL` | alamat web app; isi QR menunjuk ke sini |

Browser mengirim file langsung ke storage, jadi bucket produksi perlu CORS yang mengizinkan `PUT` dan `GET` dari alamat web app. MinIO dev mengizinkan semua asal secara bawaan.

## Alur upload dan download

1. `POST /assets/{id}/attachments` dengan `file_name`, `content_type`, `size`. Server memeriksa tipe, ukuran, dan ekstensi, membuat catatan `PENDING`, lalu memberi presigned PUT (5 menit) yang **terikat** ke tipe dan ukuran itu.
2. Klien `PUT` file ke URL tadi.
3. `POST /assets/{id}/attachments/{attachmentId}/complete`. Server melihat sendiri objek yang tersimpan: ada, ukuran dan tipe sama, dan byte awalnya memang tipe itu (`SniffOK`). Gagal = objek dan catatan dihapus. Lolos = `READY`, tertulis event aset `ATTACHMENT_ADDED` dan audit `attachment.added` di transaksi yang sama.
4. `GET /assets/{id}/attachments/{attachmentId}/download` memberi presigned GET (60 detik) setelah aset induknya terbukti ada di scope pembaca. Foto `inline`, selain itu `attachment`.
5. `DELETE /assets/{id}/attachments/{attachmentId}` menghapus catatan lalu objek; event `ATTACHMENT_REMOVED` dan audit `attachment.removed`.

## Keamanan

| Hal | Cara |
|---|---|
| Key tidak dipercaya dari klien | Key dibuat server dari id: `tenants/{tenant}/assets/{aset}/attachments/{id}`. Klien tidak mengirim dan tidak melihatnya (body menolak field tak dikenal). `storage.CheckKey` memeriksa awalan tenant dan `..` lagi sebelum setiap pemakaian; DB juga punya `CHECK` awalan tenant |
| Nama file asli | Disanitasi (`SanitizeFileName`: tanpa path, karakter kontrol/tak terlihat/bidi, tanda berbahaya), hanya untuk tampilan dan header unduh, tidak pernah jadi key. Ekstensi harus cocok dengan tipe |
| Tipe dan ukuran | Daftar putih: JPEG, PNG, WebP, PDF, DOCX, XLSX. Tanpa SVG/HTML/arsip. Foto maks 10 MiB, dokumen 25 MiB, 50 lampiran per aset. Dicek di API, di tanda tangan URL, saat `complete`, dan di `CHECK` DB |
| URL berumur pendek | Upload 5 menit, download 60 detik. Tiap download didahului cek scope |
| Scope | Lampiran ikut scope aset induk (tenant ∩ organisasi ∩ departemen ∩ kepemilikan) lewat `assets.Data("a")`. Di luar scope = `404`, sama dengan tidak ada. Melihat butuh `asset.read`, mengubah `asset.manage` |
| Tenant | RLS FORCE, composite FK `(tenant_id, asset_id)`, dan test integrasi lintas tenant |

## Label QR

- `GET /assets/{id}/label` (satuan) dan `POST /assets/labels` dengan `{"ids":[...]}` (massal, maks 100) menjawab halaman HTML siap cetak: QR (SVG), kode, nama, dan site.
- Isi QR hanya `{WEB_BASE_URL}/assets/{id}`: identitas aset. Siapa pun yang memindai tetap harus login dan hanya melihat sesuai haknya.
- Massal bersifat semua-atau-tidak: satu id di luar scope atau tidak ada membuat seluruh permintaan `404`, jadi tidak ada lembar parsial yang membocorkan id mana yang ada.
- Halaman dikirim dengan `Content-Security-Policy` tanpa script, `nosniff`, `no-store`. Teks nama di-escape (`html/template`).
- Web app mengambil halaman dengan token lalu membukanya di jendela baru untuk dicetak.

## Hak akses

Tidak ada permission baru. Aturan route di `httpapi/attachments.go` dan satu baris di [authz.md](authz.md).

## Test

- Unit: `internal/storage`, `internal/db/attachments` (kebijakan), `internal/qrlabel`, `internal/httpapi/attachments_test.go`.
- Integrasi (`make test-integration`, PostgreSQL dan MinIO dari compose): `internal/db/attachments/attachments_integration_test.go` mencakup siklus hidup beserta event dan audit, batas jumlah, scope situs/departemen/izin, isolasi tenant, aturan database, dan jalur penuh ke MinIO (upload tertolak bila tipe atau ukuran beda, byte palsu ditolak, unduh, hapus).

## Batasan sekarang

- Belum ada pemindai malware dan belum ada pembuangan EXIF dari foto.
- Catatan `PENDING` yang ditinggalkan (klien tidak memanggil `complete`) dan objeknya belum dibersihkan otomatis; butuh job berkala dan lifecycle rule di bucket.
- Pratinjau dokumen dan penggantian file belum ada: hapus lalu unggah ulang.
- MinIO tidak punya health check di compose; test integrasi menunggu bucket siap sendiri.
