export const master: { id: Record<string, string>; en: Record<string, string> } = {
  id: {
    // Shared master data labels
    'master.code': 'Kode',
    'master.name': 'Nama',
    'master.status': 'Status',
    'master.active': 'Aktif',
    'master.parent': 'Induk',
    'master.company': 'Perusahaan',
    'master.site': 'Site',
    'master.department': 'Departemen',
    'master.select': 'Pilih…',
    'master.loadMore': 'Muat lagi',
    'master.rowActions': 'Aksi {name}',

    // Shared notices & validation
    'master.checkFields': 'Periksa kembali isian yang ditandai.',
    'master.staleReloaded': 'Data sudah diubah orang lain; isian dimuat ulang.',
    'master.noCompanies': 'Belum ada perusahaan yang bisa Anda lihat.',
    'master.confirmDelete': '{action} "{name}"? Tindakan ini tidak bisa dibatalkan.',

    // Employee account status
    'master.account.linked': 'Tertaut',
    'master.account.unlinked': 'Belum tertaut',

    // Vendor roles
    'master.vendor.role.SUPPLIER': 'Supplier',
    'master.vendor.role.SERVICE': 'Penyedia jasa',
    'master.vendor.role.BOTH': 'Keduanya',

    // Access control
    'master.access.builtin': 'Bawaan',
    'master.access.deptMode.ALL': 'Semua departemen',
    'master.access.deptMode.FIXED': 'Departemen tertentu',
    'master.access.deptMode.FOLLOW_EMPLOYEE': 'Ikuti departemen pegawai',

    // Failure code kinds
    'master.failure.kind.SYMPTOM': 'Gejala',
    'master.failure.kind.CAUSE': 'Penyebab',
    'master.failure.kind.ACTION': 'Tindakan',
  },
  en: {
    // Shared master data labels
    'master.code': 'Code',
    'master.name': 'Name',
    'master.status': 'Status',
    'master.active': 'Active',
    'master.parent': 'Parent',
    'master.company': 'Company',
    'master.site': 'Site',
    'master.department': 'Department',
    'master.select': 'Select…',
    'master.loadMore': 'Load more',
    'master.rowActions': 'Actions for {name}',

    // Shared notices & validation
    'master.checkFields': 'Please check the highlighted fields.',
    'master.staleReloaded': 'This record was modified by someone else; the form has been reloaded.',
    'master.noCompanies': 'No companies available to view.',
    'master.confirmDelete': '{action} "{name}"? This action cannot be undone.',

    // Employee account status
    'master.account.linked': 'Linked',
    'master.account.unlinked': 'Not linked',

    // Vendor roles
    'master.vendor.role.SUPPLIER': 'Supplier',
    'master.vendor.role.SERVICE': 'Service provider',
    'master.vendor.role.BOTH': 'Both',

    // Access control
    'master.access.builtin': 'Built-in',
    'master.access.deptMode.ALL': 'All departments',
    'master.access.deptMode.FIXED': 'Specific department',
    'master.access.deptMode.FOLLOW_EMPLOYEE': "Follow employee's department",

    // Failure code kinds
    'master.failure.kind.SYMPTOM': 'Symptom',
    'master.failure.kind.CAUSE': 'Cause',
    'master.failure.kind.ACTION': 'Action',
  },
}
