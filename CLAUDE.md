# NoNameProject

## Checklist system design: KanonGrid

Project ini memakai **KanonGrid** (https://ragbuaj.github.io/KanonGrid/#/id) sebagai checklist best practice system design. Pakai versi bahasa Indonesia.

Akses lewat MCP server `kanongrid` (terdaftar di `.mcp.json`). Selalu kirim `lang: "id"`.

### Kapan dipakai
- **Sebelum desain / bikin fitur baru**: cari modul yang relevan (`search_practices` atau `list_modules`), lalu baca item **Wajib**-nya (`get_module`, `get_practice`) dan ikuti.
- **Setelah implementasi**: cek item yang masih terbuka (`list_open_items`), lalu catat yang sudah terpenuhi dengan `set_progress`.
- **Saat review**: pakai `list_open_items` sebagai daftar periksa.

### Aturan mencatat progres
- File progres: `kanongrid-progress.json` di root project (default tool, jangan diganti).
- `status: "done"` hanya kalau benar-benar ada di kode. `note` wajib berisi bukti, contoh: `src/auth/hash.ts:42`.
- `status: "na"` kalau modul/item tidak relevan untuk project ini. `note` berisi alasannya, contoh: `Tidak ada pembayaran di project ini`.
- Jangan tandai `done` hanya karena rencananya ada.

Progres bisa diimpor ke web KanonGrid lewat **Ekspor** → **Impor file** → **Gabungkan**.
