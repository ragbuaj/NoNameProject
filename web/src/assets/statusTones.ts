export type Tone = 'success' | 'warning' | 'danger' | 'info' | 'neutral'

/** Colour of each asset status (the word is always shown too, so colour is never the only signal). */
export const statusTones: Record<string, Tone> = {
  DIPESAN: 'info',
  AKTIF: 'success',
  DALAM_PERBAIKAN: 'warning',
  IDLE: 'neutral',
  DIPINJAM: 'info',
  HILANG: 'danger',
  DIHAPUSKAN: 'neutral',
}
