import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'
import type { WorkOrderPriority, WorkOrderType } from '@/workorders/api'

export interface JobTemplateTask {
  id: string
  seq: number
  title: string
  description: string
}

export interface JobTemplatePart {
  id: string
  part_name: string
  part_code: string
  planned_qty: string
  unit: string
  unit_cost: string
  notes: string
}

export interface JobTemplateTool {
  id: string
  tool_name: string
  planned_qty: number
  notes: string
}

export interface JobTemplateSummary {
  id: string
  code: string
  name: string
  description: string
  category_id: string | null
  category_code?: string | null
  category_name?: string | null
  wo_type: WorkOrderType
  default_priority: WorkOrderPriority
  estimated_duration_minutes: number | null
  is_active: boolean
  version: number
  created_by: string
  created_by_name?: string | null
  task_count: number
  part_count: number
  tool_count: number
  created_at: string
  updated_at: string
}

export interface JobTemplateDetail extends JobTemplateSummary {
  tasks: JobTemplateTask[]
  parts: JobTemplatePart[]
  tools: JobTemplateTool[]
}

export interface JobTemplateListResponse {
  items: JobTemplateSummary[]
  total: number
}

export interface JobTemplateListFilter {
  search?: string
  category_id?: string
  wo_type?: WorkOrderType | ''
  active_only?: boolean
  limit?: number
  offset?: number
}

export interface JobTemplateTaskInput {
  seq?: number
  title: string
  description?: string
}

export interface JobTemplatePartInput {
  part_name: string
  part_code?: string
  planned_qty: string
  unit?: string
  unit_cost?: string
  notes?: string
}

export interface JobTemplateToolInput {
  tool_name: string
  planned_qty?: number
  notes?: string
}

export interface CreateJobTemplateInput {
  code: string
  name: string
  description?: string
  category_id?: string | null
  wo_type?: WorkOrderType
  default_priority?: WorkOrderPriority
  estimated_duration_minutes?: number | null
  is_active?: boolean
  tasks: JobTemplateTaskInput[]
  parts: JobTemplatePartInput[]
  tools: JobTemplateToolInput[]
}

export interface UpdateJobTemplateInput extends CreateJobTemplateInput {
  version: number
}

export interface SetJobTemplateActiveInput {
  version: number
  is_active: boolean
}

const base = '/api/v1/job-templates'
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

