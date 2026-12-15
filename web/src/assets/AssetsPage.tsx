import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { ArrowLeft, Download, Eye, Plus, QrCode, Search } from 'lucide-react'

import { categoryApi } from '@/categories/api'
import {
  ActiveFilterChip,
  DataTable,
  FacetedFilter,
  Pager,
  type Column,
  type FacetedFilterOption,
} from '@/components/DataTable'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { RowActionsMenu } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { formatStatusLabel, statusBadgeVariant } from '@/components/ui/status'
import { Switch } from '@/components/ui/switch'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT, type Locale, type TranslationVars } from '@/i18n'
import { orgApi } from '@/org/api'
import { useIsMobile } from '@/shell/hooks'

import {
  PAGE_SIZE,
  assetApi,
  assetErrorMessage,
  attachmentApi,
  emptyFilter,
  openLabelSheet,
  saveBlob,
  statusLabels,
  type Asset,
  type AssetFilter,
  type AssetInput,
} from './api'
import { AssetDetail } from './AssetDetail'
import { AssetForm } from './AssetForm'

const SEARCH_DELAY_MS = 300

const isAbort = (err: unknown) => err instanceof DOMException && err.name === 'AbortError'

interface ListState {
  key: string
  items: Asset[]
  total: number
  error: unknown
}

function assetColumns(
  onOpen: (id: string) => void,
  onPrintSingleLabel: (id: string) => void,
  locale: Locale,
  t: (key: string, vars?: TranslationVars) => string,
  l: (idText: string, enText: string) => string,
): Column<Asset>[] {
  return [
    {
      id: 'code',
      header: t('assets.col.code'),
      sortKey: 'code',
      cell: (a) => <span className="font-mono text-xs font-medium tabular-nums">{a.asset_code}</span>,
    },
    {
      id: 'name',
      header: t('assets.col.name'),
      sortKey: 'name',
      cell: (a) => (
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            className="cursor-pointer text-left font-medium text-foreground underline-offset-2 hover:text-primary hover:underline"
            onClick={() => onOpen(a.id)}
          >
            {a.name}
          </button>
          {a.component_count > 0 && (
            <Badge variant="neutral" className="font-mono tabular-nums">
              {l(
                `${a.component_count} komponen`,
                `${a.component_count} ${a.component_count === 1 ? 'component' : 'components'}`,
              )}
            </Badge>
          )}
        </div>
      ),
    },
    {
      id: 'status',
      header: t('assets.col.status'),
      sortKey: 'status',
      cell: (a) => (
        <Badge variant={statusBadgeVariant(a.status)} dot>
          {formatStatusLabel(a.status, locale)}
        </Badge>
      ),
    },
    {
      id: 'condition',
      header: t('assets.col.condition'),
      cell: (a) =>
        a.condition ? (
          <Badge variant={statusBadgeVariant(a.condition.name)}>
            {formatStatusLabel(a.condition.name, locale)}
          </Badge>
        ) : (
          <span className="text-muted-foreground">—</span>
        ),
    },
    { id: 'category', header: t('assets.col.category'), cell: (a) => a.category.name },
    { id: 'location', header: t('assets.col.location'), cell: (a) => `${a.site.name} · ${a.location.name}` },
    {
      id: 'actions',
      header: '',
      align: 'right',
      cell: (a) => (
        <RowActionsMenu
          ariaLabel={l(`Aksi untuk ${a.name}`, `Actions for ${a.name}`)}
          items={[
            {
              id: 'open',
              label: t('assets.viewDetail'),
              icon: <Eye aria-hidden="true" />,
              onSelect: () => onOpen(a.id),
            },
            {
              id: 'label',
              label: t('assets.printQrLabel'),
              icon: <QrCode aria-hidden="true" />,
              onSelect: () => onPrintSingleLabel(a.id),
            },
          ]}
        />
      ),
    },
  ]
}

interface Props {
  token: string
  /** The asset open in the detail view, from the address. */
  assetId: string | null
  onOpen: (id: string | null) => void
}

