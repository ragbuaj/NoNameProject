import { useEffect, useId, useState, type FormEvent } from 'react'

import { Button } from '@/components/ui/button'
import { ApiError, type FieldErrors } from '@/org/api'
import { inputClass } from '@/org/form'

import { configApi, configErrorMessage, configFieldMessage, type AssetCodeFormat, type FormatPreview } from './api'

const PREVIEW_DELAY_MS = 300

/** Asset code format: the pattern, the width of the running number, a live preview. */
export function FormatSection({ getToken, canManage }: { getToken: () => string; canManage: boolean }) {
  const [saved, setSaved] = useState<AssetCodeFormat | null>(null)
  const [format, setFormat] = useState('')
  const [width, setWidth] = useState('4')
  const [site, setSite] = useState('HQ')
  const [category, setCategory] = useState('IT')
  const [preview, setPreview] = useState<FormatPreview | null>(null)
  const [previewErrors, setPreviewErrors] = useState<FieldErrors>({})
  const [errors, setErrors] = useState<FieldErrors>({})
  const [message, setMessage] = useState<string | null>(null)
  const [notice, setNotice] = useState('')
  const [loadError, setLoadError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const ids = { format: useId(), width: useId(), site: useId(), category: useId(), hint: useId() }

  const adopt = (f: AssetCodeFormat) => {
    setSaved(f)
    setFormat(f.format)
    setWidth(String(f.no_width))
  }

  useEffect(() => {
    const ctrl = new AbortController()
    configApi
      .getFormat(getToken(), ctrl.signal)
      .then((f) => {
        adopt(f)
        setLoadError(null)
      })
      .catch((err: unknown) => {
        if (!(err instanceof DOMException && err.name === 'AbortError')) setLoadError(configErrorMessage(err))
      })
    return () => ctrl.abort()
  }, [getToken])

  // The server renders the preview with the same function the generator uses.
  useEffect(() => {
    if (!saved || !canManage) return
    const ctrl = new AbortController()
    const timer = setTimeout(() => {
      configApi
        .previewFormat(getToken(), { format, no_width: Number(width), site_code: site, category_code: category }, ctrl.signal)
        .then((p) => {
          setPreview(p)
          setPreviewErrors({})
        })
        .catch((err: unknown) => {
          if (err instanceof DOMException && err.name === 'AbortError') return
          setPreview(null)
          setPreviewErrors(err instanceof ApiError ? err.fields : {})
        })
    }, PREVIEW_DELAY_MS)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [getToken, saved, canManage, format, width, site, category])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!saved) return
    setBusy(true)
    setErrors({})
    setMessage(null)
    setNotice('')
    try {
      adopt(await configApi.putFormat(getToken(), { format, no_width: Number(width) }, saved.version))
      setNotice('Format disimpan. Berlaku untuk aset yang dibuat mulai sekarang.')
    } catch (err) {
      if (err instanceof ApiError) setErrors(err.fields)
      setMessage(configErrorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const shown = { ...previewErrors, ...errors }
  const err = (field: string) => configFieldMessage(field, shown[field])

  return (
    <section className="rounded-[18px] border border-border bg-surface p-5 space-y-4">
      <div className="space-y-1">
        <h2 className="text-[15px] font-bold text-ink">Format kode aset</h2>
        <p id={ids.hint} className="text-xs text-ink-secondary">
          Token: <code className="font-mono font-semibold text-ink">{'{SITE}'}</code> (kode site),{' '}
          <code className="font-mono font-semibold text-ink">{'{KATEGORI}'}</code> (kode kategori),{' '}
          <code className="font-mono font-semibold text-ink">{'{NO}'}</code> (nomor urut, wajib sekali). Nomor urut berjalan terpisah untuk tiap
          awalan kode. Kode aset yang sudah ada tidak berubah.
        </p>
      </div>
      {loadError && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
          {loadError}
        </p>
      )}
      {saved && (
        <form aria-label="Format kode aset" onSubmit={(e) => void submit(e)} className="space-y-3.5">
          <div className="grid gap-3 sm:grid-cols-[2fr_1fr]">
            <div className="space-y-1.5">
              <label htmlFor={ids.format} className="block text-[13px] font-semibold text-ink">
                Format
              </label>
              <input
                id={ids.format}
                className={`${inputClass} font-mono font-semibold`}
                value={format}
                disabled={!canManage}
                aria-invalid={err('format') ? true : undefined}
                aria-describedby={err('format') ? `${ids.hint} ${ids.format}-err` : ids.hint}
                onChange={(e) => setFormat(e.target.value)}
              />
              {err('format') && (
                <p id={`${ids.format}-err`} className="text-xs font-medium text-destructive">
                  {err('format')}
                </p>
              )}
            </div>
            <div className="space-y-1.5">
              <label htmlFor={ids.width} className="block text-[13px] font-semibold text-ink">
                Panjang nomor (digit)
              </label>
              <input
                id={ids.width}
                type="number"
                min={1}
                max={10}
                className={`${inputClass} font-mono`}
                value={width}
                disabled={!canManage}
                aria-invalid={err('no_width') ? true : undefined}
                aria-describedby={err('no_width') ? `${ids.width}-err` : undefined}
                onChange={(e) => setWidth(e.target.value)}
              />
              {err('no_width') && (
                <p id={`${ids.width}-err`} className="text-xs font-medium text-destructive">
                  {err('no_width')}
                </p>
              )}
            </div>
          </div>
          {canManage ? (
            <>
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <label htmlFor={ids.site} className="block text-[13px] font-semibold text-ink">
                    Contoh kode site
                  </label>
                  <input
                    id={ids.site}
                    className={`${inputClass} font-mono`}
                    value={site}
                    aria-invalid={err('site_code') ? true : undefined}
                    aria-describedby={err('site_code') ? `${ids.site}-err` : undefined}
                    onChange={(e) => setSite(e.target.value)}
                  />
                  {err('site_code') && (
                    <p id={`${ids.site}-err`} className="text-xs font-medium text-destructive">
                      {err('site_code')}
                    </p>
                  )}
                </div>
                <div className="space-y-1.5">
                  <label htmlFor={ids.category} className="block text-[13px] font-semibold text-ink">
                    Contoh kode kategori
                  </label>
                  <input
                    id={ids.category}
                    className={`${inputClass} font-mono`}
                    value={category}
                    aria-invalid={err('category_code') ? true : undefined}
                    aria-describedby={err('category_code') ? `${ids.category}-err` : undefined}
                    onChange={(e) => setCategory(e.target.value)}
                  />
                  {err('category_code') && (
                    <p id={`${ids.category}-err`} className="text-xs font-medium text-destructive">
                      {err('category_code')}
                    </p>
                  )}
                </div>
              </div>
              <p
                role="status"
                aria-label="Pratinjau kode"
                className="flex flex-wrap items-center gap-2 rounded-[12px] border border-border bg-canvas px-3.5 py-2.5 text-[13px] font-medium text-ink-secondary"
              >
                <span>Pratinjau:</span>
                {preview ? (
                  <>
                    <code className="rounded-[8px] bg-surface px-2 py-0.5 font-mono text-sm font-bold text-primary">
                      {preview.code}
                    </code>
                    <span>lalu</span>
                    <code className="rounded-[8px] bg-surface px-2 py-0.5 font-mono text-sm font-semibold text-ink">
                      {preview.next}
                    </code>
                  </>
                ) : (
                  <span className="text-ink-muted">tidak tersedia sampai isian benar</span>
                )}
              </p>
              {message && (
                <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
                  {message}
                </p>
              )}
              {notice && (
                <p role="status" className="rounded-[11px] bg-tone-success-bg px-3 py-2 text-[13px] font-medium text-tone-success-fg">
                  {notice}
                </p>
              )}
              <Button type="submit" disabled={busy}>
                Simpan format
              </Button>
            </>
          ) : (
            <p className="flex flex-wrap items-center gap-2 rounded-[12px] border border-border bg-canvas px-3.5 py-2.5 text-[13px] font-medium text-ink-secondary">
              <span>Contoh kode pertama:</span>
              <code className="rounded-[8px] bg-surface px-2 py-0.5 font-mono text-sm font-bold text-primary">
                {saved.example}
              </code>
            </p>
          )}
        </form>
      )}
    </section>
  )
}
