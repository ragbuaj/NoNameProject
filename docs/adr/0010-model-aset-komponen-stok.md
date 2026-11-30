# ADR-0010: Aset serialized vs item stok, komponen sebagai pohon aset

**Tanggal**: 2026-11-30
**Status**: accepted
**Pengambil keputusan**: Ragil Budhi Ajie

## Konteks

Perbaikan membutuhkan alat dan penggantian komponen. Sebagian komponen punya nomor seri dan riwayat sendiri (mesin genset), sebagian lagi habis pakai (filter, baut). Alat dipakai bergantian, bukan dikonsumsi.

## Keputusan

- **Aset** = record per unit (serialized). Komponen serialized adalah aset anak (`parent_asset_id`), dan pemasangan/pelepasan dicatat sebagai event
- **Item stok** = berbasis jumlah per site, dikurangi lewat transaksi stok
- **Alat** = aset dengan `is_tool`. Dipesan (dijaga exclusion constraint rentang waktu), dipinjam, lalu dikembalikan
- Riwayat aset disimpan sebagai event append-only (`asset_events`)

## Alternatif yang dipertimbangkan

### Semua komponen sebagai item stok
- **Kenapa tidak**: kehilangan riwayat komponen mahal yang berpindah antar aset

### Semua komponen sebagai aset
- **Kenapa tidak**: barang habis pakai dalam jumlah besar jadi ribuan record tanpa manfaat

## Konsekuensi

### Positif
- Bisa menjawab "komponen apa yang pernah diganti" dan "part/alat apa yang dipakai di WO"
- Riwayat lengkap tanpa kehilangan data

### Negatif
- Ada dua mekanisme (event aset dan transaksi stok) yang harus dipahami user

### Risiko
- Stok minus karena request bersamaan → mitigasi: `CHECK (qty >= 0)` dan update atomik
