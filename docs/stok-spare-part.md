# Stok Spare Part (Item, Saldo per Gudang & Transaksi)

Acuan: [spec §3.7](spec/asset-management.md), [ADR-0010](adr/0010-money-and-numeric.md), [ADR-0014](adr/0014-audit-trail.md), [ADR-0015](adr/0015-rbac-model.md). Isolasi data: [multi-tenancy.md](multi-tenancy.md). Hak akses: [hak-akses.md](hak-akses.md).

Fitur Stok Spare Part mengelola satuan dasar (`public.stock_uoms`), master spare part (`public.stock_items`), saldo stok per lokasi bertipe `GUDANG` (`public.stock_balances`), serta buku besar mutasi stok yang bersifat immutable (`public.stock_transactions`).

---

## 1. Skema database (`00030_spare_part_stock.sql`)

Seluruh tabel menggunakan `public.enable_tenant_rls(...)` (`FORCE ROW LEVEL SECURITY` + policy `RESTRICTIVE` berbasis `app.tenant_id`), kunci asing komposit `(tenant_id, id)`, serta grant kolom eksplisit ke `app_runtime`.

| Tabel | Peran & aturan utama |
|---|---|
| `public.stock_uoms` | Satuan dasar tingkat tenant (`UNIQUE (tenant_id, code)`). Delapan satuan bawaan (`PCS`, `UNIT`, `SET`, `LITER`, `METER`, `KG`, `BOX`, `ROLL`) dibuat otomatis secara lazy saat `ListUoMs` pertama kali dipanggil. |
| `public.stock_items` | Master spare part tingkat tenant: `sku` (`UNIQUE (tenant_id, sku)`), `name`, `base_uom_id`, `category`, `min_stock` (`numeric(14,3)`), `default_unit_cost` (`numeric(18,2)`, nullable), `notes`, `is_active`, dan `version` (optimistic locking). |
| `public.stock_balances` | Saldo per pasangan `(stock_item_id, warehouse_location_id)` yang terikat pada `company_id` dan `site_id` gudang, dengan constraint `qty >= 0` (`stock_balances_qty_nonneg`). |
| `public.stock_transactions` | Buku besar mutasi stok yang tidak dapat diubah/dihapus: `tx_no` (`STK-YYYY-XXXXXX`), `tx_type` (`MASUK` \| `KELUAR` \| `TRANSFER` \| `PENYESUAIAN`), gudang asal & tujuan (untuk `TRANSFER`), opsional `vendor_id` & `work_order_id`, `qty_delta`, `balance_after`, `unit_cost`, `reference_no`, `notes`, `created_by`, dan `created_at`. |

---

## 2. Aturan transaksi & integritas saldo

- **Validasi gudang**: lokasi sumber (dan lokasi tujuan pada `TRANSFER`) wajib aktif dan bertipe `GUDANG`; lokasi selain `GUDANG` ditolak dengan `422 not_warehouse`.
- **Penguncian deterministik**: setiap transaksi membuat baris saldo bila belum ada lalu mengunci baris `stock_balances` dengan `SELECT ... FOR UPDATE` dalam urutan `warehouse_location_id` yang deterministik untuk mencegah deadlock pada transaksi `TRANSFER` paralel.
- **Saldo tidak boleh negatif**: pengeluaran (`KELUAR`), transfer (`TRANSFER`), atau penyesuaian negatif (`PENYESUAIAN`) yang melebihi saldo tersedia ditolak dengan `409 insufficient_stock`.
- **Ketentuan per jenis transaksi (`tx_type`)**:
  - `MASUK`: `qty > 0`, menambah saldo gudang asal; dapat menyertakan `vendor_id` dan `unit_cost`.
  - `KELUAR`: `qty > 0` (disimpan sebagai `qty_delta` negatif), mengurangi saldo gudang asal; dapat dikaitkan ke `work_order_id`.
  - `TRANSFER`: `qty > 0`, wajib menyertakan `destination_warehouse_location_id` yang berbeda dari gudang asal; mengurangi saldo gudang asal dan menambah saldo gudang tujuan secara atomik.
  - `PENYESUAIAN`: `qty != 0` (positif atau negatif), wajib menyertakan `notes` sebagai alasan penyesuaian.
- **Audit trail**: pembuatan UoM, pembuatan/pembaruan item, serta setiap transaksi stok dicatat secara atomik pada `public.audit_logs`.

