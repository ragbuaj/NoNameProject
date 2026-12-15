import { useEffect, useMemo, useRef, useState } from 'react'
import { AlertCircle, Layers, Search } from 'lucide-react'

import { statusLabels, type Asset, type AssetPage } from '@/assets/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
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
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { employeeApi, type Employee } from '@/employees/api'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { locationApi, type Location } from '@/locations/api'
import { ApiError, call, orgApi, type Department, type Site } from '@/org/api'

import {
  transferApi,
  transferErrorMessage,
  type CreateTransferInput,
  type TransferDetail,
} from './api'

const KEEP_VALUE = '__keep__'
const INELIGIBLE_ASSET_STATUSES = new Set(['HILANG', 'DIHAPUSKAN', 'DIPINJAM'])

interface TransferFormModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  onCreated: (created: TransferDetail) => void
}

function formatAssetStatus(status: string): string {
  return statusLabels[status] ?? status.replaceAll('_', ' ')
}

export function TransferFormModal({
  open,
  onOpenChange,
  token,
  onCreated,
}: TransferFormModalProps) {
  if (!open) return null
  return (
    <TransferFormModalInner
      onOpenChange={onOpenChange}
      token={token}
      onCreated={onCreated}
    />
  )
}

function TransferFormModalInner({
  onOpenChange,
  token,
  onCreated,
}: Omit<TransferFormModalProps, 'open'>) {
  const { locale, t } = useT()
  const { toast } = useToast()

  const [sitesState, setSitesState] = useState<{ loaded: boolean; items: Site[] }>({
    loaded: false,
    items: [],
  })

  const [originSiteId, setOriginSiteId] = useState('')
  const [originData, setOriginData] = useState<{
    forSiteId: string
    assets: Asset[]
    departments: Department[]
    employees: Employee[]
  }>({ forSiteId: '', assets: [], departments: [], employees: [] })
  const [assetSearch, setAssetSearch] = useState('')
  const [selectedAssetIds, setSelectedAssetIds] = useState<string[]>([])

  const [destSiteId, setDestSiteId] = useState('')
  const [locationsState, setLocationsState] = useState<{ forSiteId: string; items: Location[] }>({
    forSiteId: '',
    items: [],
  })
  const [destLocationId, setDestLocationId] = useState('')

  const [destDepartmentId, setDestDepartmentId] = useState('')
  const [destCustodianId, setDestCustodianId] = useState('')

  const [reason, setReason] = useState('')
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const formRef = useRef<HTMLFormElement>(null)

  const sites = sitesState.items
  const sitesLoading = !sitesState.loaded

  // Load all active sites across accessible companies on mount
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
    return () => ctrl.abort()
  }, [token])

  const originSite = useMemo(
    () => sites.find((s) => s.id === originSiteId) ?? null,
    [sites, originSiteId],
  )

  const destinationSites = useMemo(() => {
    if (!originSite) return []
    return sites.filter((s) => s.company_id === originSite.company_id && s.id !== originSite.id)
  }, [sites, originSite])

  const assets = useMemo(
    () => (originSite && originData.forSiteId === originSite.id ? originData.assets : []),
    [originSite, originData],
  )
  const departments = useMemo(
    () => (originSite && originData.forSiteId === originSite.id ? originData.departments : []),
    [originSite, originData],
  )
  const employees = useMemo(
    () => (originSite && originData.forSiteId === originSite.id ? originData.employees : []),
    [originSite, originData],
  )
  const assetsLoading = Boolean(originSite && originData.forSiteId !== originSite.id)

  // Load eligible root assets + company departments & employees when origin site changes
  useEffect(() => {
    if (!originSite) return
    const ctrl = new AbortController()
    const targetSiteId = originSite.id

    const qs = new URLSearchParams({
      site_id: targetSiteId,
      roots: 'true',
      limit: '100',
    })

    Promise.all([
      call<AssetPage>(token, 'GET', `/api/v1/assets?${qs.toString()}`, undefined, ctrl.signal),
      orgApi.listDepartments(token, originSite.company_id, ctrl.signal).catch(() => []),
      employeeApi
        .list(token, { companyId: originSite.company_id, active: 'true', query: '' }, null, ctrl.signal)
        .then((p) => p.items)
        .catch(() => []),
    ])
      .then(([assetPage, depts, emps]) => {
        if (ctrl.signal.aborted) return
        const eligible = assetPage.items.filter((a) => !INELIGIBLE_ASSET_STATUSES.has(a.status))
        setOriginData({
          forSiteId: targetSiteId,
          assets: eligible,
          departments: depts.filter((d) => d.is_active),
          employees: emps.filter((e) => e.is_active),
        })
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) {
          setOriginData({ forSiteId: targetSiteId, assets: [], departments: [], employees: [] })
        }
      })

    return () => ctrl.abort()
  }, [originSite, token])

  const locations = useMemo(
    () => (destSiteId && locationsState.forSiteId === destSiteId ? locationsState.items : []),
    [destSiteId, locationsState],
  )
  const locationsLoading = Boolean(destSiteId && locationsState.forSiteId !== destSiteId)

  // Load locations for destination site
  useEffect(() => {
    if (!destSiteId) return
    const ctrl = new AbortController()
    const targetDestSiteId = destSiteId
    locationApi
      .list(token, targetDestSiteId, ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) {
          setLocationsState({
            forSiteId: targetDestSiteId,
            items: list.filter((loc) => loc.is_active),
          })
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) {
          setLocationsState({ forSiteId: targetDestSiteId, items: [] })
        }
      })
    return () => ctrl.abort()
  }, [destSiteId, token])

  const filteredAssets = useMemo(() => {
    const q = assetSearch.trim().toLowerCase()
    if (!q) return assets
    return assets.filter(
      (a) =>
        a.asset_code.toLowerCase().includes(q) ||
        a.name.toLowerCase().includes(q) ||
        a.location.name.toLowerCase().includes(q),
    )
  }, [assets, assetSearch])

  const selectedSet = useMemo(() => new Set(selectedAssetIds), [selectedAssetIds])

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

  const handleOriginSiteChange = (nextSiteId: string) => {
    setOriginSiteId(nextSiteId)
    setSelectedAssetIds([])
    setAssetSearch('')
    setDestSiteId('')
    setDestLocationId('')
    setDestDepartmentId('')
    setDestCustodianId('')
    clearError('origin_site_id', 'lines', 'to_site_id', 'to_location_id')
  }

  const handleDestSiteChange = (nextSiteId: string) => {
    setDestSiteId(nextSiteId)
    setDestLocationId('')
    clearError('to_site_id', 'to_location_id')
  }

  const toggleAsset = (assetId: string) => {
    setSelectedAssetIds((prev) =>
      prev.includes(assetId) ? prev.filter((id) => id !== assetId) : [...prev, assetId],
    )
    clearError('lines')
  }

  const validate = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    if (!originSiteId) {
      errs.origin_site_id = t('transfers.form.errOriginSiteRequired')
    }
    if (selectedAssetIds.length === 0) {
      errs.lines = t('transfers.form.errAssetsRequired')
    }
    if (!destSiteId) {
      errs.to_site_id = t('transfers.form.errDestSiteRequired')
    } else if (destSiteId === originSiteId) {
      errs.to_site_id = t('transfers.form.errSameSite')
    }
    if (!destLocationId) {
      errs.to_location_id = t('transfers.form.errDestLocationRequired')
    }
    if (!reason.trim()) {
      errs.reason = t('transfers.form.errReasonRequired')
    }
    return errs
  }

  const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const errs = validate()
    setFieldErrors(errs)
    if (Object.keys(errs).length > 0) {
      setFormError(t('transfers.form.validationSummary'))
      const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
      firstInvalid?.focus()
      return
    }

    const payload: CreateTransferInput = {
      to_site_id: destSiteId,
      to_location_id: destLocationId,
      to_department_id: destDepartmentId || null,
      to_custodian_employee_id: destCustodianId || null,
      reason: reason.trim(),
      lines: selectedAssetIds.map((asset_id) => ({ asset_id })),
    }

    setSubmitting(true)
    setFormError('')
    try {
      const created = await transferApi.create(token, payload)
      toast({
        title: t('transfers.toast.createdTitle'),
        description: t('transfers.toast.createdDesc', { code: created.transfer_no }),
        variant: 'success',
      })
      onCreated(created)
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && Object.keys(err.fields).length > 0) {
        const mapped: Record<string, string> = {}
        for (const [k, code] of Object.entries(err.fields)) {
          if (!code) continue
          if (k === 'to_site_id' && code === 'same_site') {
            mapped.to_site_id = t('transfers.form.errSameSite')
          } else if (k.startsWith('lines')) {
            mapped.lines =
              locale === 'en'
                ? 'One or more selected assets are not eligible for transfer.'
                : 'Salah satu atau beberapa aset yang dipilih tidak memenuhi syarat mutasi.'
          } else {
            mapped[k] = code.replaceAll('_', ' ')
          }
        }
        setFieldErrors(mapped)
        setFormError(t('transfers.form.validationSummary'))
      } else {
        const msg = transferErrorMessage(err, locale)
        setFormError(msg)
        toast({
          title: t('transfers.toast.createFailTitle'),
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
          <DialogTitle>{t('transfers.form.title')}</DialogTitle>
          <DialogDescription>{t('transfers.form.subtitle')}</DialogDescription>
        </DialogHeader>

        <form
          ref={formRef}
          noValidate
          onSubmit={handleSubmit}
          aria-label={t('transfers.form.title')}
          className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden"
        >
          <div className="flex-1 space-y-5 overflow-y-auto pr-1">
            {formError && (
              <Alert variant="destructive">
                <AlertCircle className="size-4" aria-hidden="true" />
                <AlertDescription>{formError}</AlertDescription>
              </Alert>
            )}

            {/* Origin Site */}
            <div className="space-y-1.5">
              <Label htmlFor="transfer-origin-site">
                {t('transfers.form.originSite')}
                <FieldRequirement required />
              </Label>
              <Select
                value={originSiteId}
                onValueChange={handleOriginSiteChange}
                disabled={sitesLoading}
              >
                <SelectTrigger
                  id="transfer-origin-site"
                  className="min-h-11 w-full sm:min-h-9"
                  aria-invalid={Boolean(fieldErrors.origin_site_id)}
                  aria-describedby={fieldErrors.origin_site_id ? 'transfer-origin-site-err' : undefined}
                >
                  <SelectValue placeholder={t('transfers.form.originSitePlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  {sites.map((s) => (
                    <SelectItem key={s.id} value={s.id}>
                      {s.code ? `${s.code} — ${s.name}` : s.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {fieldErrors.origin_site_id && (
                <p id="transfer-origin-site-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.origin_site_id}
                </p>
              )}
            </div>

            {/* Eligible Root Assets Multi-Select */}
            <div className="space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Label htmlFor="transfer-asset-search">
                  {t('transfers.form.assets')}
                  <FieldRequirement required />
                </Label>
                {selectedAssetIds.length > 0 && (
                  <Badge variant="accent">
                    {t('transfers.form.assetsSelectedCount', { count: selectedAssetIds.length })}
                  </Badge>
                )}
              </div>
              <p className="text-xs text-muted-foreground">{t('transfers.form.assetsHint')}</p>

              {originSiteId && (
                <div className="relative">
                  <Search
                    className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
                    aria-hidden="true"
                  />
                  <Input
                    id="transfer-asset-search"
                    type="search"
                    value={assetSearch}
                    onChange={(e) => setAssetSearch(e.target.value)}
                    placeholder={t('transfers.form.assetsSearchPlaceholder')}
                    className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
                  />
                </div>
              )}

              <div
                role="group"
                aria-label={t('transfers.form.assets')}
                aria-invalid={Boolean(fieldErrors.lines)}
                aria-describedby={fieldErrors.lines ? 'transfer-assets-err' : undefined}
                className={cn(
                  'max-h-56 overflow-y-auto rounded-md border bg-card',
                  fieldErrors.lines ? 'border-destructive' : 'border-border',
                )}
              >
                {!originSiteId ? (
                  <p className="px-3 py-6 text-center text-xs text-muted-foreground">
                    {t('transfers.form.assetsSelectOriginFirst')}
                  </p>
                ) : assetsLoading ? (
                  <div className="space-y-2 p-3" role="status" aria-label={t('transfers.form.assetsLoading')}>
                    <Skeleton className="h-10 w-full" />
                    <Skeleton className="h-10 w-full" />
                  </div>
                ) : filteredAssets.length === 0 ? (
                  <p className="px-3 py-6 text-center text-xs text-muted-foreground">
                    {t('transfers.form.assetsEmpty')}
                  </p>
                ) : (
                  <ul className="divide-y divide-[var(--border-subtle)]">
                    {filteredAssets.map((asset) => {
                      const checked = selectedSet.has(asset.id)
                      const checkboxId = `transfer-asset-${asset.id}`
                      return (
                        <li key={asset.id}>
                          <label
                            htmlFor={checkboxId}
                            className={cn(
                              'flex min-h-11 cursor-pointer items-start gap-3 px-3 py-2.5 transition-colors hover:bg-muted/50',
                              checked && 'bg-[var(--accent)]/40',
                            )}
                          >
                            <Checkbox
                              id={checkboxId}
                              checked={checked}
                              onCheckedChange={() => toggleAsset(asset.id)}
                              className="mt-0.5"
                            />
                            <div className="min-w-0 flex-1 space-y-0.5">
                              <div className="flex flex-wrap items-center gap-1.5">
                                <span className="font-mono text-xs font-semibold text-foreground tabular-nums">
                                  {asset.asset_code}
                                </span>
                                <span className="truncate text-sm font-medium text-foreground">
                                  {asset.name}
                                </span>
                              </div>
                              <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                                <span>{asset.location.name}</span>
                                <span aria-hidden="true">·</span>
                                <Badge variant="neutral" className="px-1.5 py-0 text-[11px]">
                                  {formatAssetStatus(asset.status)}
                                </Badge>
                                {asset.component_count > 0 && (
                                  <Badge variant="info" className="px-1.5 py-0 text-[11px]">
                                    <Layers className="size-3" aria-hidden="true" />
                                    {t('transfers.detail.componentsBadge', {
                                      count: asset.component_count,
                                    })}
                                  </Badge>
                                )}
                              </div>
                            </div>
                          </label>
                        </li>
                      )
                    })}
                  </ul>
                )}
              </div>
              {fieldErrors.lines && (
                <p id="transfer-assets-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.lines}
                </p>
              )}
            </div>

            {/* Destination Site & Location */}
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="transfer-dest-site">
                  {t('transfers.form.destSite')}
                  <FieldRequirement required />
                </Label>
                <Select
                  value={destSiteId}
                  onValueChange={handleDestSiteChange}
                  disabled={!originSiteId || destinationSites.length === 0}
                >
                  <SelectTrigger
                    id="transfer-dest-site"
                    className="min-h-11 w-full sm:min-h-9"
                    aria-invalid={Boolean(fieldErrors.to_site_id)}
                    aria-describedby={fieldErrors.to_site_id ? 'transfer-dest-site-err' : undefined}
                  >
                    <SelectValue
                      placeholder={
                        originSiteId && destinationSites.length === 0
                          ? t('transfers.form.destSiteEmpty')
                          : t('transfers.form.destSitePlaceholder')
                      }
                    />
                  </SelectTrigger>
                  <SelectContent>
                    {destinationSites.map((s) => (
                      <SelectItem key={s.id} value={s.id}>
                        {s.code ? `${s.code} — ${s.name}` : s.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {fieldErrors.to_site_id && (
                  <p id="transfer-dest-site-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.to_site_id}
                  </p>
                )}
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="transfer-dest-location">
                  {t('transfers.form.destLocation')}
                  <FieldRequirement required />
                </Label>
                <Select
                  value={destLocationId}
                  onValueChange={(v) => {
                    setDestLocationId(v)
                    clearError('to_location_id')
                  }}
                  disabled={!destSiteId || locationsLoading || locations.length === 0}
                >
                  <SelectTrigger
                    id="transfer-dest-location"
                    className="min-h-11 w-full sm:min-h-9"
                    aria-invalid={Boolean(fieldErrors.to_location_id)}
                    aria-describedby={
                      fieldErrors.to_location_id ? 'transfer-dest-location-err' : undefined
                    }
                  >
                    <SelectValue
                      placeholder={
                        locationsLoading
                          ? t('transfers.form.destLocationLoading')
                          : destSiteId && locations.length === 0
                            ? t('transfers.form.destLocationEmpty')
                            : t('transfers.form.destLocationPlaceholder')
                      }
                    />
                  </SelectTrigger>
                  <SelectContent>
                    {locations.map((loc) => (
                      <SelectItem key={loc.id} value={loc.id}>
                        {loc.code ? `${loc.code} — ${loc.name}` : loc.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {fieldErrors.to_location_id && (
                  <p
                    id="transfer-dest-location-err"
                    role="alert"
                    className="text-xs text-destructive"
                  >
                    {fieldErrors.to_location_id}
                  </p>
                )}
              </div>
            </div>

            {/* Optional Destination Department & Custodian */}
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="transfer-dest-dept">
                  {t('transfers.form.destDepartment')}
                  <FieldRequirement />
                </Label>
                <Select
                  value={destDepartmentId || KEEP_VALUE}
                  onValueChange={(v) => setDestDepartmentId(v === KEEP_VALUE ? '' : v)}
                  disabled={!originSiteId}
                >
                  <SelectTrigger id="transfer-dest-dept" className="min-h-11 w-full sm:min-h-9">
                    <SelectValue placeholder={t('transfers.form.destDepartmentPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={KEEP_VALUE}>
                      {t('transfers.form.destDepartmentPlaceholder')}
                    </SelectItem>
                    {departments.map((d) => (
                      <SelectItem key={d.id} value={d.id}>
                        {d.code ? `${d.code} — ${d.name}` : d.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="transfer-dest-custodian">
                  {t('transfers.form.destCustodian')}
                  <FieldRequirement />
                </Label>
                <Select
                  value={destCustodianId || KEEP_VALUE}
                  onValueChange={(v) => setDestCustodianId(v === KEEP_VALUE ? '' : v)}
                  disabled={!originSiteId}
                >
                  <SelectTrigger
                    id="transfer-dest-custodian"
                    className="min-h-11 w-full sm:min-h-9"
                  >
                    <SelectValue placeholder={t('transfers.form.destCustodianPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={KEEP_VALUE}>
                      {t('transfers.form.destCustodianPlaceholder')}
                    </SelectItem>
                    {employees.map((emp) => (
                      <SelectItem key={emp.id} value={emp.id}>
                        {emp.employee_no ? `${emp.employee_no} — ${emp.name}` : emp.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            {/* Reason */}
            <div className="space-y-1.5">
              <Label htmlFor="transfer-reason">
                {t('transfers.form.reason')}
                <FieldRequirement required />
              </Label>
              <Textarea
                id="transfer-reason"
                rows={3}
                value={reason}
                onChange={(e) => {
                  setReason(e.target.value)
                  clearError('reason')
                }}
                placeholder={t('transfers.form.reasonPlaceholder')}
                aria-invalid={Boolean(fieldErrors.reason)}
                aria-describedby={fieldErrors.reason ? 'transfer-reason-err' : undefined}
              />
              {fieldErrors.reason && (
                <p id="transfer-reason-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.reason}
                </p>
              )}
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
              {submitting ? t('transfers.form.submitting') : t('transfers.form.submit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
