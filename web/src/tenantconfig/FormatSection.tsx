import { useEffect, useId, useState, type FormEvent } from 'react'

import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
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
    <Card>
      <CardContent className="space-y-3 pt-6">
        <div>
          <h2 className="text-lg font-semibold">Format kode aset</h2>
          <p id={ids.hint} className="text-sm text-muted-foreground">
            Token: {'{SITE}'} (kode site), {'{KATEGORI}'} (kode kategori), {'{NO}'} (nomor urut, wajib sekali). Nomor urut berjalan
            terpisah untuk tiap awalan kode. Kode aset yang sudah ada tidak berubah.
          </p>
        </div>
        {loadError && (
          <p role="alert" className="text-sm text-destructive">
            {loadError}
          </p>
        )}
        {saved && (
          <form aria-label="Format kode aset" onSubmit={(e) => void submit(e)} className="space-y-3">
            <div className="grid gap-3 sm:grid-cols-[2fr_1fr]">
              <div className="space-y-1">
                <label htmlFor={ids.format} className="text-sm font-medium">
                  Format
                </label>
                <input
                  id={ids.format}
                  className={inputClass}
                  value={format}
                  disabled={!canManage}
                  aria-invalid={err('format') ? true : undefined}
                  aria-describedby={ids.hint}
                  onChange={(e) => setFormat(e.target.value)}
                />
                {err('format') && <p className="text-xs text-destructive">{err('format')}</p>}
              </div>
              <div className="space-y-1">
                <label htmlFor={ids.width} className="text-sm font-medium">
                  Panjang nomor (digit)
                </label>
                <input
                  id={ids.width}
                  type="number"
                  min={1}
                  max={10}
                  className={inputClass}
                  value={width}
                  disabled={!canManage}
                  aria-invalid={err('no_width') ? true : undefined}
                  onChange={(e) => setWidth(e.target.value)}
                />
                {err('no_width') && <p className="text-xs text-destructive">{err('no_width')}</p>}
              </div>
            </div>
            {canManage ? (
              <>
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="space-y-1">
                    <label htmlFor={ids.site} className="text-sm font-medium">
                      Contoh kode site
                    </label>
                    <input id={ids.site} className={inputClass} value={site} onChange={(e) => setSite(e.target.value)} />
                    {err('site_code') && <p className="text-xs text-destructive">{err('site_code')}</p>}
                  </div>
                  <div className="space-y-1">
                    <label htmlFor={ids.category} className="text-sm font-medium">
                      Contoh kode kategori
                    </label>
                    <input id={ids.category} className={inputClass} value={category} onChange={(e) => setCategory(e.target.value)} />
                    {err('category_code') && <p className="text-xs text-destructive">{err('category_code')}</p>}
                  </div>
                </div>
                <p role="status" aria-label="Pratinjau kode" className="text-sm">
                  Pratinjau:{' '}
                  {preview ? (
                    <>
                      <code className="rounded bg-muted px-1.5 py-0.5">{preview.code}</code>, lalu{' '}
                      <code className="rounded bg-muted px-1.5 py-0.5">{preview.next}</code>
                    </>
                  ) : (
                    <span className="text-muted-foreground">tidak tersedia sampai isian benar</span>
                  )}
                </p>
                {message && (
                  <p role="alert" className="text-sm text-destructive">
                    {message}
                  </p>
                )}
                {notice && (
                  <p role="status" className="text-sm text-muted-foreground">
                    {notice}
                  </p>
                )}
                <Button type="submit" disabled={busy}>
                  Simpan format
                </Button>
              </>
            ) : (
              <p className="text-sm">
                Contoh kode pertama: <code className="rounded bg-muted px-1.5 py-0.5">{saved.example}</code>
              </p>
            )}
          </form>
        )}
      </CardContent>
    </Card>
  )
}
