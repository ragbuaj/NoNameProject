import { useEffect, useRef, useState } from 'react'
import { AlertCircle } from 'lucide-react'

import { accessApi, type User } from '@/access/api'
import { categoryApi, type Category } from '@/categories/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DatePicker } from '@/components/ui/date-picker'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { locationApi, type Location } from '@/locations/api'
import { ApiError, orgApi, type Site } from '@/org/api'

import {
  stocktakeApi,
  stocktakeErrorMessage,
  type CreateStocktakeInput,
  type StocktakeDetail,
} from './api'

const NONE_VALUE = '__none__'

interface StocktakeFormModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  onCreated: (created: StocktakeDetail) => void
}

export function StocktakeFormModal({
  open,
  onOpenChange,
  token,
  onCreated,
}: StocktakeFormModalProps) {
  if (!open) return null
  return (
    <StocktakeFormModalInner
      onOpenChange={onOpenChange}
      token={token}
      onCreated={onCreated}
    />
  )
}

function StocktakeFormModalInner({
  onOpenChange,
  token,
  onCreated,
}: Omit<StocktakeFormModalProps, 'open'>) {
  const { locale, t } = useT()
  const { toast } = useToast()

  const [sitesState, setSitesState] = useState<{ loaded: boolean; items: Site[] }>({
    loaded: false,
    items: [],
  })
  const [locationsState, setLocationsState] = useState<{ forSiteId: string; items: Location[] }>({
    forSiteId: '',
    items: [],
  })
  const [categories, setCategories] = useState<Category[]>([])
  const [users, setUsers] = useState<User[]>([])

  const [title, setTitle] = useState('')
  const [siteId, setSiteId] = useState('')
  const [locationId, setLocationId] = useState('')
  const [categoryId, setCategoryId] = useState('')
  const [periodStart, setPeriodStart] = useState('')
  const [periodEnd, setPeriodEnd] = useState('')
  const [assigneeIds, setAssigneeIds] = useState<string[]>([])
  const [notes, setNotes] = useState('')

  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const formRef = useRef<HTMLFormElement>(null)

  // Load sites, categories, and optional users on mount
  useEffect(() => {
    const ctrl = new AbortController()

    orgApi
      .listCompanies(token, ctrl.signal)
      .then(async (companies) => {
        const activeCompanies = companies.filter((c) => c.is_active)
        const siteLists = await Promise.all(
          activeCompanies.map((c) => orgApi.listSites(token, c.id, ctrl.signal).catch(() => [])),
        )
        const allSites = siteLists
          .flat()
          .filter((s) => s.is_active)
          .sort((a, b) => a.name.localeCompare(b.name))
        if (!ctrl.signal.aborted) setSitesState({ loaded: true, items: allSites })
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) setSitesState({ loaded: true, items: [] })
      })

    categoryApi
      .list(token, ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) {
          setCategories(list.filter((c) => c.is_active).sort((a, b) => a.name.localeCompare(b.name)))
        }
      })
      .catch(() => {
        // Optional filter data; ignore if caller lacks access.
      })

    accessApi
      .listUsers(token, ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) {
          setUsers(
            list
              .filter((u) => u.status === 'ACTIVE' || !u.status)
              .sort((a, b) => a.display_name.localeCompare(b.display_name)),
          )
        }
      })
      .catch(() => {
        // Users endpoint may be restricted to role.manage; keep assignees gracefully optional.
      })

    return () => ctrl.abort()
  }, [token])

  // Load locations when site changes
  useEffect(() => {
    if (!siteId) return
    const ctrl = new AbortController()
    locationApi
      .list(token, siteId, ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) {
          setLocationsState({
            forSiteId: siteId,
            items: list.filter((l) => l.is_active).sort((a, b) => a.name.localeCompare(b.name)),
          })
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) setLocationsState({ forSiteId: siteId, items: [] })
      })
    return () => ctrl.abort()
  }, [token, siteId])

  const sites = sitesState.items
  const sitesLoading = !sitesState.loaded
  const locations = siteId && locationsState.forSiteId === siteId ? locationsState.items : []
  const locationsLoading = Boolean(siteId && locationsState.forSiteId !== siteId)

  const clearError = (...keys: string[]) => {
    setFormError('')
    setFieldErrors((prev) => {
      let changed = false
      const next = { ...prev }
      for (const k of keys) {
        if (k in next) {
          delete next[k]
          changed = true
        }
      }
      return changed ? next : prev
    })
  }

  const handleSiteChange = (nextSiteId: string) => {
    setSiteId(nextSiteId)
    setLocationId('')
    clearError('site_id', 'location_id')
  }

  const toggleAssignee = (userId: string) => {
    setAssigneeIds((prev) =>
      prev.includes(userId) ? prev.filter((id) => id !== userId) : [...prev, userId],
    )
  }

  const validate = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    if (!title.trim()) {
      errs.title = t('stocktakes.form.errTitleRequired')
    }
    if (!siteId) {
      errs.site_id = t('stocktakes.form.errSiteRequired')
    }
    if (!periodStart) {
      errs.period_start = t('stocktakes.form.errPeriodStartRequired')
    }
    if (!periodEnd) {
      errs.period_end = t('stocktakes.form.errPeriodEndRequired')
    } else if (periodStart && periodEnd < periodStart) {
      errs.period_end = t('stocktakes.form.errPeriodOrder')
    }
    return errs
  }

  const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const errs = validate()
    setFieldErrors(errs)
    if (Object.keys(errs).length > 0) {
      setFormError(t('stocktakes.form.validationSummary'))
      const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
      firstInvalid?.focus()
      return
    }

    const payload: CreateStocktakeInput = {
      title: title.trim(),
      site_id: siteId,
      location_id: locationId || null,
      category_id: categoryId || null,
      period_start: periodStart,
      period_end: periodEnd,
      notes: notes.trim() || undefined,
      assignee_user_ids: assigneeIds.length > 0 ? assigneeIds : undefined,
    }

    setSubmitting(true)
    setFormError('')
    try {
      const created = await stocktakeApi.create(token, payload)
      toast({
        title: t('stocktakes.toast.createdTitle'),
        description: t('stocktakes.toast.createdDesc', { code: created.session_no }),
        variant: 'success',
      })
      onCreated(created)
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && Object.keys(err.fields).length > 0) {
        const mapped: Record<string, string> = {}
        for (const [k, code] of Object.entries(err.fields)) {
          if (!code) continue
          if (k === 'title' && code === 'required') {
            mapped.title = t('stocktakes.form.errTitleRequired')
          } else if (k === 'site_id' && code === 'required') {
            mapped.site_id = t('stocktakes.form.errSiteRequired')
          } else if (k === 'period_start' && code === 'required') {
            mapped.period_start = t('stocktakes.form.errPeriodStartRequired')
          } else if (k === 'period_end' && code === 'required') {
            mapped.period_end = t('stocktakes.form.errPeriodEndRequired')
          } else if (k === 'period_end' && code === 'before_start') {
            mapped.period_end = t('stocktakes.form.errPeriodOrder')
          } else {
            mapped[k] = code.replaceAll('_', ' ')
          }
        }
        setFieldErrors(mapped)
        setFormError(t('stocktakes.form.validationSummary'))
      } else {
        const msg = stocktakeErrorMessage(err, locale)
        setFormError(msg)
        toast({
          title: t('stocktakes.toast.createFailTitle'),
          description: msg,
          variant: 'danger',
        })
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open onOpenChange={(next) => (!submitting ? onOpenChange(next) : undefined)}>
      <DialogContent className="flex max-h-[90vh] flex-col overflow-hidden sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t('stocktakes.form.title')}</DialogTitle>
          <DialogDescription>{t('stocktakes.form.subtitle')}</DialogDescription>
        </DialogHeader>

        <form
          ref={formRef}
          noValidate
          onSubmit={handleSubmit}
          aria-label={t('stocktakes.form.title')}
          className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden"
        >
          <div className="flex-1 space-y-4 overflow-y-auto pr-1">
            {formError && (
              <Alert variant="destructive">
                <AlertCircle className="size-4" aria-hidden="true" />
                <AlertDescription>{formError}</AlertDescription>
              </Alert>
            )}

            {/* Session Title */}
            <div className="space-y-1.5">
              <Label htmlFor="stocktake-title">
                {t('stocktakes.form.sessionTitle')}
                <FieldRequirement required />
              </Label>
              <Input
                id="stocktake-title"
                value={title}
                onChange={(e) => {
                  setTitle(e.target.value)
                  clearError('title')
                }}
                placeholder={t('stocktakes.form.sessionTitlePlaceholder')}
                aria-invalid={Boolean(fieldErrors.title)}
                aria-describedby={fieldErrors.title ? 'stocktake-title-err' : undefined}
                className="min-h-11 text-base sm:min-h-9 sm:text-sm"
              />
              {fieldErrors.title && (
                <p id="stocktake-title-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.title}
                </p>
              )}
            </div>

            {/* Site & Location */}
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="stocktake-site">
                  {t('stocktakes.form.site')}
                  <FieldRequirement required />
                </Label>
                <Select value={siteId} onValueChange={handleSiteChange} disabled={sitesLoading}>
                  <SelectTrigger
                    id="stocktake-site"
                    className="min-h-11 w-full sm:min-h-9"
                    aria-invalid={Boolean(fieldErrors.site_id)}
                    aria-describedby={fieldErrors.site_id ? 'stocktake-site-err' : undefined}
                  >
                    <SelectValue
                      placeholder={
                        sitesLoading
                          ? t('stocktakes.form.siteLoading')
                          : sites.length === 0
                            ? t('stocktakes.form.siteEmpty')
                            : t('stocktakes.form.sitePlaceholder')
                      }
                    />
                  </SelectTrigger>
                  <SelectContent>
                    {sites.map((site) => (
                      <SelectItem key={site.id} value={site.id}>
                        {site.code} · {site.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {fieldErrors.site_id && (
                  <p id="stocktake-site-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.site_id}
                  </p>
                )}
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="stocktake-location">
                  {t('stocktakes.form.location')}
                  <FieldRequirement />
                </Label>
                <Select
                  value={locationId || NONE_VALUE}
                  onValueChange={(v) => {
                    setLocationId(v === NONE_VALUE ? '' : v)
                    clearError('location_id')
                  }}
                  disabled={!siteId || locationsLoading}
                >
                  <SelectTrigger id="stocktake-location" className="min-h-11 w-full sm:min-h-9">
                    <SelectValue placeholder={t('stocktakes.form.locationPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE_VALUE}>
                      {t('stocktakes.form.locationPlaceholder')}
                    </SelectItem>
                    {locations.map((loc) => (
                      <SelectItem key={loc.id} value={loc.id}>
                        {loc.code} · {loc.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            {/* Category */}
            <div className="space-y-1.5">
              <Label htmlFor="stocktake-category">
                {t('stocktakes.form.category')}
                <FieldRequirement />
              </Label>
              <Select
                value={categoryId || NONE_VALUE}
                onValueChange={(v) => {
                  setCategoryId(v === NONE_VALUE ? '' : v)
                  clearError('category_id')
                }}
              >
                <SelectTrigger id="stocktake-category" className="min-h-11 w-full sm:min-h-9">
                  <SelectValue placeholder={t('stocktakes.form.categoryPlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE_VALUE}>
                    {t('stocktakes.form.categoryPlaceholder')}
                  </SelectItem>
                  {categories.map((cat) => (
                    <SelectItem key={cat.id} value={cat.id}>
                      {cat.code} · {cat.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {/* Period Start & End */}
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="stocktake-period-start">
                  {t('stocktakes.form.periodStart')}
                  <FieldRequirement required />
                </Label>
                <DatePicker
                  id="stocktake-period-start"
                  value={periodStart}
                  onChange={(v) => {
                    setPeriodStart(v)
                    clearError('period_start', 'period_end')
                  }}
                  placeholder={t('stocktakes.form.periodPlaceholder')}
                  ariaLabel={t('stocktakes.form.periodStart')}
                  aria-invalid={Boolean(fieldErrors.period_start)}
                  aria-describedby={fieldErrors.period_start ? 'stocktake-start-err' : undefined}
                  className="min-h-11 sm:min-h-9"
                />
                {fieldErrors.period_start && (
                  <p id="stocktake-start-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.period_start}
                  </p>
                )}
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="stocktake-period-end">
                  {t('stocktakes.form.periodEnd')}
                  <FieldRequirement required />
                </Label>
                <DatePicker
                  id="stocktake-period-end"
                  value={periodEnd}
                  onChange={(v) => {
                    setPeriodEnd(v)
                    clearError('period_end')
                  }}
                  minDate={periodStart || undefined}
                  placeholder={t('stocktakes.form.periodPlaceholder')}
                  ariaLabel={t('stocktakes.form.periodEnd')}
                  aria-invalid={Boolean(fieldErrors.period_end)}
                  aria-describedby={fieldErrors.period_end ? 'stocktake-end-err' : undefined}
                  className="min-h-11 sm:min-h-9"
                />
                {fieldErrors.period_end && (
                  <p id="stocktake-end-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.period_end}
                  </p>
                )}
              </div>
            </div>

            {/* Assignees checklist (shown when user directory is accessible) */}
            {users.length > 0 && (
              <div className="space-y-1.5">
                <Label>
                  {t('stocktakes.form.assignees')}
                  <FieldRequirement />
                </Label>
                <p className="text-xs text-muted-foreground">
                  {t('stocktakes.form.assigneesHint')}
                </p>
                <div className="max-h-40 space-y-1.5 overflow-y-auto rounded-md border border-border bg-muted/20 p-2.5">
                  {users.map((u) => {
                    const checked = assigneeIds.includes(u.id)
                    return (
                      <label
                        key={u.id}
                        className="flex min-h-9 cursor-pointer items-center gap-2.5 rounded-sm px-2 py-1 hover:bg-muted/60"
                      >
                        <Checkbox
                          checked={checked}
                          onCheckedChange={() => toggleAssignee(u.id)}
                          aria-label={u.display_name}
                        />
                        <span className="min-w-0 flex-1 text-xs">
                          <span className="font-medium text-foreground">{u.display_name}</span>
                          {u.email && (
                            <span className="ml-1.5 text-muted-foreground">({u.email})</span>
                          )}
                        </span>
                      </label>
                    )
                  })}
                </div>
              </div>
            )}

            {/* Notes */}
            <div className="space-y-1.5">
              <Label htmlFor="stocktake-notes">
                {t('stocktakes.form.notes')}
                <FieldRequirement />
              </Label>
              <Textarea
                id="stocktake-notes"
                rows={3}
                value={notes}
                onChange={(e) => setNotes(e.target.value)}
                placeholder={t('stocktakes.form.notesPlaceholder')}
              />
            </div>
          </div>

          <DialogFooter className="gap-2 border-t border-border pt-3">
            <Button
              type="button"
              variant="outline"
              disabled={submitting}
              onClick={() => onOpenChange(false)}
              className="min-h-11 sm:min-h-9"
            >
              {t('common.cancel')}
            </Button>
            <Button type="submit" disabled={submitting} className="min-h-11 sm:min-h-9">
              {submitting ? t('stocktakes.form.submitting') : t('stocktakes.form.submit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
