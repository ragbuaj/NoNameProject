# ADR-0019: Master satuan (UoM) dengan satu satuan dasar tetap per item stok

**Tanggal**: 2026-12-15
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Pada rancangan awal modul stok spare part (Issue #35), satuan item masih berupa teks bebas. Sebelum tabel `stock_items`, `stock_balances`, dan `stock_transactions` dibangun di Issue #22, perlu diputuskan apakah sistem memakai teks bebas, master satuan tetap per item, atau master satuan dengan tabel konversi (misalnya `1 box = 12 pcs`).

## Keputusan

Sistem menggunakan **master satuan (`public.stock_uoms`)** per tenant dan mengikat setiap item stok (`public.stock_items`) ke **satu satuan dasar tetap (`base_uom_id`)** tanpa konversi satuan di MVP.

1. Setiap tenant mendapat daftar satuan dasar standar (`PCS`, `UNIT`, `SET`, `LITER`, `METER`, `KG`, `BOX`, `ROLL`) yang dapat ditambah melalui master satuan.
2. Seluruh saldo (`stock_balances`) dan transaksi (`MASUK`, `KELUAR`, `TRANSFER`, `PENYESUAIAN`) dicatat dalam satuan dasar item tersebut dengan tipe `numeric(14,3)` dan guard `CHECK (qty >= 0)`.
3. Skema tetap terbuka untuk penambahan tabel konversi (`stock_item_uom_conversions`) pada fase pasca-MVP tanpa perubahan breaking pada `stock_items` maupun `stock_balances`.

## Alternatif yang dipertimbangkan

### Master satuan + konversi satuan per item di MVP
- **Kelebihan**: Mendukung input pembelian dalam satuan grosir (mis. box/drum) lalu pemakaian dalam satuan eceran (pcs/liter).
- **Kenapa tidak sekarang**: Menambah kompleksitas validasi presisi desimal, risiko salah faktor konversi, dan beban UI pada fase MVP.

### Teks bebas per item
- **Kelebihan**: Implementasi paling sederhana.
- **Kenapa tidak**: Rawan inkonsistensi (`pcs` vs `Pcs` vs `buah`) saat pencarian, filter, dan pelaporan.

## Konsekuensi

### Positif
- Penamaan satuan konsisten di seluruh gudang, Work Order, dan laporan.
- Perhitungan saldo atomik lebih sederhana dan bebas kesalahan pembulatan konversi.

### Negatif
- Pembelian dalam kemasan grosir (mis. 1 box = 12 pcs) harus diinput dalam jumlah satuan dasar (`12 pcs`) sampai fitur konversi ditambahkan pasca-MVP.