function buildListQuery(filter: JobTemplateListFilter): string {
  const params = new URLSearchParams()
  if (filter.search && filter.search.trim()) params.set('search', filter.search.trim())
  if (filter.category_id) params.set('category_id', filter.category_id)
  if (filter.wo_type) params.set('wo_type', filter.wo_type)
  if (filter.active_only !== undefined) params.set('active_only', filter.active_only ? 'true' : 'false')
  if (filter.limit && filter.limit > 0) params.set('limit', String(filter.limit))
  if (filter.offset && filter.offset > 0) params.set('offset', String(filter.offset))
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

export function listJobTemplates(
  token: string,
  filter: JobTemplateListFilter = {},
  signal?: AbortSignal,
): Promise<JobTemplateListResponse> {
  return call<JobTemplateListResponse>(token, 'GET', buildListQuery(filter), undefined, signal)
}

export function getJobTemplate(
  token: string,
  id: string,
  signal?: AbortSignal,
): Promise<JobTemplateDetail> {
  return call<JobTemplateDetail>(token, 'GET', one(id), undefined, signal)
}

export function createJobTemplate(
  token: string,
  input: CreateJobTemplateInput,
  signal?: AbortSignal,
): Promise<JobTemplateDetail> {
  return call<JobTemplateDetail>(token, 'POST', base, input, signal)
}

export function updateJobTemplate(
  token: string,
  id: string,
  input: UpdateJobTemplateInput,
  signal?: AbortSignal,
): Promise<JobTemplateDetail> {
  return call<JobTemplateDetail>(token, 'PATCH', one(id), input, signal)
}

export function setJobTemplateActive(
  token: string,
  id: string,
  input: SetJobTemplateActiveInput,
  signal?: AbortSignal,
): Promise<JobTemplateDetail> {
  return call<JobTemplateDetail>(token, 'POST', `${one(id)}/active`, input, signal)
}

export const jobTemplateApi = {
  list: listJobTemplates,
  get: getJobTemplate,
  create: createJobTemplate,
  update: updateJobTemplate,
  setActive: setJobTemplateActive,
}

export interface ParsedJobTemplateItemField {
  section: 'tasks' | 'parts' | 'tools'
  index: number | null
  subField: string | null
}

export function parseJobTemplateItemField(field: string): ParsedJobTemplateItemField | null {
  if (field === 'tasks' || field === 'parts' || field === 'tools') {
    return { section: field, index: null, subField: null }
  }
  const match = /^(tasks|parts|tools)(?:\[(\d+)\](?:\.(.+))?|\.(\d+)\.(.+)|\.(.+))$/.exec(field)
  if (!match) return null
  const section = match[1] as 'tasks' | 'parts' | 'tools'
  if (match[2] !== undefined) {
    return { section, index: Number(match[2]), subField: match[3] ?? null }
  }
  if (match[4] !== undefined) {
    return { section, index: Number(match[4]), subField: match[5] ?? null }
  }
  return { section, index: null, subField: match[6] ?? null }
}

export function jobTemplateFieldMessage(
  field: string,
  code: string | undefined,
  locale: Locale = 'id',
): string | undefined {
  if (!code) return undefined
  const en = locale === 'en'

  if (field === 'code') {
    if (code === 'required') return en ? 'Template code is required.' : 'Kode template wajib diisi.'
    if (code === 'too_long') return en ? 'Template code is too long.' : 'Kode template terlalu panjang.'
    if (code === 'duplicate' || code === 'duplicate_code') {
      return en ? 'This template code is already in use.' : 'Kode template sudah digunakan.'
    }
    return en ? 'Invalid template code.' : 'Kode template tidak valid.'
  }
  if (field === 'name') {
    if (code === 'required') return en ? 'Template name is required.' : 'Nama template wajib diisi.'
    if (code === 'too_long') return en ? 'Template name must be at most 200 characters.' : 'Nama template maksimal 200 karakter.'
    return en ? 'Invalid template name.' : 'Nama template tidak valid.'
  }
  if (field === 'category_id') {
    if (code === 'not_found' || code === 'category_not_found') {
      return en ? 'Selected asset category was not found.' : 'Kategori aset yang dipilih tidak ditemukan.'
    }
    if (code === 'inactive' || code === 'category_inactive') {
      return en ? 'Selected asset category is inactive.' : 'Kategori aset yang dipilih sudah tidak aktif.'
    }
    return en ? 'Selected asset category is invalid.' : 'Kategori aset yang dipilih tidak valid.'
  }
  if (field === 'wo_type') {
    return en ? 'Invalid Work Order type.' : 'Jenis Work Order tidak valid.'
  }
  if (field === 'default_priority') {
    return en ? 'Invalid default priority.' : 'Prioritas default tidak valid.'
  }
  if (field === 'estimated_duration_minutes') {
    if (code === 'out_of_range') {
      return en
        ? 'Estimated duration must be between 1 and 525,600 minutes.'
        : 'Estimasi durasi harus antara 1 sampai 525.600 menit.'
    }
    return en
      ? 'Estimated duration must be a whole number between 1 and 525,600 minutes.'
      : 'Estimasi durasi harus berupa bilangan bulat antara 1 sampai 525.600 menit.'
  }
  if (field === 'description') {
    if (code === 'too_long') return en ? 'Description is too long.' : 'Deskripsi terlalu panjang.'
    return en ? 'Invalid description.' : 'Deskripsi tidak valid.'
  }
  const item = parseJobTemplateItemField(field)
  if (item) {
    if (item.section === 'tasks') {
      if (code === 'too_many') {
        return en ? 'Too many task checklist items.' : 'Jumlah item checklist tugas terlalu banyak.'
      }
      if (code === 'required') {
        return en ? 'Task title is required.' : 'Judul tugas wajib diisi.'
      }
      if (code === 'too_long') {
        return item.subField === 'description'
          ? en
            ? 'Task description is too long.'
            : 'Catatan langkah tugas terlalu panjang.'
          : en
            ? 'Task title is too long.'
            : 'Judul tugas terlalu panjang.'
      }
      return en ? 'Check the task checklist items.' : 'Periksa kembali item checklist tugas.'
    }
    if (item.section === 'parts') {
      if (code === 'too_many') {
        return en ? 'Too many spare part items.' : 'Jumlah item spare part terlalu banyak.'
      }
      if (item.subField === 'planned_qty') {
        return en
          ? 'Planned quantity must be greater than 0 (up to 3 decimal places).'
          : 'Jumlah part harus lebih dari 0 (maksimal 3 angka desimal).'
      }
      if (item.subField === 'unit_cost') {
        return en
          ? 'Unit cost must be 0 or greater (up to 2 decimal places).'
          : 'Harga satuan harus 0 atau lebih (maksimal 2 angka desimal).'
      }
      if (code === 'required') {
        return en ? 'Part name is required.' : 'Nama part wajib diisi.'
      }
      if (code === 'too_long') {
        return en ? 'Part field value is too long.' : 'Isian spare part terlalu panjang.'
      }
      if (code === 'out_of_range') {
        return en ? 'Part numeric value is out of range.' : 'Nilai angka pada spare part di luar batas.'
      }
      return en ? 'Check the estimated spare parts items.' : 'Periksa kembali item estimasi spare part.'
    }
    if (item.section === 'tools') {
      if (code === 'too_many') {
        return en ? 'Too many tool items.' : 'Jumlah item alat kerja terlalu banyak.'
      }
      if (item.subField === 'planned_qty' || code === 'out_of_range') {
        return en
          ? 'Tool quantity must be a whole number between 1 and 10,000.'
          : 'Jumlah alat harus berupa bilangan bulat antara 1 sampai 10.000.'
      }
      if (code === 'required') {
        return en ? 'Tool name is required.' : 'Nama alat wajib diisi.'
      }
      if (code === 'too_long') {
        return en ? 'Tool field value is too long.' : 'Isian alat kerja terlalu panjang.'
      }
      return en ? 'Check the estimated tools items.' : 'Periksa kembali item estimasi alat.'
    }
  }
  return undefined
}

export function jobTemplateErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    const en = locale === 'en'
    if (err.code === 'duplicate_code') {
      return en
        ? 'A job template with this code already exists.'
        : 'Template pekerjaan dengan kode tersebut sudah ada.'
    }
    if (err.code === 'version_conflict') {
      return en
        ? 'This job template was updated by someone else. Please review the latest data.'
        : 'Template pekerjaan ini baru saja diperbarui oleh pengguna lain. Silakan tinjau data terbaru.'
    }
    if (err.code === 'category_not_found') {
      return en
        ? 'The selected asset category could not be found.'
        : 'Kategori aset yang dipilih tidak ditemukan.'
    }
    if (err.code === 'category_inactive') {
      return en
        ? 'The selected asset category is inactive. Choose an active category.'
        : 'Kategori aset yang dipilih sudah tidak aktif. Pilih kategori yang aktif.'
    }
    if (err.code === 'not_found') {
      return en ? 'Job template not found.' : 'Template pekerjaan tidak ditemukan.'
    }
    if (err.code === 'busy') {
      return en
        ? 'The service is currently busy. Please try again shortly.'
        : 'Layanan sedang sibuk. Silakan coba lagi sebentar.'
    }
    if (err.code === 'validation_failed') {
      const ordered = [
        'code',
        'name',
        'category_id',
        'wo_type',
        'default_priority',
        'estimated_duration_minutes',
        'description',
      ]
      for (const f of ordered) {
        const msg = jobTemplateFieldMessage(f, err.fields[f], locale)
        if (msg) return msg
      }
      for (const [f, code] of Object.entries(err.fields)) {
        const msg = jobTemplateFieldMessage(f, code, locale)
        if (msg) return msg
      }
    }
  }
  return errorMessage(err, locale)
}
