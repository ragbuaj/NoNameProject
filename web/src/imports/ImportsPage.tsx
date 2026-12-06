import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { Download, FileUp } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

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
  const [skip, setSkip] = useState(false)
  const [recent, setRecent] = useState<ImportJob[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const ids = { kind: useId(), file: useId() }

  const refreshRecent = useCallback((signal?: AbortSignal) => {
    importApi
      .recent(getToken(), signal)
      .then(setRecent)
      .catch((err: unknown) => {
        if (!isAbort(err)) setError(importErrorMessage(err))
      })
  }, [getToken])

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
      setJob(await importApi.validate(getToken(), created.id))
      setFile(null)
      if (input.current) input.current.value = ''
    })
  }

  const apply = () => {
    if (!job) return
    void run(async () => setJob(await importApi.apply(getToken(), job.id, skip)))
  }

  const errorRows = verdict && rowsOf?.key === verdict ? rowsOf.items : []
  const nextRow = verdict && rowsOf?.key === verdict ? rowsOf.next : null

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

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle className="text-lg">Impor dari Excel / CSV</CardTitle>
          <CardDescription>
            Unduh template, isi, lalu unggah. File diperiksa dulu; tidak ada data yang dibuat sebelum Anda menekan Terapkan. Maksimal 5 MB dan 2000
            baris.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex flex-wrap items-end gap-3">
            <div className="space-y-1">
              <label htmlFor={ids.kind} className="text-sm font-medium">
                Jenis data
              </label>
              <select
                id={ids.kind}
                value={kind}
                onChange={(e) => setKind(e.target.value as ImportKind | '')}
                className="block h-9 rounded-md border bg-background px-2 text-sm"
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
            <Button type="button" variant="outline" size="sm" disabled={!kind || busy} onClick={template}>
              <Download aria-hidden="true" /> Unduh template
            </Button>
          </div>

          <div className="flex flex-wrap items-end gap-3">
            <div className="space-y-1">
              <label htmlFor={ids.file} className="text-sm font-medium">
                File impor (.csv atau .xlsx)
              </label>
              <input
                id={ids.file}
                ref={input}
                type="file"
                accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
                onChange={(e) => setFile(e.target.files?.[0] ?? null)}
                className="block text-sm"
              />
            </div>
            <Button type="button" size="sm" disabled={!kind || !file || busy} onClick={upload}>
              <FileUp aria-hidden="true" /> {busy ? 'Memproses…' : 'Unggah dan periksa'}
            </Button>
          </div>

          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
        </CardContent>
      </Card>

      {job && (
        <Card aria-label="Hasil pemeriksaan">
          <CardHeader>
            <CardTitle className="flex flex-wrap items-center gap-2 text-lg">
              {kindLabels[job.kind]} · {job.file_name}
              <Badge variant={job.status === 'FAILED' ? 'destructive' : job.status === 'APPLIED' ? 'default' : 'secondary'}>
                {statusLabels[job.status]}
              </Badge>
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            {working(job) && (
              <p role="status" className="text-sm text-muted-foreground">
                {job.status === 'VALIDATING' ? 'Memeriksa file…' : 'Menerapkan baris…'}
              </p>
            )}
            {job.status === 'FAILED' && (
              <p role="alert" className="text-sm text-destructive">
                {job.failure_message ?? 'Impor gagal.'}
              </p>
            )}
            {(job.status === 'VALIDATED' || job.status === 'APPLIED') && (
              <dl className="grid grid-cols-2 gap-2 text-sm sm:grid-cols-4">
                <div>
                  <dt className="text-muted-foreground">Baris di file</dt>
                  <dd className="font-medium">{job.total_rows}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">Benar</dt>
                  <dd className="font-medium">{job.valid_rows}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">Salah</dt>
                  <dd className="font-medium">{job.error_rows}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">Sudah dibuat</dt>
                  <dd className="font-medium">{job.applied_rows}</dd>
                </div>
              </dl>
            )}

            {errorRows.length > 0 && (
              <div className="space-y-2">
                <h3 className="font-medium">Baris yang salah</h3>
                <p className="text-xs text-muted-foreground">Nomor baris sama dengan nomor baris di Excel. Isi sel tidak ditampilkan di sini.</p>
                <table className="w-full text-sm">
                  <thead>
                    <tr className="border-b text-left">
                      <th className="py-1 pr-3">Baris</th>
                      <th className="py-1 pr-3">Kolom</th>
                      <th className="py-1">Masalah</th>
                    </tr>
                  </thead>
                  <tbody>
                    {errorRows.flatMap((r) =>
                      r.errors.map((e, i) => (
                        <tr key={`${r.row}-${i}`} className="border-b">
                          <td className="py-1 pr-3">{r.row}</td>
                          <td className="py-1 pr-3">{e.column || '—'}</td>
                          <td className="py-1">{e.message}</td>
                        </tr>
                      )),
                    )}
                  </tbody>
                </table>
                {nextRow !== null && (
                  <Button type="button" size="sm" variant="outline" disabled={busy} onClick={moreRows}>
                    Tampilkan lagi
                  </Button>
                )}
              </div>
            )}

            {job.status === 'VALIDATED' && (
              <div className="space-y-2">
                {job.error_rows > 0 && (
                  <label className="flex items-center gap-2 text-sm">
                    <input type="checkbox" checked={skip} onChange={(e) => setSkip(e.target.checked)} />
                    Lewati {job.error_rows} baris yang salah, terapkan sisanya
                  </label>
                )}
                {job.valid_rows === 0 && <p className="text-sm text-destructive">Tidak ada baris yang benar. Perbaiki file lalu unggah ulang.</p>}
                <Button type="button" disabled={!canApply || busy} onClick={apply}>
                  Terapkan {job.valid_rows} baris
                </Button>
              </div>
            )}

            {(job.status === 'VALIDATED' || job.status === 'APPLIED') && job.total_rows > 0 && (
              <Button type="button" variant="outline" size="sm" disabled={busy} onClick={result}>
                <Download aria-hidden="true" /> Unduh hasil per baris
              </Button>
            )}
          </CardContent>
        </Card>
      )}

      {recent.length > 0 && (
        <section aria-label="Impor terakhir" className="space-y-2">
          <h2 className="font-medium">Impor terakhir</h2>
          <ul className="divide-y rounded-md border bg-background">
            {recent.map((r) => (
              <li key={r.id} className="flex items-center justify-between gap-2 px-3 py-2 text-sm">
                <span className="min-w-0">
                  <span className="block truncate">
                    {kindLabels[r.kind]} · {r.file_name}
                  </span>
                  <span className="block text-xs text-muted-foreground">
                    {statusLabels[r.status]} · {new Date(r.created_at).toLocaleString('id-ID')}
                  </span>
                </span>
                <Button type="button" size="sm" variant="ghost" disabled={busy} aria-label={`Buka impor ${r.file_name}`} onClick={() => open(r.id)}>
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
