import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Check, Download, FileSpreadsheet, FileUp, Search } from 'lucide-react'

import { StatusPill, type StatusTone } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
import { inputClass } from '@/org/form'

import {
  importApi,
  importErrorMessage,
  kindLabels,
  kindPermission,
  saveBlob,
  statusLabels,
  type ImportJob,
  type ImportKind,
  type ImportRow,
  type ImportStatus,
  type MyPermissions,
} from './api'

const KINDS: ImportKind[] = ['ASSET', 'LOCATION', 'EMPLOYEE', 'VENDOR']
const POLL_MS = 1500

const isAbort = (err: unknown) => err instanceof DOMException && err.name === 'AbortError'
const working = (j: ImportJob | null) => j?.status === 'VALIDATING' || j?.status === 'APPLYING'

function mayImport(kind: ImportKind, p: MyPermissions | null): boolean {
  if (!p) return false
  const need = kindPermission[kind]
  return (need.tenantWide ? p.tenant_wide : p.permissions).includes(need.code)
}

function statusTone(status: ImportStatus): StatusTone {
  switch (status) {
    case 'APPLIED':
      return 'success'
    case 'FAILED':
      return 'danger'
    case 'VALIDATED':
      return 'info'
    default:
      return 'warning'
  }
}

type StepState = 'done' | 'current' | 'todo'

function computeSteps(job: ImportJob | null, hasFile: boolean): { n: number; label: string; state: StepState }[] {
  const labels = ['Unggah', 'Pemetaan', 'Validasi', 'Impor']
  if (!job) {
    return labels.map((label, i) => ({
      n: i + 1,
      label,
      state: i === 0 ? (hasFile ? 'done' : 'current') : i === 1 && hasFile ? 'current' : 'todo',
    }))
  }
  switch (job.status) {
    case 'UPLOADING':
      return [
        { n: 1, label: labels[0], state: 'done' },
        { n: 2, label: labels[1], state: 'current' },
        { n: 3, label: labels[2], state: 'todo' },
        { n: 4, label: labels[3], state: 'todo' },
      ]
    case 'VALIDATING':
    case 'VALIDATED':
    case 'FAILED':
      return [
        { n: 1, label: labels[0], state: 'done' },
        { n: 2, label: labels[1], state: 'done' },
        { n: 3, label: labels[2], state: 'current' },
        { n: 4, label: labels[3], state: 'todo' },
      ]
    case 'APPLYING':
      return [
        { n: 1, label: labels[0], state: 'done' },
        { n: 2, label: labels[1], state: 'done' },
        { n: 3, label: labels[2], state: 'done' },
        { n: 4, label: labels[3], state: 'current' },
      ]
    case 'APPLIED':
      return labels.map((label, i) => ({ n: i + 1, label, state: 'done' }))
  }
}

interface Props {
  token: string
  /** How often a running job is looked at again. */
  pollMs?: number
}

/**
 * Impor data: pick a kind, download its template, upload the file, look at
 * the rows that would fail, apply, and download the result per row. Stock is
 * shown but cannot be picked until its module exists.
 */
