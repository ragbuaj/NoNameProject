import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export const WORK_REQUEST_URGENCIES = ['LOW', 'MEDIUM', 'HIGH', 'CRITICAL'] as const
export type WorkRequestUrgency = (typeof WORK_REQUEST_URGENCIES)[number]

export const WORK_REQUEST_STATUSES = ['OPEN', 'VERIFIED', 'REJECTED'] as const
export type WorkRequestStatus = (typeof WORK_REQUEST_STATUSES)[number]

export type WorkRequestPhotoStatus = 'PENDING' | 'READY'

export const MAX_PHOTOS_PER_REQUEST = 5
export const MAX_PHOTO_BYTES = 10 * 1024 * 1024
export const ALLOWED_PHOTO_TYPES = ['image/jpeg', 'image/png', 'image/webp'] as const

export interface WorkRequestPhoto {
  id: string
  work_request_id: string
  file_name: string
  content_type: string
  size: number
  status: WorkRequestPhotoStatus
  uploaded_by: string
  created_at: string
}

export interface WorkRequest {
  id: string
  request_no: string
  asset_id: string
  asset_code: string
  asset_name: string
  company_id: string
  site_id: string
  site_name: string
  department_id: string | null
  title: string
  description: string
  urgency: WorkRequestUrgency
  reported_by: string
  reporter_name: string
  reported_at: string
  status: WorkRequestStatus
  verified_by: string | null
  verifier_name: string | null
  verified_at: string | null
  verification_note: string | null
  rejection_reason: string | null
  work_order_id: string | null
  version: number
  created_at: string
  updated_at: string
  photos: WorkRequestPhoto[]
}

export interface WorkRequestFilter {
  status?: WorkRequestStatus | ''
  urgency?: WorkRequestUrgency | ''
  assetId?: string
  q?: string
  limit?: number
}

export interface CreateWorkRequestInput {
  asset_id: string
  title: string
  description?: string
  urgency?: WorkRequestUrgency
}

export interface PhotoUploadTicket {
  photo: WorkRequestPhoto
  upload: {
    url: string
    method: string
    headers: Record<string, string>
    expires_at: string
  }
}

export interface PhotoDownloadInfo {
  url: string
  method: string
  expires_at: string
}

const base = '/api/v1/work-requests'
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

