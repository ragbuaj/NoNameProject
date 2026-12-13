import { useEffect, useId, useRef, useState, type FormEvent } from 'react'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { ApiError, type FieldErrors } from '@/org/api'

import { configApi, configErrorMessage, configFieldMessage, type AssetCodeFormat, type FormatPreview } from './api'

const PREVIEW_DELAY_MS = 300

/** Asset code format: the pattern, the width of the running number, a live preview. */
export function FormatSection({ getToken, canManage }: { getToken: () => string; canManage: boolean }) {
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const [saved, setSaved] = useState<AssetCodeFormat | null>(null)
  const [format, setFormat] = useState('')
  const [width, setWidth] = useState('4')
  const [site, setSite] = useState('HQ')
  const [category, setCategory] = useState('IT')
  const [preview, setPreview] = useState<FormatPreview | null>(null)
  const [previewErrors, setPreviewErrors] = useState<FieldErrors>({})
  const [errors, setErrors] = useState<FieldErrors>({})
  const [focusErrorTick, setFocusErrorTick] = useState(0)
  const [message, setMessage] = useState<string | null>(null)
  const [notice, setNotice] = useState('')
  const [loadError, setLoadError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  const ids = { format: useId(), width: useId(), site: useId(), category: useId(), hint: useId() }

  useEffect(() => {
    if (focusErrorTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusErrorTick])

  const clearField = (field: string) => {
    setErrors((prev) => {
      if (!prev[field]) return prev
      const next = { ...prev }
      delete next[field]
      return next
    })
    setPreviewErrors((prev) => {
      if (!prev[field]) return prev
      const next = { ...prev }
      delete next[field]
      return next
    })
  }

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
        if (!(err instanceof DOMException && err.name === 'AbortError')) setLoadError(err)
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
    const local: FieldErrors = {}
    const trimmedFormat = format.trim()
    if (!trimmedFormat) local.format = 'required'
    else if (!trimmedFormat.includes('{NO}')) local.format = 'number_required'
    const trimmedWidth = width.trim()
    if (!trimmedWidth) {
      local.no_width = 'required'
    } else {
      const n = Number(trimmedWidth)
      if (!Number.isInteger(n) || n < 1 || n > 10) local.no_width = 'out_of_range'
    }
    if (Object.keys(local).length > 0) {
      setErrors(local)
      setMessage(t('master.checkFields'))
      setNotice('')
      setFocusErrorTick((n) => n + 1)
      return
    }
    setBusy(true)
    setErrors({})
    setMessage(null)
    setNotice('')
    try {
      adopt(await configApi.putFormat(getToken(), { format: trimmedFormat, no_width: Number(trimmedWidth) }, saved.version))
      setNotice(l('Format disimpan. Berlaku untuk aset yang dibuat mulai sekarang.', 'Format saved. Applies to assets created from now on.'))
      toast({
        title: l('Format kode aset disimpan', 'Asset code format saved'),
        description: l('Berlaku untuk aset yang dibuat mulai sekarang.', 'Applies to assets created from now on.'),
        variant: 'success',
      })
    } catch (err) {
      if (err instanceof ApiError) {
        setErrors(err.fields)
        if (Object.keys(err.fields).length > 0) setFocusErrorTick((n) => n + 1)
      }
      const msg = configErrorMessage(err, locale)
      setMessage(msg)
      toast({ title: l('Gagal menyimpan format kode aset', 'Failed to save asset code format'), description: msg, variant: 'danger' })
    } finally {
      setBusy(false)
    }
  }

  const shown = { ...previewErrors, ...errors }
  const err = (field: string) => configFieldMessage(field, shown[field], locale)

  return (
    <Card>
      <CardHeader className="border-b">
        <CardTitle>{l('Format kode aset', 'Asset code format')}</CardTitle>
        <CardDescription id={ids.hint}>
          {l('Token:', 'Tokens:')} <code className="font-mono text-xs">{'{SITE}'}</code> {l('(kode site),', '(site code),')}{' '}
          <code className="font-mono text-xs">{'{KATEGORI}'}</code> {l('(kode kategori),', '(category code),')}{' '}
          <code className="font-mono text-xs">{'{NO}'}</code>{' '}
          {l(
            '(nomor urut, wajib sekali). Nomor urut berjalan terpisah untuk tiap awalan kode. Kode aset yang sudah ada tidak berubah.',
            '(running number, required once). The sequence runs separately per code prefix. Existing asset codes are not changed.',
          )}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {loadError !== null && (
          <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs font-medium text-destructive">
            {configErrorMessage(loadError, locale)}
          </p>
        )}
        {saved && (
          <form
            ref={formRef}
            aria-label={l('Format kode aset', 'Asset code format')}
            onSubmit={(e) => void submit(e)}
            className="space-y-4"
            noValidate
          >
            <div className="grid gap-4 sm:grid-cols-[2fr_1fr]">
              <div className="space-y-1.5">
                <Label htmlFor={ids.format}>
                  {l('Format', 'Format')}
                  {canManage && <FieldRequirement required />}
                </Label>
                <Input
                  id={ids.format}
                  className="font-mono"
                  value={format}
                  disabled={!canManage}
                  aria-required={canManage || undefined}
                  aria-invalid={err('format') ? true : undefined}
                  aria-describedby={err('format') ? `${ids.format}-err ${ids.hint}` : ids.hint}
                  onChange={(e) => {
                    setFormat(e.target.value)
                    clearField('format')
                  }}
                />
                {err('format') && (
                  <p id={`${ids.format}-err`} role="alert" className="text-xs font-medium text-destructive">
                    {err('format')}
                  </p>
                )}
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={ids.width}>
                  {l('Panjang nomor (digit)', 'Number width (digits)')}
                  {canManage && <FieldRequirement required />}
                </Label>
                <Input
                  id={ids.width}
                  type="number"
                  min={1}
                  max={10}
                  className="font-mono tabular-nums"
                  value={width}
                  disabled={!canManage}
                  aria-required={canManage || undefined}
                  aria-invalid={err('no_width') ? true : undefined}
                  aria-describedby={err('no_width') ? `${ids.width}-err` : undefined}
                  onChange={(e) => {
                    setWidth(e.target.value)
                    clearField('no_width')
                  }}
                />
                {err('no_width') && (
                  <p id={`${ids.width}-err`} role="alert" className="text-xs font-medium text-destructive">
                    {err('no_width')}
                  </p>
                )}
              </div>
            </div>
            {canManage ? (
              <>
                <div className="grid gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor={ids.site}>
                      {l('Contoh kode site', 'Sample site code')}
                      <FieldRequirement />
                    </Label>
                    <Input
                      id={ids.site}
                      className="font-mono"
                      value={site}
                      aria-invalid={err('site_code') ? true : undefined}
                      aria-describedby={err('site_code') ? `${ids.site}-err` : undefined}
                      onChange={(e) => {
                        setSite(e.target.value)
                        clearField('site_code')
                      }}
                    />
                    {err('site_code') && (
                      <p id={`${ids.site}-err`} role="alert" className="text-xs font-medium text-destructive">
                        {err('site_code')}
                      </p>
                    )}
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={ids.category}>
                      {l('Contoh kode kategori', 'Sample category code')}
                      <FieldRequirement />
                    </Label>
                    <Input
                      id={ids.category}
                      className="font-mono"
                      value={category}
                      aria-invalid={err('category_code') ? true : undefined}
                      aria-describedby={err('category_code') ? `${ids.category}-err` : undefined}
                      onChange={(e) => {
                        setCategory(e.target.value)
                        clearField('category_code')
                      }}
                    />
                    {err('category_code') && (
                      <p id={`${ids.category}-err`} role="alert" className="text-xs font-medium text-destructive">
                        {err('category_code')}
                      </p>
                    )}
                  </div>
                </div>
                <div
                  role="status"
                  aria-label={l('Pratinjau kode', 'Code preview')}
                  className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-muted/40 px-3.5 py-2.5 text-sm"
                >
                  <span className="text-xs font-medium text-muted-foreground">{l('Pratinjau:', 'Preview:')}</span>
                  {preview ? (
                    <span className="flex flex-wrap items-center gap-1.5">
                      <code className="rounded border border-[var(--accent-border)] bg-accent px-2 py-0.5 font-mono text-xs font-semibold text-[#153E70]">
                        {preview.code}
                      </code>
                      <span className="text-xs text-muted-foreground">{l('lalu', 'then')}</span>
                      <code className="rounded border border-border bg-card px-2 py-0.5 font-mono text-xs font-medium text-foreground">
                        {preview.next}
                      </code>
                    </span>
                  ) : (
                    <span className="text-xs text-muted-foreground">{l('tidak tersedia sampai isian benar', 'unavailable until inputs are valid')}</span>
                  )}
                </div>
                {message && (
                  <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs font-medium text-destructive">
                    {message}
                  </p>
                )}
                {notice && (
                  <p
                    role="status"
                    className="rounded-md border border-[var(--status-success-border)] bg-[var(--status-success-bg)] px-3 py-2 text-xs font-medium text-[var(--status-success-fg)]"
                  >
                    {notice}
                  </p>
                )}
                <Separator />
                <Button type="submit" size="sm" disabled={busy}>
                  {l('Simpan format', 'Save format')}
                </Button>
              </>
            ) : (
              <div className="flex items-center gap-2 rounded-lg border border-border bg-muted/40 px-3.5 py-2.5 text-sm">
                <span className="text-xs font-medium text-muted-foreground">{l('Contoh kode pertama:', 'Sample first code:')}</span>
                <code className="rounded border border-border bg-card px-2 py-0.5 font-mono text-xs font-semibold text-foreground">
                  {saved.example}
                </code>
              </div>
            )}
          </form>
        )}
      </CardContent>
    </Card>
  )
}