export function ImportsPage({ token, pollMs = POLL_MS }: Props) {
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [perms, setPerms] = useState<MyPermissions | null>(null)
  const [kind, setKind] = useState<ImportKind | ''>('')
  const [file, setFile] = useState<File | null>(null)
  const [job, setJob] = useState<ImportJob | null>(null)
  // The error rows belong to one verdict (job and status); a new verdict
  // shows none until its own rows arrive.
  const [rowsOf, setRowsOf] = useState<{ key: string; items: ImportRow[]; next: number | null } | null>(null)
  const [rowQuery, setRowQuery] = useState('')
  const [skip, setSkip] = useState(false)
  const [recent, setRecent] = useState<ImportJob[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const ids = { kind: useId(), file: useId(), rowSearch: useId() }

  const refreshRecent = useCallback(
    (signal?: AbortSignal) => {
      importApi
        .recent(getToken(), signal)
        .then(setRecent)
        .catch((err: unknown) => {
          if (!isAbort(err)) setError(importErrorMessage(err))
        })
    },
    [getToken],
  )

  useEffect(() => {
    const ctrl = new AbortController()
    importApi
      .myPermissions(getToken(), ctrl.signal)
      .then(setPerms)
      .catch((err: unknown) => {
        if (!isAbort(err)) setError(importErrorMessage(err))
      })
    refreshRecent(ctrl.signal)
    return () => ctrl.abort()
  }, [getToken, refreshRecent])

  // A running job is looked at again until it is done.
  const jobId = job?.id
  const running = working(job)
  useEffect(() => {
    if (!jobId || !running) return
    const ctrl = new AbortController()
    const timer = setTimeout(() => {
      importApi
        .get(getToken(), jobId, ctrl.signal)
        .then(setJob)
        .catch((err: unknown) => {
          if (!isAbort(err)) setError(importErrorMessage(err))
        })
    }, pollMs)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [jobId, running, job?.status, job?.valid_rows, getToken, pollMs])

  // The rows to fix, from the start, whenever a job shows its verdict.
  const verdict = job && !working(job) && job.status !== 'UPLOADING' ? `${job.id}:${job.status}` : null
  const errorCount = job?.error_rows ?? 0
  useEffect(() => {
    if (!verdict || !jobId || errorCount === 0) return
    const ctrl = new AbortController()
    importApi
      .rows(getToken(), jobId, 'ERROR', null, ctrl.signal)
      .then((p) => setRowsOf({ key: verdict, items: p.items, next: p.next_cursor }))
      .catch((err: unknown) => {
        if (!isAbort(err)) setError(importErrorMessage(err))
      })
    return () => ctrl.abort()
  }, [verdict, jobId, errorCount, getToken])

  useEffect(() => {
    if (job?.status === 'APPLIED' || job?.status === 'FAILED') refreshRecent()
  }, [job?.status, refreshRecent])

  const run = async (task: () => Promise<void>) => {
    setBusy(true)
    setError(null)
    try {
      await task()
    } catch (err) {
      setError(importErrorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const upload = () => {
    if (!kind || !file) return
    void run(async () => {
      const created = await importApi.upload(getToken(), kind, file)
      setSkip(false)
      setRowQuery('')
      setJob(await importApi.validate(getToken(), created.id))
      setFile(null)
      if (input.current) input.current.value = ''
    })
  }

  const apply = () => {
    if (!job) return
    void run(async () => setJob(await importApi.apply(getToken(), job.id, skip)))
  }

  const errorRows = useMemo(() => (verdict && rowsOf?.key === verdict ? rowsOf.items : []), [verdict, rowsOf])
  const nextRow = verdict && rowsOf?.key === verdict ? rowsOf.next : null

  const flatErrorRows = useMemo(() => {
    const q = rowQuery.trim().toLowerCase()
    const all = errorRows.flatMap((r) => r.errors.map((e, i) => ({ key: `${r.row}-${i}`, row: r.row, column: e.column, message: e.message })))
    if (!q) return all
    return all.filter((r) => String(r.row).includes(q) || r.column.toLowerCase().includes(q) || r.message.toLowerCase().includes(q))
  }, [errorRows, rowQuery])

  const moreRows = () => {
    if (!job || !verdict || nextRow === null) return
    void run(async () => {
      const p = await importApi.rows(getToken(), job.id, 'ERROR', nextRow)
      setRowsOf((cur) => (cur?.key === verdict ? { key: verdict, items: [...cur.items, ...p.items], next: p.next_cursor } : cur))
    })
  }

  const open = (id: string) =>
    void run(async () => {
      setSkip(false)
      setRowQuery('')
      setJob(await importApi.get(getToken(), id))
    })

  const template = () => {
    if (!kind) return
    void run(async () => saveBlob(await importApi.template(getToken(), kind), `template-${kind}.csv`))
  }

  const result = () => {
    if (!job) return
    void run(async () => saveBlob(await importApi.result(getToken(), job.id), `hasil-impor-${job.kind}.csv`))
  }

  const canApply = job?.status === 'VALIDATED' && job.valid_rows > 0 && (job.error_rows === 0 || skip)
  const steps = computeSteps(job, Boolean(file))

  return (
    <div className="space-y-4">
      <section aria-label="Tahapan impor" className="rounded-[18px] border border-border bg-surface px-5 py-4">
        <ol className="flex flex-wrap items-center gap-3">
          {steps.map((s, idx) => (
            <li key={s.n} aria-current={s.state === 'current' ? 'step' : undefined} className="flex items-center gap-2.5">
              <span
                className={
                  s.state === 'done'
                    ? 'flex size-6 items-center justify-center rounded-full bg-tone-success-bg font-mono text-[11px] font-semibold text-tone-success-fg'
                    : s.state === 'current'
                      ? 'flex size-6 items-center justify-center rounded-full bg-primary font-mono text-[11px] font-semibold text-primary-foreground'
                      : 'flex size-6 items-center justify-center rounded-full bg-soft-surface font-mono text-[11px] font-semibold text-ink-muted'
                }
              >
                {s.state === 'done' ? <Check className="size-3.5" aria-hidden="true" /> : s.n}
              </span>
              <span
                className={
                  s.state === 'todo' ? 'text-xs font-semibold text-ink-muted' : 'text-xs font-bold text-ink'
                }
              >
                {s.label}
                {s.state === 'done' && <span className="sr-only"> (selesai)</span>}
              </span>
              {idx < steps.length - 1 && <span aria-hidden="true" className="hidden h-px w-6 bg-border sm:inline-block" />}
            </li>
          ))}
        </ol>
      </section>

      <section className="rounded-[18px] border border-border bg-surface p-5 space-y-4">
        <div className="space-y-1">
          <h2 className="text-lg font-bold text-ink">Impor dari Excel / CSV</h2>
          <p className="text-[13px] text-ink-secondary">
            Unduh template, isi, lalu unggah. File diperiksa dulu; tidak ada data yang dibuat sebelum Anda menekan Terapkan. Maksimal 5 MB dan 2000
            baris.
          </p>
        </div>

        <div className="grid gap-4 md:grid-cols-2">
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[13rem] flex-1 space-y-1.5">
              <label htmlFor={ids.kind} className="block text-[13px] font-semibold text-ink">
                Jenis data
              </label>
              <select
                id={ids.kind}
                value={kind}
                onChange={(e) => setKind(e.target.value as ImportKind | '')}
                className={inputClass}
              >
                <option value="">Pilih jenis data</option>
                {KINDS.map((k) => (
                  <option key={k} value={k} disabled={!mayImport(k, perms)}>
                    {kindLabels[k]}
                    {mayImport(k, perms) ? '' : ' (tanpa izin)'}
                  </option>
                ))}
                <option value="STOCK" disabled>
                  Stok (menunggu modul stok)
                </option>
              </select>
            </div>
            <Button type="button" variant="outline" disabled={!kind || busy} onClick={template}>
              <Download aria-hidden="true" /> Unduh template
            </Button>
          </div>

          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[13rem] flex-1 space-y-1.5">
              <label htmlFor={ids.file} className="block text-[13px] font-semibold text-ink">
                File impor (.csv atau .xlsx)
              </label>
              <input
                id={ids.file}
                ref={input}
                type="file"
                accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
                onChange={(e) => setFile(e.target.files?.[0] ?? null)}
                className="block h-[42px] w-full rounded-[11px] border border-border bg-canvas/50 px-3 py-2 text-xs text-ink outline-none file:mr-3 file:rounded-[8px] file:border-0 file:bg-cobalt-tint file:px-2.5 file:py-1 file:text-xs file:font-semibold file:text-primary focus-visible:ring-[3px] focus-visible:ring-ring/50"
              />
            </div>
            <Button type="button" disabled={!kind || !file || busy} onClick={upload}>
              <FileUp aria-hidden="true" /> {busy ? 'Memproses…' : 'Unggah dan periksa'}
            </Button>
          </div>
        </div>

        {error && (
          <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
            {error}
          </p>
        )}
      </section>

      {job && (
        <section aria-label="Hasil pemeriksaan" className="rounded-[18px] border border-border bg-surface p-5 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-3">
              <div
                aria-hidden="true"
                className={
                  job.status === 'FAILED'
                    ? 'flex size-11 shrink-0 items-center justify-center rounded-[12px] bg-tone-danger-bg text-tone-danger-fg'
                    : 'flex size-11 shrink-0 items-center justify-center rounded-[12px] bg-tone-success-bg text-tone-success-fg'
                }
              >
                <FileSpreadsheet className="size-5" />
              </div>
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 className="truncate font-mono text-sm font-bold text-ink">
                    {kindLabels[job.kind]} · {job.file_name}
                  </h2>
                  <StatusPill tone={statusTone(job.status)}>{statusLabels[job.status]}</StatusPill>
                </div>
                <p className="text-xs text-ink-secondary">
                  {job.total_rows > 0 ? `${job.total_rows} baris diperiksa` : 'Memproses berkas impor'}
                </p>
              </div>
            </div>

            {(job.status === 'VALIDATED' || job.status === 'APPLIED') && job.total_rows > 0 && (
              <Button type="button" variant="outline" size="sm" disabled={busy} onClick={result}>
                <Download aria-hidden="true" /> Unduh hasil per baris
              </Button>
            )}
          </div>

          {working(job) && (
            <p role="status" className="rounded-[12px] bg-canvas px-3.5 py-2.5 text-[13px] font-medium text-ink-secondary">
              {job.status === 'VALIDATING' ? 'Memeriksa file…' : 'Menerapkan baris…'}
            </p>
          )}
          {job.status === 'FAILED' && (
            <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3.5 py-2.5 text-[13px] font-medium text-tone-danger-fg">
              {job.failure_message ?? 'Impor gagal.'}
            </p>
          )}
          {(job.status === 'VALIDATED' || job.status === 'APPLIED') && (
            <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <div className="rounded-[12px] bg-canvas px-3.5 py-3">
                <dt className="text-[11px] font-semibold text-ink-muted">Baris di file</dt>
                <dd className="mt-0.5 font-mono text-xl font-bold text-ink">{job.total_rows}</dd>
              </div>
              <div className="rounded-[12px] bg-tone-success-bg/70 px-3.5 py-3">
                <dt className="text-[11px] font-semibold text-tone-success-fg">Benar</dt>
                <dd className="mt-0.5 font-mono text-xl font-bold text-tone-success-fg">{job.valid_rows}</dd>
              </div>
              <div className="rounded-[12px] bg-tone-danger-bg/70 px-3.5 py-3">
                <dt className="text-[11px] font-semibold text-tone-danger-fg">Salah</dt>
                <dd className="mt-0.5 font-mono text-xl font-bold text-tone-danger-fg">{job.error_rows}</dd>
              </div>
              <div className="rounded-[12px] bg-cobalt-tint/70 px-3.5 py-3">
                <dt className="text-[11px] font-semibold text-primary">Sudah dibuat</dt>
                <dd className="mt-0.5 font-mono text-xl font-bold text-primary">{job.applied_rows}</dd>
              </div>
            </dl>
          )}

          {errorRows.length > 0 && (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <h3 className="text-[14px] font-bold text-ink">Baris yang salah</h3>
                  <p className="text-xs text-ink-muted">
                    Nomor baris sama dengan nomor baris di Excel. Isi sel tidak ditampilkan di sini.
                  </p>
                </div>
                <div className="relative w-full sm:w-64">
                  <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-ink-muted" aria-hidden="true" />
                  <input
                    id={ids.rowSearch}
                    type="search"
                    aria-label="Filter baris galat"
                    placeholder="Filter nomor, kolom, galat…"
                    className={`${inputClass} h-9 pl-9 text-xs`}
                    value={rowQuery}
                    onChange={(e) => setRowQuery(e.target.value)}
                  />
                </div>
              </div>

              <div className="overflow-x-auto rounded-[14px] border border-border">
                <table className="w-full text-[13px]">
                  <caption className="sr-only">Baris yang salah</caption>
                  <thead className="border-b border-border bg-canvas text-left text-[11px] font-bold uppercase tracking-[0.04em] text-ink-secondary">
                    <tr>
                      <th scope="col" className="h-[40px] w-20 px-4 font-bold">
                        Baris
                      </th>
                      <th scope="col" className="h-[40px] w-44 px-4 font-bold">
                        Kolom
                      </th>
                      <th scope="col" className="h-[40px] w-28 px-4 font-bold">
                        Validasi
                      </th>
                      <th scope="col" className="h-[40px] px-4 font-bold">
                        Masalah
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {flatErrorRows.length === 0 ? (
                      <tr>
                        <td colSpan={4} className="px-4 py-4 text-center text-[13px] text-ink-secondary">
                          Tidak ada baris galat yang cocok dengan filter.
                        </td>
                      </tr>
                    ) : (
                      flatErrorRows.map((r) => (
                        <tr key={r.key} className="h-[48px] border-t border-border bg-tone-danger-bg first:border-t-0">
                          <td className="px-4 py-2 font-mono text-xs font-semibold text-ink-secondary">{r.row}</td>
                          <td className="px-4 py-2 font-mono text-xs font-semibold text-ink">{r.column || '—'}</td>
                          <td className="px-4 py-2">
                            <StatusPill tone="danger">GALAT</StatusPill>
                          </td>
                          <td className="px-4 py-2 font-semibold text-tone-danger-fg">{r.message}</td>
                        </tr>
                      ))
                    )}
                  </tbody>
                </table>
              </div>
              {nextRow !== null && (
                <Button type="button" size="sm" variant="outline" disabled={busy} onClick={moreRows}>
                  Tampilkan lagi
                </Button>
              )}
            </div>
          )}

          {job.status === 'VALIDATED' && (
            <div className="space-y-3 rounded-[14px] border border-border bg-canvas/60 p-4">
              {job.error_rows > 0 && (
                <label className="flex items-center gap-2.5 text-[13px] font-medium text-ink">
                  <input
                    type="checkbox"
                    className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
                    checked={skip}
                    onChange={(e) => setSkip(e.target.checked)}
                  />
                  Lewati {job.error_rows} baris yang salah, terapkan sisanya
                </label>
              )}
              {job.valid_rows === 0 && (
                <p className="text-[13px] font-medium text-destructive">
                  Tidak ada baris yang benar. Perbaiki file lalu unggah ulang.
                </p>
              )}
              <Button type="button" disabled={!canApply || busy} onClick={apply}>
                Terapkan {job.valid_rows} baris
              </Button>
            </div>
          )}
        </section>
      )}

      {recent.length > 0 && (
        <section aria-label="Impor terakhir" className="rounded-[18px] border border-border bg-surface p-5 space-y-3">
          <h2 className="text-[15px] font-bold text-ink">Impor terakhir</h2>
          <ul className="divide-y divide-border rounded-[14px] border border-border bg-surface">
            {recent.map((r) => (
              <li key={r.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 text-[13px]">
                <span className="min-w-0 space-y-0.5">
                  <span className="flex flex-wrap items-center gap-2">
                    <span className="truncate font-mono text-xs font-semibold text-ink">
                      {kindLabels[r.kind]} · {r.file_name}
                    </span>
                    <StatusPill tone={statusTone(r.status)}>{statusLabels[r.status]}</StatusPill>
                  </span>
                  <span className="block text-xs text-ink-muted">
                    {new Date(r.created_at).toLocaleString('id-ID')}
                  </span>
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  aria-label={`Buka impor ${r.file_name}`}
                  onClick={() => open(r.id)}
                >
                  Buka
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}
