import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import { Download, FileSpreadsheet, FileUp, UploadCloud } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { statusBadgeVariant, type StatusBadgeVariant } from '@/components/ui/status'
import { Stepper, type StepperStep } from '@/components/ui/stepper'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'

import {
  contentTypeOf,
  importApi,
  importErrorMessage,
  kindLabel,
  kindPermission,
  saveBlob,
  statusLabel,
  type ImportJob,
  type ImportKind,
  type ImportRow,
  type ImportStatus,
  type MyPermissions,
} from './api'

const KINDS: ImportKind[] = ['ASSET', 'LOCATION', 'EMPLOYEE', 'VENDOR']
const POLL_MS = 1500
const NONE = '__none__'
const MAX_IMPORT_BYTES = 5 * 1024 * 1024

function importBadgeVariant(status: ImportStatus): StatusBadgeVariant {
  switch (status) {
    case 'APPLIED':
      return statusBadgeVariant('SELESAI')
    case 'FAILED':
      return statusBadgeVariant('DITOLAK')
    case 'VALIDATED':
      return statusBadgeVariant('IN_USE')
    case 'UPLOADING':
    case 'VALIDATING':
    case 'APPLYING':
      return statusBadgeVariant('DALAM_PROSES')
  }
}

function currentImportStep(kind: ImportKind | '', job: ImportJob | null): number {
  if (job) {
    if (job.status === 'APPLYING' || job.status === 'APPLIED' || job.status === 'FAILED') return 3
    return 2
  }
  if (kind) return 1
  return 0
}

const isAbort = (err: unknown) => err instanceof DOMException && err.name === 'AbortError'
const working = (j: ImportJob | null) => j?.status === 'VALIDATING' || j?.status === 'APPLYING'