function buildListQuery(filter: WorkRequestFilter): string {
  const params = new URLSearchParams()
  if (filter.status) params.set('status', filter.status)
  if (filter.urgency) params.set('urgency', filter.urgency)
  if (filter.assetId) params.set('asset_id', filter.assetId)
  if (filter.q && filter.q.trim()) params.set('q', filter.q.trim())
  if (filter.limit && filter.limit > 0) params.set('limit', String(filter.limit))
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

/** Infers an allowed image MIME type when the browser omits File.type. */
export function resolvePhotoContentType(file: File): string {
  if (file.type) return file.type
  const lower = file.name.toLowerCase()
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg'
  if (lower.endsWith('.png')) return 'image/png'
  if (lower.endsWith('.webp')) return 'image/webp'
  return ''
}

export const workRequestApi = {
  list: (token: string, filter: WorkRequestFilter = {}, signal?: AbortSignal) =>
    call<{ items: WorkRequest[] }>(token, 'GET', buildListQuery(filter), undefined, signal).then((r) => r.items),

  get: (token: string, id: string, signal?: AbortSignal) =>
    call<WorkRequest>(token, 'GET', one(id), undefined, signal),

  create: (token: string, input: CreateWorkRequestInput, signal?: AbortSignal) =>
    call<WorkRequest>(token, 'POST', base, input, signal),

  verify: (token: string, id: string, version: number, note?: string) => {
    const trimmed = note?.trim()
    return call<WorkRequest>(
      token,
      'POST',
      `${one(id)}/verify`,
      trimmed ? { version, note: trimmed } : { version },
    )
  },

  reject: (token: string, id: string, version: number, reason: string) =>
    call<WorkRequest>(token, 'POST', `${one(id)}/reject`, { version, reason: reason.trim() }),

  requestPhotoUpload: (
    token: string,
    id: string,
    meta: { file_name: string; content_type: string; size: number },
    signal?: AbortSignal,
  ) => call<PhotoUploadTicket>(token, 'POST', `${one(id)}/photos`, meta, signal),

  completePhotoUpload: (token: string, id: string, photoId: string, signal?: AbortSignal) =>
    call<WorkRequestPhoto>(
      token,
      'POST',
      `${one(id)}/photos/${encodeURIComponent(photoId)}/complete`,
      undefined,
      signal,
    ),

  downloadPhoto: (token: string, id: string, photoId: string, signal?: AbortSignal) =>
    call<PhotoDownloadInfo>(
      token,
      'GET',
      `${one(id)}/photos/${encodeURIComponent(photoId)}/download`,
      undefined,
      signal,
    ),

  /** Requests a presigned upload URL, PUTs the file bytes directly to storage, then marks the photo ready. */
  uploadPhoto: async (
    token: string,
    id: string,
    file: File,
    signal?: AbortSignal,
  ): Promise<WorkRequestPhoto> => {
    const contentType = resolvePhotoContentType(file)
    const ticket = await workRequestApi.requestPhotoUpload(
      token,
      id,
      {
        file_name: file.name,
        content_type: contentType,
        size: file.size,
      },
      signal,
    )
    const put = await fetch(ticket.upload.url, {
      method: ticket.upload.method,
      headers: ticket.upload.headers,
      body: file,
      signal,
    })
    if (!put.ok) {
      throw new ApiError(put.status, 'upload_failed')
    }
    return workRequestApi.completePhotoUpload(token, id, ticket.photo.id, signal)
  },
}

const urgencyLabels: Record<WorkRequestUrgency, { id: string; en: string }> = {
  LOW: { id: 'Rendah', en: 'Low' },
  MEDIUM: { id: 'Sedang', en: 'Medium' },
  HIGH: { id: 'Tinggi', en: 'High' },
  CRITICAL: { id: 'Kritis', en: 'Critical' },
}

export function formatUrgency(urgency: WorkRequestUrgency, locale: Locale = 'id'): string {
  const entry = urgencyLabels[urgency]
  return entry ? entry[locale] : urgency
}

const statusLabels: Record<WorkRequestStatus, { id: string; en: string }> = {
  OPEN: { id: 'Menunggu verifikasi', en: 'Pending verification' },
  VERIFIED: { id: 'Terverifikasi (Siap WO)', en: 'Verified (Ready for WO)' },
  REJECTED: { id: 'Ditolak', en: 'Rejected' },
}

export function formatWorkRequestStatus(status: WorkRequestStatus, locale: Locale = 'id'): string {
  const entry = statusLabels[status]
  return entry ? entry[locale] : status
}

export function workRequestFieldMessage(
  field: string,
  code: string | undefined,
  locale: Locale = 'id',
): string | undefined {
  if (!code) return undefined
  const en = locale === 'en'

  if (field === 'content_type' || (field === 'file_name' && code === 'extension_mismatch')) {
    return en
      ? 'Unsupported photo format. Use JPG, PNG, or WebP.'
      : 'Format foto tidak didukung. Gunakan JPG, PNG, atau WebP.'
  }

  if (field === 'file_name') {
    if (code === 'invalid_characters') {
      return en
        ? 'File name contains disallowed characters.'
        : 'Nama file mengandung karakter yang tidak diizinkan.'
    }
    if (code === 'too_long') {
      return en ? 'File name is too long.' : 'Nama file terlalu panjang.'
    }
    return en ? 'Invalid file name.' : 'Nama file tidak valid.'
  }

  if (field === 'size' || field === 'size_bytes') {
    if (code === 'too_large') {
      return en
        ? 'Photo is too large (maximum 10 MB).'
        : 'Ukuran foto terlalu besar (maksimal 10 MB).'
    }
    return en
      ? 'Photo file is empty or has an invalid size.'
      : 'File foto kosong atau ukurannya tidak valid.'
  }

  if (field === 'asset_id') {
    if (code === 'required') {
      return en ? 'Select the damaged asset.' : 'Pilih aset yang mengalami kerusakan.'
    }
    return en
      ? 'Selected asset is invalid or unavailable.'
      : 'Aset yang dipilih tidak valid atau tidak tersedia.'
  }

  if (field === 'title') {
    if (code === 'invalid_characters') {
      return en
        ? 'Damage summary contains disallowed characters.'
        : 'Ringkasan kerusakan mengandung karakter yang tidak diizinkan.'
    }
    if (code === 'too_long') {
      return en
        ? 'Damage summary must be at most 200 characters.'
        : 'Ringkasan kerusakan maksimal 200 karakter.'
    }
    if (code === 'required') {
      return en ? 'Damage summary is required.' : 'Ringkasan kerusakan wajib diisi.'
    }
    return en ? 'Damage summary is invalid.' : 'Ringkasan kerusakan tidak valid.'
  }

  if (field === 'description') {
    if (code === 'invalid_characters') {
      return en
        ? 'Additional details contain disallowed characters.'
        : 'Keterangan tambahan mengandung karakter yang tidak diizinkan.'
    }
    if (code === 'too_long') {
      return en
        ? 'Additional details must be at most 4,000 characters.'
        : 'Keterangan tambahan maksimal 4.000 karakter.'
    }
    return en ? 'Additional details are invalid.' : 'Keterangan tambahan tidak valid.'
  }

  if (field === 'urgency') {
    return en
      ? 'Selected urgency level is invalid.'
      : 'Tingkat urgensi yang dipilih tidak valid.'
  }

  if (field === 'note' || field === 'verification_note') {
    if (code === 'invalid_characters') {
      return en
        ? 'Verification note contains disallowed characters.'
        : 'Catatan verifikasi mengandung karakter yang tidak diizinkan.'
    }
    if (code === 'too_long') {
      return en
        ? 'Verification note must be at most 1,000 characters.'
        : 'Catatan verifikasi maksimal 1.000 karakter.'
    }
    return en ? 'Verification note is invalid.' : 'Catatan verifikasi tidak valid.'
  }

  if (field === 'reason' || field === 'rejection_reason') {
    if (code === 'invalid_characters') {
      return en
        ? 'Rejection reason contains disallowed characters.'
        : 'Alasan penolakan mengandung karakter yang tidak diizinkan.'
    }
    if (code === 'too_long') {
      return en
        ? 'Rejection reason must be at most 1,000 characters.'
        : 'Alasan penolakan maksimal 1.000 karakter.'
    }
    if (code === 'required') {
      return en ? 'Rejection reason is required.' : 'Alasan penolakan wajib diisi.'
    }
    return en ? 'Rejection reason is invalid.' : 'Alasan penolakan tidak valid.'
  }

  if (code === 'invalid_characters') {
    return en
      ? 'Contains disallowed characters.'
      : 'Mengandung karakter yang tidak diizinkan.'
  }

  return undefined
}

export function workRequestErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (err.code === 'version_conflict' || err.code === 'already_decided') {
      return locale === 'en'
        ? 'This damage report was already updated by someone else. The latest data has been loaded.'
        : 'Laporan kerusakan ini sudah diperbarui oleh orang lain. Data terbaru telah dimuat.'
    }
    if (err.code === 'too_many_photos') {
      return locale === 'en'
        ? 'Maximum 5 photos per damage report.'
        : 'Maksimal 5 foto per laporan kerusakan.'
    }
    if (err.code === 'upload_failed') {
      return locale === 'en'
        ? 'Storage rejected this photo upload.'
        : 'Penyimpanan menolak unggahan foto ini.'
    }
    if (err.code === 'asset_written_off') {
      return locale === 'en'
        ? 'Cannot report damage for a disposed asset.'
        : 'Tidak dapat melaporkan kerusakan untuk aset yang sudah dihapuskan.'
    }
    if (err.code === 'validation_failed') {
      const orderedFields = [
        'content_type',
        'file_name',
        'size',
        'size_bytes',
        'asset_id',
        'title',
        'description',
        'urgency',
        'note',
        'verification_note',
        'reason',
        'rejection_reason',
      ]
      for (const field of orderedFields) {
        const msg = workRequestFieldMessage(field, err.fields[field], locale)
        if (msg) return msg
      }
      for (const [field, code] of Object.entries(err.fields)) {
        const msg = workRequestFieldMessage(field, code, locale)
        if (msg) return msg
      }
    }
  }
  return errorMessage(err, locale)
}