---

## 3. Hak akses & cakupan data

Master satuan (`stock_uoms`) dan master item (`stock_items`) bersifat tingkat tenant, sedangkan daftar gudang, saldo (`stock_balances`), dan transaksi (`stock_transactions`) dibatasi pada cakupan `company_id` dan `site_id`.

| Izin | Kemampuan |
|---|---|
| `stock.move` | Membaca seluruh data stok dalam cakupan, mengelola UoM & master item, serta mencatat transaksi `MASUK`, `KELUAR`, dan `TRANSFER`. |
| `stock.adjust` | Membaca seluruh data stok dalam cakupan, mengelola UoM & master item, serta mencatat transaksi `PENYESUAIAN`. |
| `stock.adjust.request` | Akses baca (read-only) untuk UoM, gudang, item, saldo, dan riwayat transaksi dalam cakupan. |

---

## 4. Endpoint HTTP (`/api/v1/stock`)

| Method & Path | Izin | Ringkasan |
|---|---|---|
| `GET /api/v1/stock/uoms` | `stock.move` \| `stock.adjust` \| `stock.adjust.request` | Daftar satuan (lazy seed 8 satuan bawaan). Mengembalikan `{ items }`. |
| `POST /api/v1/stock/uoms` | `stock.move` \| `stock.adjust` | Menambah satuan baru (`{ code, name }`). Mengembalikan `201`. |
| `GET /api/v1/stock/warehouses` | `stock.move` \| `stock.adjust` \| `stock.adjust.request` | Daftar lokasi aktif bertipe `GUDANG` dalam cakupan pengguna. Mengembalikan `{ items }`. |
| `GET /api/v1/stock/items` | `stock.move` \| `stock.adjust` \| `stock.adjust.request` | Daftar item dengan filter `q`, `category`, `only_active`, `low_stock_only`, `limit`, `offset`. Mengembalikan `{ items, total, summary }`. |
| `POST /api/v1/stock/items` | `stock.move` \| `stock.adjust` | Membuat master item spare part. Mengembalikan `201`. |
| `GET /api/v1/stock/items/{id}` | `stock.move` \| `stock.adjust` \| `stock.adjust.request` | Detail item beserta rincian saldo per gudang dalam cakupan (`balances`). |
| `PATCH /api/v1/stock/items/{id}` | `stock.move` \| `stock.adjust` | Memperbarui master item dengan optimistic locking (`version`). Mengembalikan `200`. |
| `GET /api/v1/stock/balances` | `stock.move` \| `stock.adjust` \| `stock.adjust.request` | Daftar saldo per gudang dengan filter `stock_item_id`, `warehouse_location_id`, `site_id`, `low_stock_only`, `q`, `limit`, `offset`. Mengembalikan `{ items, total }`. |
| `GET /api/v1/stock/transactions` | `stock.move` \| `stock.adjust` \| `stock.adjust.request` | Riwayat transaksi dengan filter `stock_item_id`, `warehouse_location_id`, `site_id`, `tx_type`, `work_order_id`, `q`, `limit`, `offset`. Mengembalikan `{ items, total }`. |
| `POST /api/v1/stock/transactions` | `stock.move` (`MASUK`/`KELUAR`/`TRANSFER`) atau `stock.adjust` (`PENYESUAIAN`) | Mencatat transaksi stok baru secara atomik. Mengembalikan `201`. |

### Kode kesalahan umum
- `400`: JSON tidak valid atau parameter query tidak valid.
- `401` / `403`: belum terautentikasi atau tidak memiliki izin sesuai operasi / `tx_type`.
- `404 not_found`: item atau gudang tidak ditemukan atau berada di luar cakupan data pengguna.
- `409 duplicate`: kode UoM atau SKU sudah digunakan di tenant yang sama.
- `409 version_conflict`: versi optimistic lock item sudah kedaluwarsa.
- `409 insufficient_stock`: saldo gudang tidak mencukupi untuk pengeluaran, transfer, atau penyesuaian negatif.
- `422 not_warehouse`: lokasi yang dipilih bukan bertipe `GUDANG`.
- `422 validation_failed`: validasi field gagal (menyertakan peta `fields`).
- `503 busy`: batas waktu kunci terlampaui (menyertakan header `Retry-After: 1`).
