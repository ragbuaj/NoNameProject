import { useCallback, useEffect, useId, useRef, useState, type ChangeEvent, type FormEvent } from 'react'
import { Camera, Search, X } from 'lucide-react'

import { assetApi, emptyFilter, type Asset } from '@/assets/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { ApiError } from '@/org/api'
import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'

import {
  ALLOWED_PHOTO_TYPES,
  formatUrgency,
  MAX_PHOTO_BYTES,
  MAX_PHOTOS_PER_REQUEST,
  resolvePhotoContentType,
  WORK_REQUEST_URGENCIES,
  workRequestApi,
  workRequestErrorMessage,
  workRequestFieldMessage,
  type WorkRequest,
  type WorkRequestPhoto,
  type WorkRequestUrgency,
} from './api'

interface PickedPhoto {
  id: string
  file: File
}

const GROUP_LABEL_CLASS =
  'flex items-center gap-1.5 text-sm leading-none font-medium select-none'

export interface ReportDamageAsset {
  id: string
  asset_code: string
  name: string
}

interface ReportDamageModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  asset?: ReportDamageAsset
  onCreated: (wr: WorkRequest) => void
}

function formatFileSize(bytes: number): string {
  return bytes >= 1 << 20
    ? `${(bytes / (1 << 20)).toFixed(1)} MB`
    : `${Math.max(1, Math.round(bytes / 1024))} KB`
}

const URGENCY_ACTIVE_CLASS: Record<WorkRequestUrgency, string> = {
  LOW: 'border-[var(--status-neutral-border)] bg-[var(--status-neutral-bg)] text-[var(--status-neutral-fg)]',
  MEDIUM: 'border-[var(--status-info-border)] bg-[var(--status-info-bg)] text-[var(--status-info-fg)]',
  HIGH: 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]',
  CRITICAL: 'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)]',
}

export function ReportDamageModal(props: ReportDamageModalProps) {
  if (!props.open) return null
  return <ReportDamageModalContent key={props.asset?.id ?? 'picker'} {...props} />
}

