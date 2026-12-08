import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { Download, FileText, Image as ImageIcon, QrCode, Trash2, Upload } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { ApiError } from '@/org/api'

import { assetErrorMessage, attachmentApi, attachmentErrorTexts, openLabelSheet, type Attachment } from './api'

const ACCEPT = 'image/jpeg,image/png,image/webp,application/pdf,.docx,.xlsx'

const DOCX = 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
const XLSX = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'

/** The browser leaves the type empty for some Office files; the server wants it. */
function typeOf(file: File): string {
  if (file.type) return file.type
  const name = file.name.toLowerCase()
  if (name.endsWith('.docx')) return DOCX
  if (name.endsWith('.xlsx')) return XLSX
  return ''
}

function uploadMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'validation_failed') {
      if (err.fields.content_type || err.fields.file_name === 'extension_mismatch')
        return 'Tipe file tidak diizinkan. Pakai JPG, PNG, WebP, PDF, DOCX, atau XLSX.'
      if (err.fields.size === 'too_large') return 'File terlalu besar (foto maks 10 MB, dokumen maks 25 MB).'
      if (err.fields.size) return 'File kosong tidak bisa diunggah.'
      if (err.fields.file_name) return 'Nama file tidak bisa dipakai.'
    }
    if (attachmentErrorTexts[err.code]) return attachmentErrorTexts[err.code]
  }
  return assetErrorMessage(err)
}

function sizeText(n: number): string {
  return n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`
}

interface Props {
  token: string
  assetId: string
  canManage: boolean
}

/** Photos and documents of one asset, and the QR label button. */
export function AttachmentsSection({ token, assetId, canManage }: Props) {
  const [items, setItems] = useState<Attachment[]>([])
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [reload, setReload] = useState(0)
  const input = useRef<HTMLInputElement>(null)
  const headingId = useId()

  useEffect(() => {
    const ctrl = new AbortController()
    attachmentApi
      .list(token, assetId, ctrl.signal)
      .then((list) => {
        setItems(list)
        setError(null)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setError(assetErrorMessage(err))
      })
    return () => ctrl.abort()
  }, [token, assetId, reload])

  const run = useCallback(async (job: () => Promise<void>, fail: (e: unknown) => string) => {
    setBusy(true)
    setError(null)
    try {
      await job()
    } catch (err) {
      setError(fail(err))
    } finally {
      setBusy(false)
    }
  }, [])

  const onPick = (file: File | undefined) => {
    if (!file) return
    const typed = typeOf(file) === file.type ? file : new File([file], file.name, { type: typeOf(file) })
    void run(async () => {
      await attachmentApi.upload(token, assetId, typed)
      setReload((n) => n + 1)
    }, uploadMessage)
    if (input.current) input.current.value = ''
  }

  const open = (a: Attachment) =>
    void run(async () => {
      const url = await attachmentApi.downloadUrl(token, assetId, a.id)
      const parsed = new URL(url, window.location.origin)
      if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') {
        throw new Error('URL lampiran tidak valid.')
      }
      window.open(parsed.href, '_blank', 'noopener')
    }, assetErrorMessage)

  const remove = (a: Attachment) => {
    if (!window.confirm(`Hapus lampiran "${a.file_name}"?`)) return
    void run(async () => {
      await attachmentApi.remove(token, assetId, a.id)
      setReload((n) => n + 1)
    }, assetErrorMessage)
  }

  const label = () =>
    void run(async () => openLabelSheet(await attachmentApi.labels(token, [assetId])), assetErrorMessage)

  return (
    <section aria-labelledby={headingId} className="space-y-4 rounded-[18px] border border-border bg-surface p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 id={headingId} className="text-[15px] font-bold text-ink">
            Lampiran Foto &amp; Dokumen
          </h2>
          <p className="text-xs font-medium text-ink-muted">JPG, PNG, WebP (maks 10 MB) · PDF, DOCX, XLSX (maks 25 MB)</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" size="sm" className="min-h-11 md:min-h-9" disabled={busy} onClick={label}>
            <QrCode aria-hidden="true" /> Cetak label QR
          </Button>
          {canManage && (
            <>
              <input
                ref={input}
                type="file"
                accept={ACCEPT}
                className="sr-only"
                aria-label="Pilih file lampiran"
                onChange={(e) => onPick(e.target.files?.[0])}
              />
              <Button type="button" size="sm" className="min-h-11 md:min-h-9" disabled={busy} onClick={() => input.current?.click()}>
                <Upload aria-hidden="true" /> {busy ? 'Memproses…' : 'Unggah'}
              </Button>
            </>
          )}
        </div>
      </div>

      {error && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-sm font-medium text-destructive">
          {error}
        </p>
      )}

      {items.length === 0 ? (
        <div className="rounded-[14px] border border-dashed border-border bg-canvas/50 px-4 py-6 text-center">
          <p className="text-sm font-medium text-ink-muted">Belum ada lampiran.</p>
        </div>
      ) : (
        <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {items.map((a) => (
            <li
              key={a.id}
              className="flex flex-col justify-between gap-3 rounded-[14px] border border-border bg-canvas/50 p-3 transition-colors hover:bg-canvas"
            >
              <div className="flex items-start gap-3">
                <div className="flex size-12 shrink-0 items-center justify-center rounded-[10px] border border-border bg-surface text-primary">
                  {a.kind === 'PHOTO' ? (
                    <ImageIcon className="size-5" aria-hidden="true" />
                  ) : (
                    <FileText className="size-5" aria-hidden="true" />
                  )}
                </div>
                <div className="min-w-0 flex-1 space-y-0.5">
                  <p className="truncate font-mono text-xs font-semibold text-ink" title={a.file_name}>
                    {a.file_name}
                  </p>
                  <p className="text-xs font-medium text-ink-muted">
                    {a.kind === 'PHOTO' ? 'Foto' : 'Dokumen'} · {sizeText(a.size)}
                  </p>
                </div>
              </div>
              <div className="flex items-center justify-end gap-1.5 border-t border-border/70 pt-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="min-h-11 md:min-h-9"
                  disabled={busy}
                  aria-label={`Unduh ${a.file_name}`}
                  onClick={() => open(a)}
                >
                  <Download aria-hidden="true" /> Unduh
                </Button>
                {canManage && (
                  <Button
                    type="button"
                    variant="dangerOutline"
                    size="icon-sm"
                    className="size-11 md:size-8"
                    disabled={busy}
                    aria-label={`Hapus ${a.file_name}`}
                    onClick={() => remove(a)}
                  >
                    <Trash2 aria-hidden="true" />
                  </Button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