/** Assets → daftar: filter, sort and paging happen on the server. */
export function AssetsPage({ token, assetId, onOpen }: Props) {
  const { locale, t, l } = useT()
  const mobile = useIsMobile()
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [canManage, setCanManage] = useState(false)
  const [permError, setPermError] = useState<unknown>(null)
  const [filter, setFilter] = useState<AssetFilter>(emptyFilter)
  const [search, setSearch] = useState('')
  const [offset, setOffset] = useState(0)
  const [reload, setReload] = useState(0)
  const [list, setList] = useState<ListState | null>(null)
  const [seenSites, setSeenSites] = useState<Record<string, string>>({})
  const [creating, setCreating] = useState(false)
  const [exporting, setExporting] = useState(false)
  const { toast } = useToast()
  const ids = { q: useId(), roots: useId() }
  const key = JSON.stringify([filter, offset, reload])

  const statusOptions = useMemo<FacetedFilterOption[]>(
    () =>
      Object.keys(statusLabels).map((code) => ({
        value: code,
        label: formatStatusLabel(code, locale),
      })),
    [locale],
  )

  const toolOptions = useMemo<FacetedFilterOption[]>(
    () => [
      { value: 'true', label: t('assets.tool.yes') },
      { value: 'false', label: t('assets.tool.no') },
    ],
    [t],
  )

  const printSingleLabel = useCallback(
    async (id: string) => {
      try {
        openLabelSheet(await attachmentApi.labels(token, [id]))
        toast({ title: l('Lembar label QR dibuka', 'QR label sheet opened'), variant: 'success' })
      } catch (err) {
        toast({
          title: l('Cetak label gagal', 'Failed to print label'),
          description: assetErrorMessage(err, locale),
          variant: 'danger',
        })
      }
    },
    [token, toast, locale, l],
  )

  const columns = useMemo(
    () => assetColumns((id) => onOpen(id), (id) => void printSingleLabel(id), locale, t, l),
    [onOpen, printSingleLabel, locale, t, l],
  )
  const sortable = columns.filter((c) => c.sortKey)

  const [categories] = useLoad(useCallback((s: AbortSignal) => categoryApi.list(getToken(), s), [getToken]))

  useEffect(() => {
    const ctrl = new AbortController()
    orgApi
      .listCompanies(getToken(), ctrl.signal)
      .then((companies) =>
        Promise.all(
          companies.map((c) => orgApi.listSites(getToken(), c.id, ctrl.signal).catch(() => [])),
        ),
      )
      .then((groups) => {
        const allSites = groups.flat()
        if (allSites.length === 0) return
        setSeenSites((prev) => {
          let changed = false
          const next = { ...prev }
          for (const s of allSites) {
            if (next[s.id] !== s.name) {
              next[s.id] = s.name
              changed = true
            }
          }
          return changed ? next : prev
        })
      })
      .catch(() => {
        // Best-effort: users without organization read permission fall back to sites seen in asset pages.
      })
    return () => ctrl.abort()
  }, [getToken])

  useEffect(() => {
    const ctrl = new AbortController()
    assetApi
      .myPermissions(getToken(), ctrl.signal)
      .then((p) => {
        setCanManage(p.includes('asset.manage'))
        setPermError(null)
      })
      .catch((err: unknown) => {
        if (!isAbort(err)) setPermError(err)
      })
    return () => ctrl.abort()
  }, [getToken, reload])

  useEffect(() => {
    const timer = setTimeout(() => {
      setFilter((f) => (f.q === search ? f : { ...f, q: search }))
      setOffset(0)
    }, SEARCH_DELAY_MS)
    return () => clearTimeout(timer)
  }, [search])

  useEffect(() => {
    if (assetId) return
    const ctrl = new AbortController()
    assetApi
      .list(getToken(), filter, offset, ctrl.signal)
      .then((p) => {
        setList({ key, items: p.items, total: p.total, error: null })
        if (p.items.length > 0) {
          setSeenSites((prev) => {
            let changed = false
            const next = { ...prev }
            for (const item of p.items) {
              if (next[item.site.id] !== item.site.name) {
                next[item.site.id] = item.site.name
                changed = true
              }
            }
            return changed ? next : prev
          })
        }
      })
      .catch((err: unknown) => {
        if (!isAbort(err)) setList({ key, items: [], total: 0, error: err })
      })
    return () => ctrl.abort()
    // key already holds filter, offset and reload.
  }, [getToken, filter, offset, key, assetId])

  const change = (patch: Partial<AssetFilter>) => {
    setFilter((f) => ({ ...f, ...patch }))
    setOffset(0)
  }

  const sortBy = (sort: string) =>
    change({ sort, order: filter.sort === sort && filter.order === 'asc' ? 'desc' : 'asc' })

  const exportCsv = async () => {
    setExporting(true)
    try {
      const { blob, truncated } = await assetApi.exportCsv(getToken(), filter)
      saveBlob(blob, 'aset.csv')
      if (truncated) {
        toast({
          title: l('Export dipotong', 'Export truncated'),
          description: l(
            'Hanya sebagian pertama yang diunduh. Persempit filter untuk sisanya.',
            'Only the first portion was downloaded. Narrow your filters for the rest.',
          ),
          variant: 'warning',
        })
      } else {
        toast({
          title: l('Export selesai', 'Export complete'),
          description: l('File aset.csv berhasil diunduh.', 'File aset.csv downloaded successfully.'),
          variant: 'success',
        })
      }
    } catch (err) {
      toast({
        title: l('Export gagal', 'Export failed'),
        description: assetErrorMessage(err, locale),
        variant: 'danger',
      })
    } finally {
      setExporting(false)
    }
  }

  const printLabels = async () => {
    const itemIds = (list?.items ?? []).slice(0, 100).map((a) => a.id)
    if (itemIds.length === 0) return
    try {
      openLabelSheet(await attachmentApi.labels(getToken(), itemIds))
      toast({ title: l('Lembar label QR dibuka', 'QR label sheet opened'), variant: 'success' })
    } catch (err) {
      toast({
        title: l('Cetak label gagal', 'Failed to print labels'),
        description: assetErrorMessage(err, locale),
        variant: 'danger',
      })
    }
  }

  const create = async (input: AssetInput) => {
    try {
      const saved = await assetApi.create(getToken(), input)
      toast({
        title: l('Aset berhasil ditambahkan', 'Asset added'),
        description: `${saved.asset_code} · ${saved.name}`,
        variant: 'success',
      })
      setCreating(false)
      setReload((n) => n + 1)
      onOpen(saved.id)
    } catch (err) {
      toast({
        title: l('Gagal menambahkan aset', 'Failed to add asset'),
        description: assetErrorMessage(err, locale),
        variant: 'danger',
      })
      throw err
    }
  }

  if (assetId) {
    return (
      <AssetDetail
        key={assetId}
        token={token}
        id={assetId}
        canManage={canManage}
        onBack={() => {
          setReload((n) => n + 1)
          onOpen(null)
        }}
        onOpen={onOpen}
      />
    )
  }

  if (creating) {
    return (
      <div className="space-y-4">
        <Button variant="outline" size="sm" onClick={() => setCreating(false)}>
          <ArrowLeft aria-hidden="true" /> {t('assets.backToList')}
        </Button>
        <div className="space-y-1">
          <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">{t('assets.add')}</h1>
          <p className="text-sm text-muted-foreground">{t('assets.addSubtitle')}</p>
        </div>
        <Card>
          <CardContent>
            <AssetForm
              token={token}
              initial={null}
              hideHeading
              onSubmit={create}
              onCancel={() => setCreating(false)}
            />
          </CardContent>
        </Card>
      </div>
    )
  }

  const loading = !list || list.key !== key
  const total = list?.total ?? 0
  const from = total === 0 ? 0 : offset + 1
  const to = Math.min(offset + PAGE_SIZE, total)

  const categoryOptions: FacetedFilterOption[] =
    categories.kind === 'ok'
      ? categories.data.map((c) => ({ value: c.id, label: c.name }))
      : []

  const siteOptions: FacetedFilterOption[] = Object.entries(seenSites)
    .map(([value, label]) => ({ value, label }))
    .sort((a, b) => a.label.localeCompare(b.label, locale))

  const activeCategoryName =
    categories.kind === 'ok'
      ? categories.data.find((c) => c.id === filter.categoryId)?.name
      : undefined
  const activeSiteName = filter.siteId ? seenSites[filter.siteId] ?? filter.siteId : undefined

  const hasActiveFilters = Boolean(
    filter.q.trim() ||
      filter.status ||
      filter.categoryId ||
      filter.siteId ||
      filter.isTool ||
      filter.roots === 'true',
  )

  const resetAllFilters = () => {
    setSearch('')
    setFilter((f) => ({ ...emptyFilter, sort: f.sort, order: f.order }))
    setOffset(0)
  }

  const toolbar = (
    <div className="flex flex-1 flex-wrap items-center gap-2">
      <div className="relative min-w-[220px] flex-1 sm:max-w-xs">
        <Search
          className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground"
          aria-hidden="true"
        />
        <Input
          id={ids.q}
          type="search"
          aria-label={t('assets.searchLabel')}
          placeholder={t('assets.searchPlaceholder')}
          className="h-9 bg-card pl-8"
          value={search}
          maxLength={100}
          autoComplete="off"
          onChange={(e) => setSearch(e.target.value)}
        />
      </div>
      <FacetedFilter
        title={t('assets.col.status')}
        options={statusOptions}
        selected={filter.status ? [filter.status] : []}
        onChange={(next) => change({ status: next.length === 0 ? '' : next[next.length - 1] })}
      />
      {categoryOptions.length > 0 && (
        <FacetedFilter
          title={t('assets.col.category')}
          options={categoryOptions}
          selected={filter.categoryId ? [filter.categoryId] : []}
          onChange={(next) => change({ categoryId: next.length === 0 ? '' : next[next.length - 1] })}
        />
      )}
      {siteOptions.length > 0 && (
        <FacetedFilter
          title={t('assets.filter.site')}
          options={siteOptions}
          selected={filter.siteId ? [filter.siteId] : []}
          onChange={(next) => change({ siteId: next.length === 0 ? '' : next[next.length - 1] })}
        />
      )}
      <FacetedFilter
        title={t('assets.filter.type')}
        options={toolOptions}
        selected={filter.isTool ? [filter.isTool] : []}
        onChange={(next) =>
          change({
            isTool: (next.length === 0 ? '' : next[next.length - 1]) as AssetFilter['isTool'],
          })
        }
      />
      <div className="inline-flex h-9 items-center gap-2 rounded-md border border-border bg-card px-2.5">
        <Switch
          id={ids.roots}
          size="sm"
          checked={filter.roots === 'true'}
          onCheckedChange={(checked) => change({ roots: checked ? 'true' : '' })}
        />
        <Label htmlFor={ids.roots} className="cursor-pointer text-xs font-medium text-muted-foreground">
          {t('assets.filter.rootsOnly')}
        </Label>
      </div>
    </div>
  )

  const activeFilters = hasActiveFilters ? (
    <div className="flex flex-wrap items-center gap-1.5">
      {filter.q.trim() && (
        <ActiveFilterChip
          label={t('assets.filter.search')}
          value={filter.q.trim()}
          onRemove={() => {
            setSearch('')
            change({ q: '' })
          }}
        />
      )}
      {filter.status && (
        <ActiveFilterChip
          label={t('assets.col.status')}
          value={formatStatusLabel(filter.status, locale)}
          onRemove={() => change({ status: '' })}
        />
      )}
      {filter.categoryId && (
        <ActiveFilterChip
          label={t('assets.col.category')}
          value={activeCategoryName ?? filter.categoryId}
          onRemove={() => change({ categoryId: '' })}
        />
      )}
      {filter.siteId && (
        <ActiveFilterChip
          label={t('assets.filter.site')}
          value={activeSiteName ?? filter.siteId}
          onRemove={() => change({ siteId: '' })}
        />
      )}
      {filter.isTool && (
        <ActiveFilterChip
          label={t('assets.filter.type')}
          value={filter.isTool === 'true' ? t('assets.tool.yes') : t('assets.tool.no')}
          onRemove={() => change({ isTool: '' })}
        />
      )}
      {filter.roots === 'true' && (
        <ActiveFilterChip
          label={t('assets.filter.structure')}
          value={t('assets.filter.rootsOnly')}
          onRemove={() => change({ roots: '' })}
        />
      )}
      <Button type="button" variant="ghost" size="xs" onClick={resetAllFilters} className="text-xs text-muted-foreground">
        {t('assets.filter.resetAll')}
      </Button>
    </div>
  ) : undefined

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        {mobile ? (
          <h1 className="sr-only">{t('assets.title')}</h1>
        ) : (
          <div className="space-y-1">
            <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">{t('assets.title')}</h1>
          </div>
        )}
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            className="min-h-11 sm:min-h-9"
            disabled={exporting}
            onClick={() => void exportCsv()}
          >
            <Download aria-hidden="true" /> {exporting ? t('assets.downloading') : t('assets.exportCsv')}
          </Button>
          <Button
            variant="outline"
            size="sm"
            className="min-h-11 sm:min-h-9"
            disabled={!list?.items.length}
            onClick={() => void printLabels()}
          >
            <QrCode aria-hidden="true" /> {t('assets.printLabels')}
          </Button>
          {canManage && (
            <Button size="sm" className="min-h-11 sm:min-h-9" onClick={() => setCreating(true)}>
              <Plus aria-hidden="true" /> {t('assets.add')}
            </Button>
          )}
        </div>
      </div>
      {permError !== null && (
        <p role="alert" className="text-sm text-destructive">
          {t('assets.permError', { error: assetErrorMessage(permError, locale) })}
        </p>
      )}
      {list?.error != null && (
        <div className="space-y-2">
          <p role="alert" className="text-sm text-destructive">
            {assetErrorMessage(list.error, locale)}
          </p>
          <Button size="sm" variant="outline" onClick={() => setReload((n) => n + 1)}>
            {t('common.retry')}
          </Button>
        </div>
      )}

      <DataTable
        caption={t('assets.title')}
        columns={columns}
        rows={list?.items}
        rowKey={(a) => a.id}
        loading={loading}
        sort={{ key: filter.sort, order: filter.order }}
        onSort={sortBy}
        toolbar={toolbar}
        activeFilters={activeFilters}
        renderCard={(a) => (
          <button
            type="button"
            className="flex min-h-[44px] w-full cursor-pointer flex-col gap-1.5 rounded-lg border border-border bg-card p-3.5 text-left transition-colors hover:bg-muted/40"
            onClick={() => onOpen(a.id)}
          >
            <span className="flex w-full items-center justify-between gap-2">
              <span className="font-mono text-xs text-muted-foreground tabular-nums">{a.asset_code}</span>
              <Badge variant={statusBadgeVariant(a.status)} dot>
                {formatStatusLabel(a.status, locale)}
              </Badge>
            </span>
            <span className="block text-sm font-semibold text-foreground">{a.name}</span>
            <span className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              <span>{a.category.name}</span>
              <span aria-hidden="true">·</span>
              <span>
                {a.site.name} · {a.location.name}
              </span>
              {a.condition && (
                <Badge variant={statusBadgeVariant(a.condition.name)}>
                  {formatStatusLabel(a.condition.name, locale)}
                </Badge>
              )}
            </span>
          </button>
        )}
        cardsHeader={
          <div className="flex items-center gap-2">
            <Label htmlFor="asset-sort" className="text-sm font-medium">
              {t('common.sort')}
            </Label>
            <Select
              value={`${filter.sort}:${filter.order}`}
              onValueChange={(v) => {
                const [sort, order] = v.split(':')
                change({ sort, order: order === 'desc' ? 'desc' : 'asc' })
              }}
            >
              <SelectTrigger id="asset-sort" className="bg-card">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {sortable.flatMap((c) => [
                  <SelectItem key={`${c.sortKey}:asc`} value={`${c.sortKey}:asc`}>
                    {c.header} (A–Z)
                  </SelectItem>,
                  <SelectItem key={`${c.sortKey}:desc`} value={`${c.sortKey}:desc`}>
                    {c.header} (Z–A)
                  </SelectItem>,
                ])}
              </SelectContent>
            </Select>
          </div>
        }
      />

      <div className="flex flex-wrap items-center justify-between gap-2">
        <p role="status" className="text-sm text-muted-foreground tabular-nums">
          {loading
            ? t('common.loading')
            : total === 0 && !list.error
              ? t('assets.emptyMatch')
              : l(
                  `${from}–${to} dari ${total} aset`,
                  `${from}–${to} of ${total} ${total === 1 ? 'asset' : 'assets'}`,
                )}
        </p>
        {!loading && <Pager offset={offset} pageSize={PAGE_SIZE} total={total} onChange={setOffset} />}
      </div>
    </div>
  )
}
