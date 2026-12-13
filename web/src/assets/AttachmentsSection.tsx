import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { Download, QrCode, Trash2, Upload } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useToast } from '@/components/ui/toast'
import { useT, type Locale } from '@/i18n'
import { ApiError } from '@/org/api'

import { assetErrorMessage, attachmentApi, attachmentErrorText, openLabelSheet, type Attachment } from './api'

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

function uploadMessage(err: unknown, locale: Locale): string {
  if (err instanceof ApiError) {
    if (err.code === 'validation_failed') {
      if (err.fields.content_type || err.fields.file_name === 'extension_mismatch') {
        return locale === 'en'
          ? 'File type not allowed. Use JPG, PNG, WebP, PDF, DOCX, or XLSX.'
          : 'Tipe file tidak diizinkan. Pakai JPG, PNG, WebP, PDF, DOCX, atau XLSX.'
      }
      if (err.fields.size === 'too_large') {
        return locale === 'en'
          ? 'File is too large (photos max 10 MB, documents max 25 MB).'
          : 'File terlalu besar (foto maks 10 MB, dokumen maks 25 MB).'
      }
      if (err.fields.size) {
        return locale === 'en' ? 'Empty files cannot be uploaded.' : 'File kosong tidak bisa diunggah.'
      }
      if (err.fields.file_name) {
        return locale === 'en' ? 'This file name cannot be used.' : 'Nama file tidak bisa dipakai.'
      }
    }
    const specific = attachmentErrorText(err.code, locale)
    if (specific) return specific
  }
  return assetErrorMessage(err, locale)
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
  const { locale, t, l } = useT()
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [items, setItems] = useState<Attachment[]>([])
  const [error, setError] = useState<{ err: unknown; upload?: boolean } | null>(null)
  const [busy, setBusy] = useState(false)
  const [reload, setReload] = useState(0)
  const input = useRef<HTMLInputElement>(null)
  const headingId = useId()
  const { toast } = useToast()

  useEffect(() => {
    const ctrl = new AbortController()
    attachmentApi
      .list(getToken(), assetId, ctrl.signal)
      .then((list) => {
        setItems(list)
        setError(null)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setError({ err })
      })
    return () => ctrl.abort()
  }, [getToken, assetId, reload])

  const run = useCallback(
    async (
      job: () => Promise<void>,
      fail: (e: unknown) => string,
      opts: { successTitle?: string; successDescription?: string; failTitle: string; upload?: boolean },
    ) => {
      setBusy(true)
      setError(null)
      try {
        await job()
        if (opts.successTitle) {
          toast({ title: opts.successTitle, description: opts.successDescription, variant: 'success' })
        }
      } catch (err) {
        const msg = fail(err)
        setError({ err, upload: opts.upload })
        toast({ title: opts.failTitle, description: msg, variant: 'danger' })
      } finally {
        setBusy(false)
      }
    },
    [toast],
  )

  const onPick = (file: File | undefined) => {
    if (!file) return
    const typed = typeOf(file) === file.type ? file : new File([file], file.name, { type: typeOf(file) })
    void run(
      async () => {
        await attachmentApi.upload(getToken(), assetId, typed)
        setReload((n) => n + 1)
      },
      (err) => uploadMessage(err, locale),
      {
        successTitle: l('Lampiran berhasil diunggah', 'Attachment uploaded'),
        successDescription: typed.name,
        failTitle: l('Gagal mengunggah lampiran', 'Failed to upload attachment'),
        upload: true,
      },
    )
    if (input.current) input.current.value = ''
  }

  const open = (a: Attachment) =>
    void run(
      async () => {
        const url = await attachmentApi.downloadUrl(getToken(), assetId, a.id)
        window.open(url, '_blank', 'noopener')
      },
      (err) => assetErrorMessage(err, locale),
      {
        successTitle: l('Lampiran dibuka', 'Attachment opened'),
        successDescription: a.file_name,
        failTitle: l('Gagal membuka lampiran', 'Failed to open attachment'),
      },
    )

  const remove = (a: Attachment) => {
    if (!window.confirm(l(`Hapus lampiran "${a.file_name}"?`, `Delete attachment "${a.file_name}"?`))) return
    void run(
      async () => {
        await attachmentApi.remove(getToken(), assetId, a.id)
        setReload((n) => n + 1)
      },
      (err) => assetErrorMessage(err, locale),
      {
        successTitle: l('Lampiran dihapus', 'Attachment deleted'),
        successDescription: a.file_name,
        failTitle: l('Gagal menghapus lampiran', 'Failed to delete attachment'),
      },
    )
  }

  const label = () =>
    void run(
      async () => openLabelSheet(await attachmentApi.labels(getToken(), [assetId])),
      (err) => assetErrorMessage(err, locale),
      {
        successTitle: l('Lembar label QR dibuka', 'QR label sheet opened'),
        failTitle: l('Cetak label gagal', 'Failed to print label'),
      },
    )

  return (
    <section aria-labelledby={headingId} className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id={headingId} className="font-medium">
          {l('Foto dan dokumen', 'Photos and documents')}
        </h3>
        <div className="flex gap-2">
          <Button type="button" variant="outline" size="sm" disabled={busy} onClick={label}>
            <QrCode aria-hidden="true" /> {t('assets.printQrLabel')}
          </Button>
          {canManage && (
            <>
              <input
                ref={input}
                type="file"
                accept={ACCEPT}
                className="sr-only"
                aria-label={l('Pilih file lampiran', 'Choose attachment file')}
                onChange={(e) => onPick(e.target.files?.[0])}
              />
              <Button type="button" size="sm" disabled={busy} onClick={() => input.current?.click()}>
                <Upload aria-hidden="true" /> {busy ? l('Memproses…', 'Processing…') : t('common.upload')}
              </Button>
            </>
          )}
        </div>
      </div>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error.upload ? uploadMessage(error.err, locale) : assetErrorMessage(error.err, locale)}
        </p>
      )}
      {items.length === 0 ? (
        <p className="text-sm text-muted-foreground">{l('Belum ada lampiran.', 'No attachments yet.')}</p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border bg-card">
          {items.map((a) => (
            <li key={a.id} className="flex items-center justify-between gap-2 px-3.5 py-2.5 text-sm">
              <span className="min-w-0 space-y-0.5">
                <span className="block truncate font-medium text-foreground">{a.file_name}</span>
                <span className="flex items-center gap-2 text-xs text-muted-foreground">
                  <Badge variant={a.kind === 'PHOTO' ? 'info' : 'neutral'}>
                    {a.kind === 'PHOTO' ? l('Foto', 'Photo') : l('Dokumen', 'Document')}
                  </Badge>
                  <span className="font-mono tabular-nums">{sizeText(a.size)}</span>
                </span>
              </span>
              <span className="flex shrink-0 gap-1">
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  disabled={busy}
                  aria-label={l(`Unduh ${a.file_name}`, `Download ${a.file_name}`)}
                  onClick={() => open(a)}
                >
                  <Download aria-hidden="true" />
                </Button>
                {canManage && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    disabled={busy}
                    aria-label={l(`Hapus ${a.file_name}`, `Delete ${a.file_name}`)}
                    onClick={() => remove(a)}
                  >
                    <Trash2 aria-hidden="true" />
                  </Button>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
