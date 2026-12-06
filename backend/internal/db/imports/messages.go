package imports

import "strings"

func upper(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// Messages are the Indonesian texts of the codes, for the result file and
// the preview. One place, so the file and the screen say the same thing.
var messages = map[string]string{
	"required":           "wajib diisi",
	"invalid":            "nilainya tidak valid",
	"invalid_format":     "formatnya tidak valid",
	"invalid_characters": "mengandung karakter yang tidak diizinkan",
	"too_long":           "terlalu panjang",
	"not_found":          "tidak ditemukan",
	"inactive":           "tidak aktif",
	"wrong_role":         "vendor tidak punya peran yang dibutuhkan",
	"name_taken":         "nama sudah dipakai",
	"code_taken":         "kode sudah dipakai",
	"number_taken":       "nomor sudah dipakai",
	"forbidden":          "tidak punya izin untuk data ini",
	"not_allowed":        "tidak boleh diisi oleh akun ini",
	"unknown":            "kolom ini tidak dikenal untuk kategori ini",
	"archived":           "kolom khusus ini sudah diarsipkan",
	"too_many":           "terlalu banyak kolom khusus",
	"invalid_parent":     "induk tidak ada di site yang sama",
	"too_deep":           "pohon terlalu dalam",
	"cycle":              "membentuk lingkaran",
	"site_locked":        "site tidak boleh berbeda",
	"unavailable":        "kode aset tidak bisa dibuat dari format tenant ini",
	"unexpected":         "gagal diproses; coba lagi atau hubungi admin",
}

// Message returns the text of a code; an unknown code is shown as it is.
func Message(code string) string {
	if m, ok := messages[code]; ok {
		return m
	}
	return code
}

// failureMessages are the texts of failure codes of a whole file.
var failureMessages = map[string]string{
	"file_missing":      "file tidak ditemukan di penyimpanan",
	"file_too_large":    "file terlalu besar",
	"file_mismatch":     "isi file tidak sama dengan yang dinyatakan saat unggah",
	"file_changed":      "file berubah setelah divalidasi; unggah ulang",
	"too_many_rows":     "baris terlalu banyak",
	"too_many_columns":  "kolom terlalu banyak",
	"cell_too_long":     "ada sel yang terlalu panjang",
	"macro_not_allowed": "file mengandung makro, objek tertanam, atau tautan luar",
	"unreadable":        "file tidak bisa dibaca sebagai CSV atau XLSX",
	"empty":             "file kosong",
	"missing_column":    "ada kolom wajib yang tidak ada di baris pertama",
	"unknown_column":    "ada kolom yang tidak dikenal di baris pertama",
	"duplicate_column":  "ada kolom yang muncul dua kali",
	"forbidden":         "akun tidak (lagi) punya izin untuk jenis impor ini",
	"internal_error":    "gagal diproses; coba unggah ulang atau hubungi admin",
}

// FailureMessage returns the text of a file-level failure code.
func FailureMessage(code string) string {
	if m, ok := failureMessages[code]; ok {
		return m
	}
	return code
}