function ReportDamageModalContent({
  open,
  onOpenChange,
  token,
  asset,
  onCreated,
}: ReportDamageModalProps) {
  const { locale, t } = useT()
  const { toast } = useToast()
  const isMobile = useIsMobile()

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const localeRef = useRef(locale)
  useEffect(() => {
    localeRef.current = locale
  }, [locale])

  const formRef = useRef<HTMLFormElement>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const submitAbortRef = useRef<AbortController | null>(null)
  const nextPhotoIdRef = useRef(0)

  const assetInputId = useId()
  const assetErrId = useId()
  const titleInputId = useId()
  const titleErrId = useId()
  const urgencyErrId = useId()
  const descInputId = useId()
  const descErrId = useId()
  const photoErrId = useId()

  const [pickedAsset, setPickedAsset] = useState<ReportDamageAsset | null>(asset ?? null)
  const [assetQuery, setAssetQuery] = useState('')
  const [assetOptions, setAssetOptions] = useState<Asset[]>([])
  const [assetSearching, setAssetSearching] = useState(false)
  const [assetSearchError, setAssetSearchError] = useState<string | null>(null)

  const [title, setTitle] = useState('')
  const [urgency, setUrgency] = useState<WorkRequestUrgency>('MEDIUM')
  const [description, setDescription] = useState('')
  const [photos, setPhotos] = useState<PickedPhoto[]>([])

  const [assetError, setAssetError] = useState<string | null>(null)
  const [titleError, setTitleError] = useState<string | null>(null)
  const [urgencyError, setUrgencyError] = useState<string | null>(null)
  const [descriptionError, setDescriptionError] = useState<string | null>(null)
  const [photoError, setPhotoError] = useState<string | null>(null)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [uploadingPhotos, setUploadingPhotos] = useState(false)
  const [validationTick, setValidationTick] = useState(0)

  useEffect(() => {
    return () => {
      submitAbortRef.current?.abort()
    }
  }, [])

  // Focus first invalid field after validation fails.
  useEffect(() => {
    if (validationTick === 0) return
    const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
    firstInvalid?.focus()
  }, [validationTick])

  // Load/search assets when no fixed asset is provided.
  useEffect(() => {
    if (!open || asset || pickedAsset) return
    const ctrl = new AbortController()
    const delay = assetQuery.trim() ? 250 : 0
    const timer = setTimeout(() => {
      setAssetSearching(true)
      setAssetSearchError(null)
      assetApi
        .list(getToken(), { ...emptyFilter, q: assetQuery, sort: 'name' }, 0, ctrl.signal)
        .then((page) => {
          if (ctrl.signal.aborted) return
          setAssetOptions(page.items.filter((item) => item.status !== 'DIHAPUSKAN').slice(0, 8))
        })
        .catch((err: unknown) => {
          if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
          setAssetOptions([])
          setAssetSearchError(workRequestErrorMessage(err, localeRef.current))
        })
        .finally(() => {
          if (!ctrl.signal.aborted) setAssetSearching(false)
        })
    }, delay)

    return () => {
      clearTimeout(timer)
      ctrl.abort()
      setAssetSearching(false)
    }
  }, [open, asset, pickedAsset, assetQuery, getToken])

  const handleClose = useCallback(() => {
    if (submitting) return
    onOpenChange(false)
  }, [submitting, onOpenChange])

  const handlePickPhotos = (e: ChangeEvent<HTMLInputElement>) => {
    const incoming = Array.from(e.target.files ?? [])
    if (fileInputRef.current) fileInputRef.current.value = ''
    if (incoming.length === 0) return

    setPhotoError(null)
    const next = [...photos]

    for (const file of incoming) {
      if (next.length >= MAX_PHOTOS_PER_REQUEST) {
        setPhotoError(t('wr.report.photosMaxError'))
        break
      }
      const mime = resolvePhotoContentType(file)
      if (!ALLOWED_PHOTO_TYPES.includes(mime as (typeof ALLOWED_PHOTO_TYPES)[number])) {
        setPhotoError(t('wr.report.photosTypeError'))
        continue
      }
      if (file.size <= 0 || file.size > MAX_PHOTO_BYTES) {
        setPhotoError(t('wr.report.photosSizeError'))
        continue
      }
      next.push({ id: `photo-${++nextPhotoIdRef.current}`, file })
    }

    setPhotos(next)
  }

  const removePhoto = (id: string) => {
    setPhotos((cur) => cur.filter((item) => item.id !== id))
    setPhotoError(null)
  }

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (submitting) return

    const effectiveAsset = asset ?? pickedAsset
    const trimmedTitle = title.trim()

    let nextAssetError: string | null = null
    let nextTitleError: string | null = null

    if (!effectiveAsset) {
      nextAssetError = t('wr.report.assetRequired')
    }
    if (!trimmedTitle) {
      nextTitleError = t('wr.report.titleRequired')
    } else if (trimmedTitle.length > 200) {
      nextTitleError = t('wr.report.titleTooLong')
    }

    setAssetError(nextAssetError)
    setTitleError(nextTitleError)
    setUrgencyError(null)
    setDescriptionError(null)
    setSubmitError(null)

    if (nextAssetError || nextTitleError || !effectiveAsset) {
      setValidationTick((n) => n + 1)
      return
    }

    submitAbortRef.current?.abort()
    const ctrl = new AbortController()
    submitAbortRef.current = ctrl

    setSubmitting(true)
    try {
      const trimmedDesc = description.trim()
      const created = await workRequestApi.create(
        getToken(),
        {
          asset_id: effectiveAsset.id,
          title: trimmedTitle,
          urgency,
          ...(trimmedDesc ? { description: trimmedDesc } : {}),
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return

      const uploadedPhotos: WorkRequestPhoto[] = [...(created.photos ?? [])]
      let photoFailures = 0

      if (photos.length > 0) {
        setUploadingPhotos(true)
        for (const { file } of photos) {
          if (ctrl.signal.aborted) return
          try {
            const uploaded = await workRequestApi.uploadPhoto(
              getToken(),
              created.id,
              file,
              ctrl.signal,
            )
            if (ctrl.signal.aborted) return
            uploadedPhotos.push(uploaded)
          } catch (uploadErr) {
            if (
              ctrl.signal.aborted ||
              (uploadErr instanceof DOMException && uploadErr.name === 'AbortError')
            ) {
              return
            }
            photoFailures += 1
          }
        }
        setUploadingPhotos(false)
      }

      if (ctrl.signal.aborted) return

      const finalWr: WorkRequest = { ...created, photos: uploadedPhotos }

      if (photoFailures > 0) {
        toast({
          title: t('wr.report.partialPhotoTitle'),
          description: t('wr.report.successDescription', { requestNo: finalWr.request_no }),
          variant: 'warning',
        })
      } else {
        toast({
          title: t('wr.report.successTitle'),
          description: t('wr.report.successDescription', { requestNo: finalWr.request_no }),
          variant: 'success',
        })
      }

      onCreated(finalWr)
      onOpenChange(false)
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      const msg = workRequestErrorMessage(err, locale)
      if (err instanceof ApiError && err.status === 422 && err.code === 'validation_failed') {
        let mappedAny = false
        if (err.fields.asset_id) {
          setAssetError(workRequestFieldMessage('asset_id', err.fields.asset_id, locale) ?? msg)
          mappedAny = true
        }
        if (err.fields.title) {
          setTitleError(workRequestFieldMessage('title', err.fields.title, locale) ?? msg)
          mappedAny = true
        }
        if (err.fields.urgency) {
          setUrgencyError(workRequestFieldMessage('urgency', err.fields.urgency, locale) ?? msg)
          mappedAny = true
        }
        if (err.fields.description) {
          setDescriptionError(
            workRequestFieldMessage('description', err.fields.description, locale) ?? msg,
          )
          mappedAny = true
        }
        if (mappedAny) {
          setValidationTick((n) => n + 1)
        }
      }
      setSubmitError(msg)
      toast({
        title: t('wr.report.failTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      if (!ctrl.signal.aborted) {
        setUploadingPhotos(false)
        setSubmitting(false)
      }
    }
  }

  const effectiveAsset = asset ?? pickedAsset

  const formBody = (
    <form ref={formRef} noValidate onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
      {submitError && (
        <Alert variant="destructive">
          <AlertDescription>{submitError}</AlertDescription>
        </Alert>
      )}

      {/* Asset section */}
      <div className="space-y-1.5">
        {effectiveAsset ? (
          <span className={GROUP_LABEL_CLASS}>
            {t('wr.report.assetLabel')}
            {!asset && <FieldRequirement required />}
          </span>
        ) : (
          <Label htmlFor={assetInputId}>
            {t('wr.report.assetLabel')}
            {!asset && <FieldRequirement required />}
          </Label>
        )}
        {effectiveAsset ? (
          <div className="flex items-center justify-between gap-2 rounded-md border border-border bg-muted/40 px-3 py-2.5">
            <div className="min-w-0">
              <p className="font-mono text-xs text-muted-foreground tabular-nums">{effectiveAsset.asset_code}</p>
              <p className="truncate text-sm font-medium text-foreground">{effectiveAsset.name}</p>
            </div>
            {!asset && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="min-h-11 shrink-0 sm:min-h-8"
                disabled={submitting}
                aria-invalid={assetError ? 'true' : undefined}
                aria-describedby={assetError ? assetErrId : undefined}
                onClick={() => {
                  setPickedAsset(null)
                  setAssetError(null)
                }}
              >
                {t('wr.report.assetChange')}
              </Button>
            )}
          </div>
        ) : (
          <div className="space-y-2">
            <div className="relative">
              <Search
                className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
                aria-hidden="true"
              />
              <Input
                id={assetInputId}
                type="search"
                className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
                placeholder={t('wr.report.assetSearchPlaceholder')}
                value={assetQuery}
                disabled={submitting}
                aria-invalid={assetError ? 'true' : undefined}
                aria-describedby={assetError ? assetErrId : undefined}
                onChange={(e) => {
                  setAssetQuery(e.target.value)
                  if (assetError) setAssetError(null)
                }}
              />
            </div>
            {assetSearchError ? (
              <Alert variant="destructive">
                <AlertDescription>{assetSearchError}</AlertDescription>
              </Alert>
            ) : (
              <div className="max-h-40 overflow-y-auto rounded-md border border-border bg-card">
                {assetSearching ? (
                  <p className="px-3 py-2.5 text-sm text-muted-foreground">{t('wr.report.assetSearching')}</p>
                ) : assetOptions.length === 0 ? (
                  <p className="px-3 py-2.5 text-sm text-muted-foreground">{t('wr.report.assetNoResults')}</p>
                ) : (
                  <ul className="divide-y divide-border">
                    {assetOptions.map((item) => (
                      <li key={item.id}>
                        <button
                          type="button"
                          disabled={submitting}
                          className="flex min-h-11 w-full items-center justify-between gap-2 px-3 py-2 text-left text-sm transition-colors hover:bg-muted focus-visible:bg-muted focus-visible:outline-none"
                          onClick={() => {
                            setPickedAsset({ id: item.id, asset_code: item.asset_code, name: item.name })
                            setAssetError(null)
                          }}
                        >
                          <span className="min-w-0 truncate">
                            <span className="font-mono text-xs text-muted-foreground tabular-nums">{item.asset_code}</span>
                            {' · '}
                            <span className="font-medium text-foreground">{item.name}</span>
                          </span>
                          <span className="shrink-0 text-xs text-muted-foreground">{item.site.name}</span>
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
          </div>
        )}
        {assetError && (
          <p id={assetErrId} role="alert" className="text-sm text-destructive">
            {assetError}
          </p>
        )}
      </div>

      {/* Title */}
      <div className="space-y-1.5">
        <Label htmlFor={titleInputId}>
          {t('wr.report.titleLabel')}
          <FieldRequirement required />
        </Label>
        <Input
          id={titleInputId}
          type="text"
          maxLength={200}
          className="min-h-11 text-base sm:min-h-9 sm:text-sm"
          placeholder={t('wr.report.titlePlaceholder')}
          value={title}
          disabled={submitting}
          aria-invalid={titleError ? 'true' : undefined}
          aria-describedby={titleError ? titleErrId : undefined}
          onChange={(e) => {
            setTitle(e.target.value)
            if (titleError) setTitleError(null)
          }}
        />
        {titleError && (
          <p id={titleErrId} role="alert" className="text-sm text-destructive">
            {titleError}
          </p>
        )}
      </div>

      {/* Urgency */}
      <div className="space-y-1.5">
        <span className={GROUP_LABEL_CLASS}>{t('wr.report.urgencyLabel')}</span>
        <div
          className="grid grid-cols-2 gap-2 sm:grid-cols-4"
          role="group"
          aria-label={t('wr.report.urgencyLabel')}
          aria-describedby={urgencyError ? urgencyErrId : undefined}
        >
          {WORK_REQUEST_URGENCIES.map((level) => {
            const active = urgency === level
            return (
              <button
                key={level}
                type="button"
                disabled={submitting}
                aria-pressed={active}
                aria-invalid={urgencyError && active ? 'true' : undefined}
                onClick={() => {
                  setUrgency(level)
                  if (urgencyError) setUrgencyError(null)
                }}
                className={cn(
                  'flex min-h-11 items-center justify-center rounded-md border px-3 py-2 text-sm font-medium transition-colors outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50',
                  active
                    ? URGENCY_ACTIVE_CLASS[level]
                    : 'border-border bg-card text-foreground hover:bg-muted',
                )}
              >
                {formatUrgency(level, locale)}
              </button>
            )
          })}
        </div>
        {urgencyError && (
          <p id={urgencyErrId} role="alert" className="text-sm text-destructive">
            {urgencyError}
          </p>
        )}
      </div>

      {/* Description */}
      <div className="space-y-1.5">
        <Label htmlFor={descInputId}>
          {t('wr.report.descriptionLabel')}
          <FieldRequirement />
        </Label>
        <Textarea
          id={descInputId}
          rows={3}
          maxLength={4000}
          className="text-base sm:text-sm"
          placeholder={t('wr.report.descriptionPlaceholder')}
          value={description}
          disabled={submitting}
          aria-invalid={descriptionError ? 'true' : undefined}
          aria-describedby={descriptionError ? descErrId : undefined}
          onChange={(e) => {
            setDescription(e.target.value)
            if (descriptionError) setDescriptionError(null)
          }}
        />
        {descriptionError && (
          <p id={descErrId} role="alert" className="text-sm text-destructive">
            {descriptionError}
          </p>
        )}
      </div>

      {/* Photos */}
      <div className="space-y-2">
        <div className="flex items-center justify-between gap-2">
          <span className={GROUP_LABEL_CLASS}>
            {t('wr.report.photosLabel')}
            <FieldRequirement />
          </span>
          <span className="font-mono text-xs text-muted-foreground tabular-nums">
            {photos.length}/{MAX_PHOTOS_PER_REQUEST}
          </span>
        </div>
        <p className="text-xs text-muted-foreground">{t('wr.report.photosHint')}</p>
        <input
          ref={fileInputRef}
          type="file"
          accept="image/jpeg,image/png,image/webp"
          capture="environment"
          multiple
          className="sr-only"
          aria-label={t('wr.report.photosPick')}
          onChange={handlePickPhotos}
        />
        <Button
          type="button"
          variant="outline"
          className="min-h-11 w-full sm:min-h-9 sm:w-auto"
          disabled={submitting || photos.length >= MAX_PHOTOS_PER_REQUEST}
          aria-describedby={photoError ? photoErrId : undefined}
          onClick={() => fileInputRef.current?.click()}
        >
          <Camera className="size-4" aria-hidden="true" />
          {t('wr.report.photosPick')}
        </Button>

        {photoError && (
          <p id={photoErrId} role="alert" className="text-sm text-destructive">
            {photoError}
          </p>
        )}

        {photos.length > 0 && (
          <ul className="divide-y divide-border rounded-md border border-border bg-card">
            {photos.map((item) => (
              <li key={item.id} className="flex items-center justify-between gap-2 px-3 py-1.5 text-sm">
                <div className="min-w-0">
                  <p className="truncate font-medium text-foreground">{item.file.name}</p>
                  <p className="font-mono text-xs text-muted-foreground tabular-nums">{formatFileSize(item.file.size)}</p>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  className="min-h-11 min-w-11 shrink-0 sm:min-h-8 sm:min-w-8"
                  disabled={submitting}
                  aria-label={t('wr.report.photosRemoveAria', { name: item.file.name })}
                  onClick={() => removePhoto(item.id)}
                >
                  <X className="size-4" aria-hidden="true" />
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {/* Action footer */}
      {isMobile ? (
        <div className="sticky -bottom-3 z-10 -mx-3 -mb-3 flex gap-2 border-t border-border bg-card px-3 py-3">
          <Button
            type="button"
            variant="outline"
            className="min-h-11 flex-1"
            disabled={submitting}
            onClick={handleClose}
          >
            {t('common.cancel')}
          </Button>
          <Button type="submit" className="min-h-11 flex-1" disabled={submitting}>
            {uploadingPhotos
              ? t('wr.report.uploadingPhotos')
              : submitting
                ? t('wr.report.submitting')
                : t('wr.report.submit')}
          </Button>
        </div>
      ) : (
        <DialogFooter className="pt-2">
          <Button type="button" variant="outline" disabled={submitting} onClick={handleClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" disabled={submitting}>
            {uploadingPhotos
              ? t('wr.report.uploadingPhotos')
              : submitting
                ? t('wr.report.submitting')
                : t('wr.report.submit')}
          </Button>
        </DialogFooter>
      )}
    </form>
  )

  if (isMobile) {
    return (
      <BottomSheet open={open} title={t('wr.report.title')} onClose={handleClose}>
        {formBody}
      </BottomSheet>
    )
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) handleClose()
      }}
    >
      <DialogContent
        className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl"
        onInteractOutside={(e) => {
          if (submitting) e.preventDefault()
        }}
        onEscapeKeyDown={(e) => {
          if (submitting) e.preventDefault()
        }}
      >
        <DialogHeader>
          <DialogTitle>{t('wr.report.title')}</DialogTitle>
          <DialogDescription>{t('wr.report.description')}</DialogDescription>
        </DialogHeader>
        {formBody}
      </DialogContent>
    </Dialog>
  )
}