function mayImport(kind: ImportKind, p: MyPermissions | null): boolean {
  if (!p) return false
  const need = kindPermission[kind]
  return (need.tenantWide ? p.tenant_wide : p.permissions).includes(need.code)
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
  const { locale, t, l } = useT()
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
  const [skip, setSkip] = useState(false)
  const [recent, setRecent] = useState<ImportJob[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const [pollTick, setPollTick] = useState(0)
  const [fieldErrors, setFieldErrors] = useState<{ kind?: string; file?: string }>({})
  const [focusTick, setFocusTick] = useState(0)
  const { toast } = useToast()
  const formRef = useRef<HTMLFormElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const ids = { kind: useId(), kindErr: useId(), file: useId(), fileErr: useId(), skip: useId() }

  useEffect(() => {
    if (focusTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusTick])

  const importSteps = useMemo<readonly StepperStep[]>(
    () => [
      { id: 'entity', label: l('Pilih Entitas & Template', 'Select Entity & Template') },
      { id: 'upload', label: l('Unggah Berkas', 'Upload File') },
      { id: 'preview', label: l('Preview Validasi', 'Validation Preview') },
      { id: 'status', label: l('Status Job', 'Job Status') },
    ],
    [l],
  )

  const refreshRecent = useCallback(
    (signal?: AbortSignal) => {
      importApi
        .recent(getToken(), signal)
        .then(setRecent)
        .catch((err: unknown) => {
          if (!isAbort(err)) setError(err)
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
        if (!isAbort(err)) setError(err)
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
        .then((next) => {
          if (ctrl.signal.aborted) return
          setError(null)
          setJob(next)
          if (working(next)) setPollTick((n) => n + 1)
        })
        .catch((err: unknown) => {
          if (ctrl.signal.aborted) return
          if (!isAbort(err)) setError(err)
        })
    }, pollMs)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [jobId, running, pollTick, getToken, pollMs])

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
        if (!isAbort(err)) setError(err)
      })
    return () => ctrl.abort()
  }, [verdict, jobId, errorCount, getToken])

  useEffect(() => {
    if (job?.status === 'APPLIED' || job?.status === 'FAILED') refreshRecent()
  }, [job?.status, refreshRecent])

  const run = async (
    task: () => Promise<void>,
    opts: { successTitle?: string; successDescription?: string; failTitle: string },
  ) => {
    setBusy(true)
    setError(null)
    try {
      await task()
      if (opts.successTitle) {
        toast({ title: opts.successTitle, description: opts.successDescription, variant: 'success' })
      }
    } catch (err) {
      setError(err)
      toast({ title: opts.failTitle, description: importErrorMessage(err, locale), variant: 'danger' })
    } finally {
      setBusy(false)
    }
  }

  const upload = (e: FormEvent) => {
    e.preventDefault()
    const nextErrors: { kind?: string; file?: string } = {}
    if (!kind) {
      nextErrors.kind = l('Pilih jenis data terlebih dahulu.', 'Select a data type first.')
    }
    if (!file) {
      nextErrors.file = l('Pilih file impor (.csv atau .xlsx).', 'Select an import file (.csv or .xlsx).')
    } else if (!contentTypeOf(file)) {
      nextErrors.file = l('Pakai file .csv atau .xlsx.', 'Use a .csv or .xlsx file.')
    } else if (file.size === 0) {
      nextErrors.file = l('File kosong tidak bisa diunggah.', 'Empty files cannot be uploaded.')
    } else if (file.size > MAX_IMPORT_BYTES) {
      nextErrors.file = l('File terlalu besar (maksimal 5 MB).', 'File is too large (maximum 5 MB).')
    }
    if (nextErrors.kind || nextErrors.file) {
      setFieldErrors(nextErrors)
      setError(null)
      setFocusTick((n) => n + 1)
      toast({
        title: l('Gagal mengunggah berkas', 'Failed to upload file'),
        description: nextErrors.kind ?? nextErrors.file,
        variant: 'danger',
      })
      return
    }
    setFieldErrors({})
    if (!kind || !file) return
    const fileName = file.name
    void run(
      async () => {
        const created = await importApi.upload(getToken(), kind, file)
        setSkip(false)
        const validated = await importApi.validate(getToken(), created.id)
        setJob(validated)
        setFile(null)
        if (input.current) input.current.value = ''
        if (validated.status === 'FAILED') {
          toast({
            title: l('Validasi berkas gagal', 'File validation failed'),
            description: validated.failure_message ?? l('Impor gagal.', 'Import failed.'),
            variant: 'danger',
          })
        } else {
          toast({
            title:
              validated.status === 'VALIDATED'
                ? l('Berkas selesai diperiksa', 'File validated')
                : l('Berkas diunggah dan sedang diperiksa', 'File uploaded and validating'),
            description: fileName,
            variant: 'success',
          })
        }
      },
      { failTitle: l('Gagal mengunggah berkas', 'Failed to upload file') },
    )
  }

  const apply = () => {
    if (!job) return
    const currentJob = job
    void run(
      async () => {
        const applied = await importApi.apply(getToken(), currentJob.id, skip)
        setJob(applied)
        if (applied.status === 'FAILED') {
          toast({
            title: l('Gagal menerapkan impor', 'Failed to apply import'),
            description: applied.failure_message ?? l('Impor gagal.', 'Import failed.'),
            variant: 'danger',
          })
        } else {
          toast({
            title:
              applied.status === 'APPLIED'
                ? l('Impor berhasil diterapkan', 'Import applied')
                : l('Impor sedang diterapkan', 'Import is being applied'),
            description: currentJob.file_name,
            variant: 'success',
          })
        }
      },
      { failTitle: l('Gagal menerapkan impor', 'Failed to apply import') },
    )
  }

  const errorRows = verdict && rowsOf?.key === verdict ? rowsOf.items : []
  const nextRow = verdict && rowsOf?.key === verdict ? rowsOf.next : null

  const moreRows = () => {
    if (!job || !verdict || nextRow === null) return
    void run(
      async () => {
        const p = await importApi.rows(getToken(), job.id, 'ERROR', nextRow)
        setRowsOf((cur) => (cur?.key === verdict ? { key: verdict, items: [...cur.items, ...p.items], next: p.next_cursor } : cur))
      },
      { failTitle: l('Gagal memuat baris kesalahan', 'Failed to load error rows') },
    )
  }

  const open = (id: string) =>
    void run(
      async () => {
        setSkip(false)
        setJob(await importApi.get(getToken(), id))
      },
      { failTitle: l('Gagal membuka riwayat impor', 'Failed to open import history') },
    )

  const template = () => {
    if (!kind) return
    const fileName = `template-${kind}.csv`
    void run(
      async () => saveBlob(await importApi.template(getToken(), kind), fileName),
      {
        successTitle: l('Template berhasil diunduh', 'Template downloaded'),
        successDescription: fileName,
        failTitle: l('Gagal mengunduh template', 'Failed to download template'),
      },
    )
  }

  const result = () => {
    if (!job) return
    const fileName = `hasil-impor-${job.kind}.csv`
    void run(
      async () => saveBlob(await importApi.result(getToken(), job.id), fileName),
      {
        successTitle: l('Hasil impor berhasil diunduh', 'Import results downloaded'),
        successDescription: fileName,
        failTitle: l('Gagal mengunduh hasil impor', 'Failed to download import results'),
      },
    )
  }

  const canApply = job?.status === 'VALIDATED' && job.valid_rows > 0 && (job.error_rows === 0 || skip)
  const step = currentImportStep(kind, job)

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader className="space-y-3">
          <div>
            <CardTitle className="text-lg">{t('imports.title')}</CardTitle>
            <CardDescription>
              {l(
                'Unduh template, isi, lalu unggah. File diperiksa dulu; tidak ada data yang dibuat sebelum Anda menekan Terapkan. Maksimal 5 MB dan 2000 baris.',
                'Download a template, fill it out, then upload. Files are validated first; no records are created until you click Apply. Maximum 5 MB and 2,000 rows.',
              )}
            </CardDescription>
          </div>
          <Stepper steps={importSteps} currentStep={step} />
        </CardHeader>
        <Separator />
        <CardContent className="space-y-4 pt-4">
          <form ref={formRef} onSubmit={upload} noValidate className="space-y-4">
            <div className="flex flex-wrap items-end gap-3">
              <div className="space-y-1.5">
                <Label htmlFor={ids.kind}>
                  {t('imports.dataType')}
                  <FieldRequirement required />
                </Label>
                <Select
                  value={kind || NONE}
                  onValueChange={(v) => {
                    setKind(v === NONE ? '' : (v as ImportKind))
                    setFieldErrors((prev) => (prev.kind ? { ...prev, kind: undefined } : prev))
                    if (error) setError(null)
                  }}
                >
                  <SelectTrigger
                    id={ids.kind}
                    aria-required="true"
                    aria-invalid={Boolean(fieldErrors.kind)}
                    aria-describedby={fieldErrors.kind ? ids.kindErr : undefined}
                    className="min-w-[220px] bg-card"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>{t('imports.selectDataType')}</SelectItem>
                    {KINDS.map((k) => (
                      <SelectItem key={k} value={k} disabled={!mayImport(k, perms)}>
                        {kindLabel(k, locale)}
                        {mayImport(k, perms) ? '' : l(' (tanpa izin)', ' (no permission)')}
                      </SelectItem>
                    ))}
                    <SelectItem value="STOCK" disabled>
                      {l('Stok (menunggu modul stok)', 'Stock (awaiting stock module)')}
                    </SelectItem>
                  </SelectContent>
                </Select>
                {fieldErrors.kind && (
                  <p id={ids.kindErr} role="alert" className="text-xs font-medium text-destructive">
                    {fieldErrors.kind}
                  </p>
                )}
              </div>
              <Button type="button" variant="outline" size="sm" disabled={!kind || busy} onClick={template}>
                <Download aria-hidden="true" /> {t('imports.downloadTemplate')}
              </Button>
            </div>

            <div className="rounded-lg border border-dashed border-border bg-muted/30 p-4">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-start gap-3">
                  <div className="flex size-10 shrink-0 items-center justify-center rounded-md border border-border bg-card text-muted-foreground">
                    {file ? <FileSpreadsheet className="size-5 text-primary" aria-hidden="true" /> : <UploadCloud className="size-5" aria-hidden="true" />}
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={ids.file}>
                      {t('imports.fileLabel')}
                      <FieldRequirement required />
                    </Label>
                    <input
                      id={ids.file}
                      ref={input}
                      type="file"
                      accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
                      aria-required="true"
                      aria-invalid={Boolean(fieldErrors.file)}
                      aria-describedby={fieldErrors.file ? ids.fileErr : undefined}
                      onChange={(e) => {
                        setFile(e.target.files?.[0] ?? null)
                        setFieldErrors((prev) => (prev.file ? { ...prev, file: undefined } : prev))
                        if (error) setError(null)
                      }}
                      className="block text-sm text-muted-foreground file:mr-3 file:cursor-pointer file:rounded-md file:border file:border-border file:bg-card file:px-2.5 file:py-1 file:text-xs file:font-medium file:text-foreground hover:file:bg-muted"
                    />
                    {fieldErrors.file && (
                      <p id={ids.fileErr} role="alert" className="text-xs font-medium text-destructive">
                        {fieldErrors.file}
                      </p>
                    )}
                  </div>
                </div>
                <Button type="submit" size="sm" disabled={busy}>
                  <FileUp aria-hidden="true" /> {busy ? t('imports.processing') : t('imports.uploadAndValidate')}
                </Button>
              </div>
            </div>
          </form>

          {error !== null && (
            <div className="flex flex-wrap items-center gap-3">
              <p role="alert" className="text-sm text-destructive">
                {importErrorMessage(error, locale)}
              </p>
              {running && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setError(null)
                    setPollTick((n) => n + 1)
                  }}
                >
                  {t('common.retry')}
                </Button>
              )}
            </div>
          )}
        </CardContent>
      </Card>

      {job && (
        <Card aria-label={l('Hasil pemeriksaan', 'Validation results')}>
          <CardHeader>
            <CardTitle className="flex flex-wrap items-center justify-between gap-2 text-base">
              <span>
                {kindLabel(job.kind, locale)} · <span className="font-mono text-sm">{job.file_name}</span>
              </span>
              <Badge variant={importBadgeVariant(job.status)} dot>
                {statusLabel(job.status, locale)}
              </Badge>
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            {working(job) && (
              <p role="status" className="text-sm text-muted-foreground">
                {job.status === 'VALIDATING' ? l('Memeriksa file…', 'Validating file…') : l('Menerapkan baris…', 'Applying rows…')}
              </p>
            )}
            {job.status === 'FAILED' && (
              <p role="alert" className="text-sm text-destructive">
                {job.failure_message ?? l('Impor gagal.', 'Import failed.')}
              </p>
            )}
            {(job.status === 'VALIDATED' || job.status === 'APPLIED') && (
              <dl className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
                <div className="rounded-md border border-border bg-muted/30 p-3">
                  <dt className="text-xs text-muted-foreground">{l('Baris di file', 'Rows in file')}</dt>
                  <dd className="mt-0.5 font-mono text-lg font-semibold tabular-nums">{job.total_rows}</dd>
                </div>
                <div className="rounded-md border border-border bg-muted/30 p-3">
                  <dt className="text-xs text-muted-foreground">{l('Benar', 'Valid')}</dt>
                  <dd className="mt-0.5 font-mono text-lg font-semibold text-[var(--status-success-fg)] tabular-nums">{job.valid_rows}</dd>
                </div>
                <div className="rounded-md border border-border bg-muted/30 p-3">
                  <dt className="text-xs text-muted-foreground">{l('Salah', 'Errors')}</dt>
                  <dd className="mt-0.5 font-mono text-lg font-semibold text-[var(--status-danger-fg)] tabular-nums">{job.error_rows}</dd>
                </div>
                <div className="rounded-md border border-border bg-muted/30 p-3">
                  <dt className="text-xs text-muted-foreground">{l('Sudah dibuat', 'Applied')}</dt>
                  <dd className="mt-0.5 font-mono text-lg font-semibold tabular-nums">{job.applied_rows}</dd>
                </div>
              </dl>
            )}

            {errorRows.length > 0 && (
              <div className="space-y-2">
                <h3 className="text-sm font-semibold text-foreground">{l('Baris yang salah', 'Rows with errors')}</h3>
                <p className="text-xs text-muted-foreground">
                  {l(
                    'Nomor baris sama dengan nomor baris di Excel. Isi sel tidak ditampilkan di sini.',
                    'Row numbers match the row numbers in Excel. Cell contents are not displayed here.',
                  )}
                </p>
                <div className="rounded-lg border border-border">
                  <Table>
                    <TableHeader className="bg-muted/40">
                      <TableRow>
                        <TableHead className="px-3 text-xs font-semibold text-muted-foreground">{l('Baris', 'Row')}</TableHead>
                        <TableHead className="px-3 text-xs font-semibold text-muted-foreground">{l('Kolom', 'Column')}</TableHead>
                        <TableHead className="px-3 text-xs font-semibold text-muted-foreground">{l('Masalah', 'Issue')}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {errorRows.flatMap((r) =>
                        r.errors.map((e, i) => (
                          <TableRow key={`${r.row}-${i}`}>
                            <TableCell className="px-3 font-mono text-xs tabular-nums">{r.row}</TableCell>
                            <TableCell className="px-3 font-mono text-xs">{e.column || '—'}</TableCell>
                            <TableCell className="px-3 whitespace-normal">{e.message}</TableCell>
                          </TableRow>
                        )),
                      )}
                    </TableBody>
                  </Table>
                </div>
                {nextRow !== null && (
                  <Button type="button" size="sm" variant="outline" disabled={busy} onClick={moreRows}>
                    {l('Tampilkan lagi', 'Show more')}
                  </Button>
                )}
              </div>
            )}

            {job.status === 'VALIDATED' && (
              <div className="space-y-3">
                {job.error_rows > 0 && (
                  <div className="flex items-center gap-2">
                    <Checkbox
                      id={ids.skip}
                      checked={skip}
                      onCheckedChange={(checked) => setSkip(checked === true)}
                    />
                    <Label htmlFor={ids.skip} className="cursor-pointer font-normal">
                      {l(
                        `Lewati ${job.error_rows} baris yang salah, terapkan sisanya`,
                        `Skip ${job.error_rows} invalid ${job.error_rows === 1 ? 'row' : 'rows'}, apply the rest`,
                      )}
                    </Label>
                  </div>
                )}
                {job.valid_rows === 0 && (
                  <p className="text-sm text-destructive">
                    {l(
                      'Tidak ada baris yang benar. Perbaiki file lalu unggah ulang.',
                      'No valid rows found. Fix the file and upload again.',
                    )}
                  </p>
                )}
                <Button type="button" disabled={!canApply || busy} onClick={apply}>
                  {l(
                    `Terapkan ${job.valid_rows} baris`,
                    `Apply ${job.valid_rows} ${job.valid_rows === 1 ? 'row' : 'rows'}`,
                  )}
                </Button>
              </div>
            )}

            {(job.status === 'VALIDATED' || job.status === 'APPLIED') && job.total_rows > 0 && (
              <Button type="button" variant="outline" size="sm" disabled={busy} onClick={result}>
                <Download aria-hidden="true" /> {l('Unduh hasil per baris', 'Download row results')}
              </Button>
            )}
          </CardContent>
        </Card>
      )}

      {recent.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t('imports.recentTitle')}</CardTitle>
          </CardHeader>
          <CardContent>
            <ul aria-label={t('imports.recentTitle')} className="divide-y divide-border rounded-lg border border-border bg-card">
              {recent.map((r) => (
                <li key={r.id} className="flex items-center justify-between gap-2 px-3.5 py-2.5 text-sm">
                  <span className="min-w-0 space-y-0.5">
                    <span className="block truncate font-medium text-foreground">
                      {kindLabel(r.kind, locale)} · <span className="font-mono text-xs">{r.file_name}</span>
                    </span>
                    <span className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                      <Badge variant={importBadgeVariant(r.status)}>{statusLabel(r.status, locale)}</Badge>
                      <span className="font-mono tabular-nums">
                        {new Date(r.created_at).toLocaleString(locale === 'en' ? 'en-US' : 'id-ID')}
                      </span>
                    </span>
                  </span>
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={busy}
                    aria-label={l(`Buka impor ${r.file_name}`, `Open import ${r.file_name}`)}
                    onClick={() => open(r.id)}
                  >
                    {t('imports.open')}
                  </Button>
                </li>
              ))}
            </ul>
          </CardContent>
        </Card>
      )}
    </div>
  )
}
