import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertCircle,
  AlertTriangle,
  ArrowLeftRight,
  ArrowRight,
  Boxes,
  CheckCircle2,
  Eye,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Warehouse,
  X,
} from 'lucide-react'

import { DataTable, Pager, type Column } from '@/components/DataTable'
import { LoadStatus } from '@/components/load'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useLoad } from '@/components/useLoad'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'

import {
  formatQty,
  formatSignedQty,
  formatTxType,
  STOCK_TX_TYPES,
  stockApi,
  stockErrorMessage,
  txTypeBadgeVariant,
  type BalanceRow,
  type StockItem,
  type StockItemDetail,
  type StockItemSummary,
  type StockTransaction,
  type StockTxType,
  type WarehouseOption,
} from './api'
import { StockItemModal } from './StockItemModal'
import { StockTransactionModal } from './StockTransactionModal'

const PAGE_SIZE = 25
const ALL_VALUE = '__all__'

type StockTab = 'items' | 'balances' | 'transactions'

interface StockItemDetailModalProps {
  itemId: string | null
  initialItem?: StockItem | null
  token: string
  canManage: boolean
  reloadNonce: number
  onClose: () => void
  onEdit: (item: StockItem) => void
  onTransact: (itemId: string, warehouseId?: string) => void
}

function StockItemDetailModal({
  itemId,
  initialItem,
  token,
  canManage,
  reloadNonce,
  onClose,
  onEdit,
  onTransact,
}: StockItemDetailModalProps) {
  if (!itemId) return null
  return (
    <StockItemDetailModalInner
      key={itemId}
      itemId={itemId}
      initialItem={initialItem}
      token={token}
      canManage={canManage}
      reloadNonce={reloadNonce}
      onClose={onClose}
      onEdit={onEdit}
      onTransact={onTransact}
    />
  )
}

function StockItemDetailModalInner({
  itemId,
  initialItem,
  token,
  canManage,
  reloadNonce,
  onClose,
  onEdit,
  onTransact,
}: Omit<StockItemDetailModalProps, 'itemId'> & { itemId: string }) {
  const { locale, t, formatNumber } = useT()
  const [localReload, setLocalReload] = useState(0)
  const [state, setState] = useState<{
    seq: number
    detail: StockItemDetail | null
    error: unknown
  }>({ seq: -1, detail: null, error: null })

  const effectiveSeq = reloadNonce * 1000 + localReload

  useEffect(() => {
    const ctrl = new AbortController()
    stockApi
      .getItem(token, itemId, ctrl.signal)
      .then((detail) => {
        if (!ctrl.signal.aborted) {
          setState({ seq: effectiveSeq, detail, error: null })
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) {
          setState((prev) => ({ seq: effectiveSeq, detail: prev.detail, error: err }))
        }
      })
    return () => ctrl.abort()
  }, [token, itemId, effectiveSeq])

  const detail = state.detail
  const headerItem = detail ?? initialItem
  const loading = state.seq !== effectiveSeq

  return (
    <Dialog open onOpenChange={(open) => (!open ? onClose() : undefined)}>
      <DialogContent className="flex max-h-[90vh] flex-col overflow-hidden sm:max-w-3xl">
        <DialogHeader>
          <div className="flex flex-wrap items-center gap-2 pr-6">
            {headerItem && (
              <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold break-all text-foreground tabular-nums">
                {headerItem.sku}
              </span>
            )}
            <DialogTitle className="text-base">
              {headerItem ? headerItem.name : t('stock.detail.title')}
            </DialogTitle>
            {headerItem && (
              <Badge
                variant={
                  !headerItem.is_active
                    ? 'neutral'
                    : headerItem.is_low_stock
                      ? 'warning'
                      : 'success'
                }
                dot
              >
                {!headerItem.is_active
                  ? t('stock.items.status.inactive')
                  : headerItem.is_low_stock
                    ? t('stock.items.status.low')
                    : t('stock.items.status.safe')}
              </Badge>
            )}
          </div>
          <DialogDescription>
            {headerItem
              ? `${headerItem.category || '—'} · ${headerItem.base_uom_code} (${headerItem.base_uom_name})`
              : t('stock.detail.loading')}
          </DialogDescription>
        </DialogHeader>

        <div className="flex-1 space-y-4 overflow-y-auto pr-1">
          {loading && !detail ? (
            <div className="space-y-3" role="status" aria-label={t('stock.detail.loading')}>
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-28 w-full" />
            </div>
          ) : state.error ? (
            <Alert variant="destructive">
              <AlertCircle className="size-4" aria-hidden="true" />
              <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
                <span>{stockErrorMessage(state.error, locale)}</span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setLocalReload((n) => n + 1)}
                >
                  <RefreshCw className="size-3.5" aria-hidden="true" />
                  {t('common.retry')}
                </Button>
              </AlertDescription>
            </Alert>
          ) : detail ? (
            <>
              <dl className="grid gap-3 rounded-lg border border-border bg-card p-4 sm:grid-cols-2">
                <div className="space-y-0.5">
                  <dt className="text-xs text-muted-foreground">{t('stock.detail.totalQty')}</dt>
                  <dd className="font-mono text-sm font-semibold text-foreground tabular-nums">
                    {formatQty(detail.total_qty)} {detail.base_uom_code}
                  </dd>
                </div>
                <div className="space-y-0.5">
                  <dt className="text-xs text-muted-foreground">{t('stock.detail.minStock')}</dt>
                  <dd className="font-mono text-sm font-medium text-foreground tabular-nums">
                    {formatQty(detail.min_stock)} {detail.base_uom_code}
                  </dd>
                </div>
                <div className="space-y-0.5">
                  <dt className="text-xs text-muted-foreground">{t('stock.detail.category')}</dt>
                  <dd className="text-sm font-medium text-foreground">{detail.category || '—'}</dd>
                </div>
                <div className="space-y-0.5">
                  <dt className="text-xs text-muted-foreground">
                    {t('stock.detail.defaultUnitCost')}
                  </dt>
                  <dd className="font-mono text-sm font-medium text-foreground tabular-nums">
                    {detail.default_unit_cost
                      ? formatNumber(Number(detail.default_unit_cost))
                      : '—'}
                  </dd>
                </div>
                {detail.notes && (
                  <div className="space-y-0.5 sm:col-span-2">
                    <dt className="text-xs text-muted-foreground">{t('stock.detail.notes')}</dt>
                    <dd className="text-sm text-foreground">{detail.notes}</dd>
                  </div>
                )}
              </dl>

              {/* Per-warehouse balances */}
              <div className="space-y-2.5 rounded-lg border border-border bg-card p-4">
                <div className="flex items-center gap-2 text-xs font-semibold text-foreground">
                  <Warehouse className="size-3.5 text-muted-foreground" aria-hidden="true" />
                  <span>
                    {t('stock.detail.balancesTitle', { count: detail.balances.length })}
                  </span>
                </div>
                {detail.balances.length === 0 ? (
                  <p className="py-3 text-center text-xs text-muted-foreground">
                    {t('stock.detail.balancesEmpty')}
                  </p>
                ) : (
                  <ul
                    className="divide-y divide-[var(--border-subtle)]"
                    data-testid="item-detail-balances"
                  >
                    {detail.balances.map((b) => (
                      <li
                        key={b.warehouse_location_id}
                        className="flex flex-wrap items-center justify-between gap-2 py-2.5 first:pt-0 last:pb-0"
                      >
                        <div className="min-w-0">
                          <p className="text-sm font-medium text-foreground">
                            <span className="font-mono text-xs text-muted-foreground">
                              {b.warehouse_code}
                            </span>{' '}
                            · {b.warehouse_name}
                          </p>
                          <p className="text-xs text-muted-foreground">{b.site_name}</p>
                        </div>
                        <div className="flex items-center gap-2">
                          <span className="font-mono text-sm font-semibold text-foreground tabular-nums">
                            {formatQty(b.qty)} {detail.base_uom_code}
                          </span>
                          {canManage && (
                            <Button
                              type="button"
                              variant="ghost"
                              size="sm"
                              onClick={() => onTransact(detail.id, b.warehouse_location_id)}
                              className="min-h-9 px-2 text-xs"
                            >
                              <ArrowLeftRight className="size-3.5" aria-hidden="true" />
                              {t('stock.items.action.tx')}
                            </Button>
                          )}
                        </div>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </>
          ) : null}
        </div>

        <DialogFooter className="flex-wrap gap-2 border-t border-border pt-3">
          {canManage && detail && (
            <>
              <Button
                type="button"
                variant="outline"
                onClick={() => onEdit(detail)}
                className="min-h-11 sm:min-h-9"
              >
                <Pencil className="size-4" aria-hidden="true" />
                {t('stock.detail.editItem')}
              </Button>
              <Button
                type="button"
                onClick={() => onTransact(detail.id)}
                className="min-h-11 sm:min-h-9"
              >
                <ArrowLeftRight className="size-4" aria-hidden="true" />
                {t('stock.detail.recordTx')}
              </Button>
            </>
          )}
          <Button
            type="button"
            variant="outline"
            onClick={onClose}
            className="min-h-11 sm:min-h-9"
          >
            {t('stock.detail.close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function StockPage({ token }: { token: string }) {
  const { locale, t, formatDate } = useT()
  const isMobile = useIsMobile()
  const perms = usePermissions()

  const canMove = perms.status === 'ready' && perms.held.has('stock.move')
  const canAdjust = perms.status === 'ready' && perms.held.has('stock.adjust')
  const canManage = canMove || canAdjust

  const [activeTab, setActiveTab] = useState<StockTab>('items')
  const [warehouses, setWarehouses] = useState<WarehouseOption[]>([])
  const [detailReloadNonce, setDetailReloadNonce] = useState(0)

  // Tab 1: Items filters
  const [itemSearchInput, setItemSearchInput] = useState('')
  const [itemDebouncedQ, setItemDebouncedQ] = useState('')
  const [itemLowStockOnly, setItemLowStockOnly] = useState(false)
  const [itemOffset, setItemOffset] = useState(0)

  // Tab 2: Balances filters
  const [balSearchInput, setBalSearchInput] = useState('')
  const [balDebouncedQ, setBalDebouncedQ] = useState('')
  const [balWarehouseId, setBalWarehouseId] = useState('')
  const [balLowStockOnly, setBalLowStockOnly] = useState(false)
  const [balOffset, setBalOffset] = useState(0)

  // Tab 3: Transactions filters
  const [txSearchInput, setTxSearchInput] = useState('')
  const [txDebouncedQ, setTxDebouncedQ] = useState('')
  const [txTypeFilter, setTxTypeFilter] = useState<StockTxType | ''>('')
  const [txWarehouseId, setTxWarehouseId] = useState('')
  const [txOffset, setTxOffset] = useState(0)

  // Modals
  const [itemModalState, setItemModalState] = useState<{
    open: boolean
    item: StockItem | null
  }>({ open: false, item: null })
  const [txModalState, setTxModalState] = useState<{
    open: boolean
    itemId?: string
    warehouseId?: string
  }>({ open: false })
  const [detailTarget, setDetailTarget] = useState<{
    id: string
    initial?: StockItem | null
  } | null>(null)

  // Load warehouses once
  useEffect(() => {
    const ctrl = new AbortController()
    stockApi
      .listWarehouses(token, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          setWarehouses(Array.isArray(res?.items) ? res.items : [])
        }
      })
      .catch(() => {
        // Keep empty list gracefully if request fails
      })
    return () => ctrl.abort()
  }, [token])

  // Debounce searches
  const prevItemQRef = useRef('')
  useEffect(() => {
    const timer = window.setTimeout(() => {
      const trimmed = itemSearchInput.trim()
      if (prevItemQRef.current !== trimmed) {
        prevItemQRef.current = trimmed
        setItemOffset(0)
      }
      setItemDebouncedQ(trimmed)
    }, 250)
    return () => window.clearTimeout(timer)
  }, [itemSearchInput])

  const prevBalQRef = useRef('')
  useEffect(() => {
    const timer = window.setTimeout(() => {
      const trimmed = balSearchInput.trim()
      if (prevBalQRef.current !== trimmed) {
        prevBalQRef.current = trimmed
        setBalOffset(0)
      }
      setBalDebouncedQ(trimmed)
    }, 250)
    return () => window.clearTimeout(timer)
  }, [balSearchInput])

  const prevTxQRef = useRef('')
  useEffect(() => {
    const timer = window.setTimeout(() => {
      const trimmed = txSearchInput.trim()
      if (prevTxQRef.current !== trimmed) {
        prevTxQRef.current = trimmed
        setTxOffset(0)
      }
      setTxDebouncedQ(trimmed)
    }, 250)
    return () => window.clearTimeout(timer)
  }, [txSearchInput])

  // Data loaders
  const loadItems = useCallback(
    (signal: AbortSignal) =>
      stockApi.listItems(
        token,
        {
          q: itemDebouncedQ || undefined,
          low_stock_only: itemLowStockOnly || undefined,
          limit: PAGE_SIZE,
          offset: itemOffset,
        },
        signal,
      ),
    [token, itemDebouncedQ, itemLowStockOnly, itemOffset],
  )
  const [itemsState, reloadItems] = useLoad(loadItems)

  const loadBalances = useCallback(
    (signal: AbortSignal) =>
      stockApi.listBalances(
        token,
        {
          q: balDebouncedQ || undefined,
          warehouse_location_id: balWarehouseId || undefined,
          low_stock_only: balLowStockOnly || undefined,
          limit: PAGE_SIZE,
          offset: balOffset,
        },
        signal,
      ),
    [token, balDebouncedQ, balWarehouseId, balLowStockOnly, balOffset],
  )
  const [balancesState, reloadBalances] = useLoad(loadBalances)

  const loadTxs = useCallback(
    (signal: AbortSignal) =>
      stockApi.listTransactions(
        token,
        {
          q: txDebouncedQ || undefined,
          tx_type: txTypeFilter || undefined,
          warehouse_location_id: txWarehouseId || undefined,
          limit: PAGE_SIZE,
          offset: txOffset,
        },
        signal,
      ),
    [token, txDebouncedQ, txTypeFilter, txWarehouseId, txOffset],
  )
  const [txsState, reloadTxs] = useLoad(loadTxs)

  const reloadAll = useCallback(() => {
    reloadItems()
    reloadBalances()
    reloadTxs()
    setDetailReloadNonce((n) => n + 1)
  }, [reloadItems, reloadBalances, reloadTxs])

  const summary: StockItemSummary =
    itemsState.kind === 'ok' && itemsState.data.summary
      ? itemsState.data.summary
      : {
          total_items: 0,
          active_items: 0,
          low_stock_items: 0,
          warehouse_count: warehouses.length,
        }

  const items = itemsState.kind === 'ok' ? (itemsState.data.items ?? []) : []
  const itemsTotal = itemsState.kind === 'ok' ? (itemsState.data.total ?? 0) : 0
  const hasItemFilters = Boolean(itemSearchInput.trim() || itemLowStockOnly)

  const balances = balancesState.kind === 'ok' ? (balancesState.data.items ?? []) : []
  const balancesTotal = balancesState.kind === 'ok' ? (balancesState.data.total ?? 0) : 0
  const hasBalanceFilters = Boolean(balSearchInput.trim() || balWarehouseId || balLowStockOnly)

  const txs = txsState.kind === 'ok' ? (txsState.data.items ?? []) : []
  const txsTotal = txsState.kind === 'ok' ? (txsState.data.total ?? 0) : 0
  const hasTxFilters = Boolean(txSearchInput.trim() || txTypeFilter || txWarehouseId)

  const itemColumns: Column<StockItem>[] = useMemo(
    () => [
      {
        id: 'sku',
        header: t('stock.items.col.sku'),
        cell: (row) => (
          <span className="inline-flex rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold break-all text-foreground tabular-nums">
            {row.sku}
          </span>
        ),
      },
      {
        id: 'name',
        header: t('stock.items.col.name'),
        cell: (row) => (
          <button
            type="button"
            onClick={() => setDetailTarget({ id: row.id, initial: row })}
            className="text-left text-sm font-medium text-foreground underline-offset-4 hover:text-primary hover:underline"
          >
            {row.name}
          </button>
        ),
      },
      {
        id: 'category',
        header: t('stock.items.col.category'),
        cell: (row) => <span className="text-xs text-muted-foreground">{row.category || '—'}</span>,
      },
      {
        id: 'uom',
        header: t('stock.items.col.uom'),
        cell: (row) => (
          <span className="font-mono text-xs text-foreground">{row.base_uom_code}</span>
        ),
      },
      {
        id: 'totalQty',
        header: t('stock.items.col.totalQty'),
        align: 'right',
        cell: (row) => (
          <span className="font-mono text-sm font-semibold text-foreground tabular-nums">
            {formatQty(row.total_qty)} {row.base_uom_code}
          </span>
        ),
      },
      {
        id: 'minStock',
        header: t('stock.items.col.minStock'),
        align: 'right',
        cell: (row) => (
          <span className="font-mono text-xs text-muted-foreground tabular-nums">
            {formatQty(row.min_stock)} {row.base_uom_code}
          </span>
        ),
      },
      {
        id: 'status',
        header: t('stock.items.col.status'),
        cell: (row) => (
          <Badge
            variant={!row.is_active ? 'neutral' : row.is_low_stock ? 'warning' : 'success'}
            dot
          >
            {!row.is_active
              ? t('stock.items.status.inactive')
              : row.is_low_stock
                ? t('stock.items.status.low')
                : t('stock.items.status.safe')}
          </Badge>
        ),
      },
      {
        id: 'action',
        header: t('stock.items.col.action'),
        align: 'right',
        cell: (row) => (
          <div className="flex items-center justify-end gap-1">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setDetailTarget({ id: row.id, initial: row })}
              aria-label={`${t('stock.items.action.detail')} ${row.sku}`}
            >
              <Eye className="size-3.5" aria-hidden="true" />
              {t('stock.items.action.detail')}
            </Button>
            {canManage && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setTxModalState({ open: true, itemId: row.id })}
                aria-label={`${t('stock.items.action.tx')} ${row.sku}`}
              >
                <ArrowLeftRight className="size-3.5" aria-hidden="true" />
                {t('stock.items.action.tx')}
              </Button>
            )}
          </div>
        ),
      },
    ],
    [t, canManage],
  )

  const balanceColumns: Column<BalanceRow>[] = useMemo(
    () => [
      {
        id: 'item',
        header: t('stock.balances.col.item'),
        cell: (row) => (
          <div className="min-w-0 space-y-0.5">
            <p className="text-sm font-medium text-foreground">{row.item_name}</p>
            <p className="font-mono text-xs break-all text-muted-foreground tabular-nums">
              {row.sku}
              {row.category ? ` · ${row.category}` : ''}
            </p>
          </div>
        ),
      },
      {
        id: 'warehouse',
        header: t('stock.balances.col.warehouse'),
        cell: (row) => (
          <div className="min-w-0 space-y-0.5">
            <p className="text-sm font-medium text-foreground">
              <span className="font-mono text-xs text-muted-foreground">{row.warehouse_code}</span>{' '}
              · {row.warehouse_name}
            </p>
            <p className="text-xs text-muted-foreground">{row.site_name}</p>
          </div>
        ),
      },
      {
        id: 'qty',
        header: t('stock.balances.col.qty'),
        align: 'right',
        cell: (row) => (
          <span className="font-mono text-sm font-semibold text-foreground tabular-nums">
            {formatQty(row.qty)} {row.base_uom_code}
          </span>
        ),
      },
      {
        id: 'minStock',
        header: t('stock.balances.col.minStock'),
        align: 'right',
        cell: (row) => (
          <span className="font-mono text-xs text-muted-foreground tabular-nums">
            {formatQty(row.min_stock)} {row.base_uom_code}
          </span>
        ),
      },
      {
        id: 'status',
        header: t('stock.balances.col.status'),
        cell: (row) => (
          <Badge variant={row.is_low_stock ? 'warning' : 'success'} dot>
            {row.is_low_stock ? t('stock.items.status.low') : t('stock.items.status.safe')}
          </Badge>
        ),
      },
      {
        id: 'action',
        header: t('stock.balances.col.action'),
        align: 'right',
        cell: (row) =>
          canManage ? (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() =>
                setTxModalState({
                  open: true,
                  itemId: row.stock_item_id,
                  warehouseId: row.warehouse_location_id,
                })
              }
              aria-label={`${t('stock.items.action.tx')} ${row.sku} ${row.warehouse_code}`}
            >
              <ArrowLeftRight className="size-3.5" aria-hidden="true" />
              {t('stock.items.action.tx')}
            </Button>
          ) : null,
      },
    ],
    [t, canManage],
  )

  const txColumns: Column<StockTransaction>[] = useMemo(
    () => [
      {
        id: 'txNo',
        header: t('stock.txs.col.txNo'),
        cell: (row) => (
          <span className="inline-flex rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold break-all text-foreground tabular-nums">
            {row.tx_no}
          </span>
        ),
      },
      {
        id: 'type',
        header: t('stock.txs.col.type'),
        cell: (row) => (
          <Badge variant={txTypeBadgeVariant(row.tx_type)} dot>
            {formatTxType(row.tx_type, locale)}
          </Badge>
        ),
      },
      {
        id: 'item',
        header: t('stock.txs.col.item'),
        cell: (row) => (
          <div className="min-w-0 space-y-0.5">
            <p className="text-sm font-medium text-foreground">{row.item_name}</p>
            <p className="font-mono text-xs break-all text-muted-foreground tabular-nums">
              {row.sku}
            </p>
          </div>
        ),
      },
      {
        id: 'warehouse',
        header: t('stock.txs.col.warehouse'),
        cell: (row) =>
          row.tx_type === 'TRANSFER' && row.destination_warehouse_name ? (
            <div className="flex flex-wrap items-center gap-1 text-xs text-foreground">
              <span className="font-medium">{row.warehouse_name}</span>
              <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
              <span className="font-medium">{row.destination_warehouse_name}</span>
            </div>
          ) : (
            <div className="min-w-0 space-y-0.5">
              <p className="text-xs font-medium text-foreground">{row.warehouse_name}</p>
              <p className="text-[11px] text-muted-foreground">{row.site_name}</p>
            </div>
          ),
      },
      {
        id: 'delta',
        header: t('stock.txs.col.delta'),
        align: 'right',
        cell: (row) => {
          const isNeg = row.qty_delta.trim().startsWith('-')
          return (
            <span
              className={cn(
                'font-mono text-sm font-semibold tabular-nums',
                isNeg ? 'text-[var(--status-danger-fg)]' : 'text-[var(--status-success-fg)]',
              )}
            >
              {formatSignedQty(row.qty_delta)} {row.base_uom_code}
            </span>
          )
        },
      },
      {
        id: 'balanceAfter',
        header: t('stock.txs.col.balanceAfter'),
        align: 'right',
        cell: (row) => (
          <span className="font-mono text-xs font-medium text-foreground tabular-nums">
            {formatQty(row.balance_after)} {row.base_uom_code}
          </span>
        ),
      },
      {
        id: 'reference',
        header: t('stock.txs.col.reference'),
        cell: (row) => (
          <div className="min-w-0 space-y-0.5 text-xs">
            {row.reference_no && (
              <p className="font-mono break-all text-foreground tabular-nums">{row.reference_no}</p>
            )}
            {row.vendor_name && <p className="text-muted-foreground">{row.vendor_name}</p>}
            {row.work_order_no && (
              <p className="font-mono text-muted-foreground tabular-nums">{row.work_order_no}</p>
            )}
            {!row.reference_no && !row.vendor_name && !row.work_order_no && (
              <span className="text-muted-foreground">—</span>
            )}
          </div>
        ),
      },
      {
        id: 'actor',
        header: t('stock.txs.col.actor'),
        cell: (row) => (
          <div className="min-w-0 space-y-0.5">
            <p className="text-xs font-medium text-foreground">{row.created_by_name || '—'}</p>
            <p className="font-mono text-[11px] text-muted-foreground tabular-nums">
              {formatDate(row.created_at)}
            </p>
          </div>
        ),
      },
    ],
    [t, locale, formatDate],
  )

  const totalTinted = summary.total_items > 0
  const activeTinted = summary.active_items > 0
  const lowTinted = summary.low_stock_items > 0
  const warehouseTinted = summary.warehouse_count > 0

  return (
    <div className="space-y-5">
      {/* Page Header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0 space-y-1">
          <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
            {t('stock.page.title')}
          </h1>
          <p className="text-sm text-muted-foreground">{t('stock.page.subtitle')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={reloadAll}
            className="min-h-11 sm:min-h-9"
          >
            <RefreshCw className="size-4" aria-hidden="true" />
            {t('stock.page.refresh')}
          </Button>
          {canManage && (
            <>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setTxModalState({ open: true })}
                className="min-h-11 sm:min-h-9"
              >
                <ArrowLeftRight className="size-4" aria-hidden="true" />
                {t('stock.page.recordTxCta')}
              </Button>
              <Button
                type="button"
                size="sm"
                onClick={() => setItemModalState({ open: true, item: null })}
                className="min-h-11 sm:min-h-9"
              >
                <Plus className="size-4" aria-hidden="true" />
                {t('stock.page.addItemCta')}
              </Button>
            </>
          )}
        </div>
      </div>

      {/* 4 High-Contrast KPI Summary Cards */}
      <section
        aria-label={t('stock.kpi.groupAria')}
        className="grid grid-cols-2 gap-3 lg:grid-cols-4"
      >
        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            totalTinted
              ? 'border-[var(--accent-border)] bg-[var(--accent)] text-[var(--primary)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                totalTinted ? 'text-[var(--primary)]' : 'text-muted-foreground',
              )}
            >
              {t('stock.kpi.totalItems')}
            </span>
            <Boxes
              className={cn(
                'size-4 shrink-0',
                totalTinted ? 'text-[var(--primary)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p className="mt-2 font-mono text-2xl font-bold tabular-nums" data-testid="kpi-total-items">
            {summary.total_items}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            activeTinted
              ? 'border-[var(--status-info-border)] bg-[var(--status-info-bg)] text-[var(--status-info-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                activeTinted ? 'text-[var(--status-info-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('stock.kpi.activeItems')}
            </span>
            <CheckCircle2
              className={cn(
                'size-4 shrink-0',
                activeTinted ? 'text-[var(--status-info-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold tabular-nums"
            data-testid="kpi-active-items"
          >
            {summary.active_items}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            lowTinted
              ? 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                lowTinted ? 'text-[var(--status-warning-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('stock.kpi.lowStockItems')}
            </span>
            <AlertTriangle
              className={cn(
                'size-4 shrink-0',
                lowTinted ? 'text-[var(--status-warning-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p className="mt-2 font-mono text-2xl font-bold tabular-nums" data-testid="kpi-low-stock">
            {summary.low_stock_items}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            warehouseTinted
              ? 'border-[var(--status-success-border)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                warehouseTinted ? 'text-[var(--status-success-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('stock.kpi.warehouseCount')}
            </span>
            <Warehouse
              className={cn(
                'size-4 shrink-0',
                warehouseTinted ? 'text-[var(--status-success-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold tabular-nums"
            data-testid="kpi-warehouses"
          >
            {summary.warehouse_count}
          </p>
        </div>
      </section>

      {/* 3 Main Tabs */}
      <Tabs value={activeTab} onValueChange={(v) => setActiveTab(v as StockTab)}>
        <TabsList variant="line" aria-label={t('stock.tabs.aria')}>
          <TabsTrigger value="items" className="min-h-11 sm:min-h-10">
            {t('stock.tabs.items')}
          </TabsTrigger>
          <TabsTrigger value="balances" className="min-h-11 sm:min-h-10">
            {t('stock.tabs.balances')}
          </TabsTrigger>
          <TabsTrigger value="transactions" className="min-h-11 sm:min-h-10">
            {t('stock.tabs.transactions')}
          </TabsTrigger>
        </TabsList>

        {/* Tab 1: Item Spare Part */}
        <TabsContent value="items" className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-1 flex-wrap items-center gap-2">
              <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
                <Search
                  className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
                  aria-hidden="true"
                />
                <Input
                  type="search"
                  value={itemSearchInput}
                  onChange={(e) => setItemSearchInput(e.target.value)}
                  placeholder={t('stock.filter.searchItemsPlaceholder')}
                  aria-label={t('stock.filter.searchItemsAria')}
                  className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
                />
              </div>

              <Button
                type="button"
                variant={itemLowStockOnly ? 'default' : 'outline'}
                size="sm"
                aria-pressed={itemLowStockOnly}
                onClick={() => {
                  setItemLowStockOnly((v) => !v)
                  setItemOffset(0)
                }}
                className="min-h-11 sm:min-h-9"
              >
                <AlertTriangle className="size-4" aria-hidden="true" />
                {t('stock.filter.lowStockOnly')}
              </Button>

              {hasItemFilters && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setItemSearchInput('')
                    setItemDebouncedQ('')
                    setItemLowStockOnly(false)
                    setItemOffset(0)
                  }}
                  className="min-h-11 sm:min-h-9"
                >
                  <X className="size-4" aria-hidden="true" />
                  {t('stock.filter.reset')}
                </Button>
              )}
            </div>

            <span className="text-xs text-muted-foreground">
              {t('stock.page.itemsCount', { count: itemsTotal })}
            </span>
          </div>

          {itemsState.kind === 'loading' ? (
            <div className="space-y-2" role="status" aria-label={t('stock.page.loading')}>
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-16 w-full" />
              <Skeleton className="h-16 w-full" />
            </div>
          ) : itemsState.kind === 'error' ? (
            <LoadStatus state={itemsState} onRetry={reloadItems} />
          ) : isMobile ? (
            items.length === 0 ? (
              <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
                {hasItemFilters ? t('stock.items.emptyFiltered') : t('stock.items.empty')}
              </div>
            ) : (
              <div className="space-y-3" data-testid="stock-items-mobile-list">
                {items.map((row) => (
                  <article
                    key={row.id}
                    className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold break-all text-foreground tabular-nums">
                        {row.sku}
                      </span>
                      <Badge
                        variant={
                          !row.is_active ? 'neutral' : row.is_low_stock ? 'warning' : 'success'
                        }
                        dot
                      >
                        {!row.is_active
                          ? t('stock.items.status.inactive')
                          : row.is_low_stock
                            ? t('stock.items.status.low')
                            : t('stock.items.status.safe')}
                      </Badge>
                    </div>

                    <div className="space-y-0.5">
                      <p className="text-sm font-semibold text-foreground">{row.name}</p>
                      <p className="text-xs text-muted-foreground">
                        {row.category || '—'} · {row.base_uom_code}
                      </p>
                    </div>

                    <div className="grid grid-cols-2 gap-2 rounded-md border border-[var(--border-subtle)] bg-muted/20 p-2.5 text-xs">
                      <div>
                        <span className="text-muted-foreground">{t('stock.items.col.totalQty')}</span>
                        <p className="font-mono text-sm font-semibold text-foreground tabular-nums">
                          {formatQty(row.total_qty)} {row.base_uom_code}
                        </p>
                      </div>
                      <div>
                        <span className="text-muted-foreground">{t('stock.items.col.minStock')}</span>
                        <p className="font-mono text-sm font-medium text-muted-foreground tabular-nums">
                          {formatQty(row.min_stock)} {row.base_uom_code}
                        </p>
                      </div>
                    </div>

                    <div className="flex flex-wrap gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="min-h-11 flex-1"
                        onClick={() => setDetailTarget({ id: row.id, initial: row })}
                        aria-label={`${t('stock.items.action.detail')} ${row.sku}`}
                      >
                        <Eye className="size-4" aria-hidden="true" />
                        {t('stock.items.action.detail')}
                      </Button>
                      {canManage && (
                        <Button
                          type="button"
                          size="sm"
                          className="min-h-11 flex-1"
                          onClick={() => setTxModalState({ open: true, itemId: row.id })}
                          aria-label={`${t('stock.items.action.tx')} ${row.sku}`}
                        >
                          <ArrowLeftRight className="size-4" aria-hidden="true" />
                          {t('stock.items.action.tx')}
                        </Button>
                      )}
                    </div>
                  </article>
                ))}
              </div>
            )
          ) : items.length === 0 ? (
            <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
              {hasItemFilters ? t('stock.items.emptyFiltered') : t('stock.items.empty')}
            </div>
          ) : (
            <DataTable
              caption={t('stock.items.tableCaption')}
              rows={items}
              rowKey={(r) => r.id}
              columns={itemColumns}
            />
          )}

          {itemsTotal > PAGE_SIZE && (
            <Pager
              offset={itemOffset}
              pageSize={PAGE_SIZE}
              total={itemsTotal}
              onChange={setItemOffset}
            />
          )}
        </TabsContent>

        {/* Tab 2: Saldo per Gudang */}
        <TabsContent value="balances" className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-1 flex-wrap items-center gap-2">
              <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
                <Search
                  className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
                  aria-hidden="true"
                />
                <Input
                  type="search"
                  value={balSearchInput}
                  onChange={(e) => setBalSearchInput(e.target.value)}
                  placeholder={t('stock.filter.searchBalancesPlaceholder')}
                  aria-label={t('stock.filter.searchBalancesAria')}
                  className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
                />
              </div>

              {warehouses.length > 0 && (
                <Select
                  value={balWarehouseId || ALL_VALUE}
                  onValueChange={(v) => {
                    setBalWarehouseId(v === ALL_VALUE ? '' : v)
                    setBalOffset(0)
                  }}
                >
                  <SelectTrigger
                    aria-label={t('stock.filter.warehouseLabel')}
                    className="min-h-11 w-[190px] sm:min-h-9"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL_VALUE}>{t('stock.filter.warehouseAll')}</SelectItem>
                    {warehouses.map((w) => (
                      <SelectItem key={w.id} value={w.id}>
                        {w.code} · {w.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}

              <Button
                type="button"
                variant={balLowStockOnly ? 'default' : 'outline'}
                size="sm"
                aria-pressed={balLowStockOnly}
                onClick={() => {
                  setBalLowStockOnly((v) => !v)
                  setBalOffset(0)
                }}
                className="min-h-11 sm:min-h-9"
              >
                <AlertTriangle className="size-4" aria-hidden="true" />
                {t('stock.filter.lowStockOnly')}
              </Button>

              {hasBalanceFilters && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setBalSearchInput('')
                    setBalDebouncedQ('')
                    setBalWarehouseId('')
                    setBalLowStockOnly(false)
                    setBalOffset(0)
                  }}
                  className="min-h-11 sm:min-h-9"
                >
                  <X className="size-4" aria-hidden="true" />
                  {t('stock.filter.reset')}
                </Button>
              )}
            </div>

            <span className="text-xs text-muted-foreground">
              {t('stock.page.balancesCount', { count: balancesTotal })}
            </span>
          </div>

          {balancesState.kind === 'loading' ? (
            <div className="space-y-2" role="status" aria-label={t('stock.page.loading')}>
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-16 w-full" />
              <Skeleton className="h-16 w-full" />
            </div>
          ) : balancesState.kind === 'error' ? (
            <LoadStatus state={balancesState} onRetry={reloadBalances} />
          ) : isMobile ? (
            balances.length === 0 ? (
              <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
                {hasBalanceFilters ? t('stock.balances.emptyFiltered') : t('stock.balances.empty')}
              </div>
            ) : (
              <div className="space-y-3" data-testid="stock-balances-mobile-list">
                {balances.map((row) => (
                  <article
                    key={row.id}
                    className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold break-all text-foreground tabular-nums">
                        {row.sku}
                      </span>
                      <Badge variant={row.is_low_stock ? 'warning' : 'success'} dot>
                        {row.is_low_stock
                          ? t('stock.items.status.low')
                          : t('stock.items.status.safe')}
                      </Badge>
                    </div>

                    <div className="space-y-0.5">
                      <p className="text-sm font-semibold text-foreground">{row.item_name}</p>
                      <p className="text-xs text-muted-foreground">
                        {row.warehouse_code} · {row.warehouse_name} ({row.site_name})
                      </p>
                    </div>

                    <div className="grid grid-cols-2 gap-2 rounded-md border border-[var(--border-subtle)] bg-muted/20 p-2.5 text-xs">
                      <div>
                        <span className="text-muted-foreground">{t('stock.balances.col.qty')}</span>
                        <p className="font-mono text-sm font-semibold text-foreground tabular-nums">
                          {formatQty(row.qty)} {row.base_uom_code}
                        </p>
                      </div>
                      <div>
                        <span className="text-muted-foreground">
                          {t('stock.balances.col.minStock')}
                        </span>
                        <p className="font-mono text-sm font-medium text-muted-foreground tabular-nums">
                          {formatQty(row.min_stock)} {row.base_uom_code}
                        </p>
                      </div>
                    </div>

                    {canManage && (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="min-h-11 w-full"
                        onClick={() =>
                          setTxModalState({
                            open: true,
                            itemId: row.stock_item_id,
                            warehouseId: row.warehouse_location_id,
                          })
                        }
                      >
                        <ArrowLeftRight className="size-4" aria-hidden="true" />
                        {t('stock.items.action.tx')}
                      </Button>
                    )}
                  </article>
                ))}
              </div>
            )
          ) : balances.length === 0 ? (
            <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
              {hasBalanceFilters ? t('stock.balances.emptyFiltered') : t('stock.balances.empty')}
            </div>
          ) : (
            <DataTable
              caption={t('stock.balances.tableCaption')}
              rows={balances}
              rowKey={(r) => r.id}
              columns={balanceColumns}
            />
          )}

          {balancesTotal > PAGE_SIZE && (
            <Pager
              offset={balOffset}
              pageSize={PAGE_SIZE}
              total={balancesTotal}
              onChange={setBalOffset}
            />
          )}
        </TabsContent>

        {/* Tab 3: Riwayat Transaksi */}
        <TabsContent value="transactions" className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-1 flex-wrap items-center gap-2">
              <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
                <Search
                  className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
                  aria-hidden="true"
                />
                <Input
                  type="search"
                  value={txSearchInput}
                  onChange={(e) => setTxSearchInput(e.target.value)}
                  placeholder={t('stock.filter.searchTxsPlaceholder')}
                  aria-label={t('stock.filter.searchTxsAria')}
                  className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
                />
              </div>

              <Select
                value={txTypeFilter || ALL_VALUE}
                onValueChange={(v) => {
                  setTxTypeFilter(v === ALL_VALUE ? '' : (v as StockTxType))
                  setTxOffset(0)
                }}
              >
                <SelectTrigger
                  aria-label={t('stock.filter.txTypeLabel')}
                  className="min-h-11 w-[160px] sm:min-h-9"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL_VALUE}>{t('stock.filter.txTypeAll')}</SelectItem>
                  {STOCK_TX_TYPES.map((type) => (
                    <SelectItem key={type} value={type}>
                      {formatTxType(type, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>

              {warehouses.length > 0 && (
                <Select
                  value={txWarehouseId || ALL_VALUE}
                  onValueChange={(v) => {
                    setTxWarehouseId(v === ALL_VALUE ? '' : v)
                    setTxOffset(0)
                  }}
                >
                  <SelectTrigger
                    aria-label={t('stock.filter.warehouseLabel')}
                    className="min-h-11 w-[190px] sm:min-h-9"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL_VALUE}>{t('stock.filter.warehouseAll')}</SelectItem>
                    {warehouses.map((w) => (
                      <SelectItem key={w.id} value={w.id}>
                        {w.code} · {w.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}

              {hasTxFilters && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setTxSearchInput('')
                    setTxDebouncedQ('')
                    setTxTypeFilter('')
                    setTxWarehouseId('')
                    setTxOffset(0)
                  }}
                  className="min-h-11 sm:min-h-9"
                >
                  <X className="size-4" aria-hidden="true" />
                  {t('stock.filter.reset')}
                </Button>
              )}
            </div>

            <span className="text-xs text-muted-foreground">
              {t('stock.page.txsCount', { count: txsTotal })}
            </span>
          </div>

          {txsState.kind === 'loading' ? (
            <div className="space-y-2" role="status" aria-label={t('stock.page.loading')}>
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-16 w-full" />
              <Skeleton className="h-16 w-full" />
            </div>
          ) : txsState.kind === 'error' ? (
            <LoadStatus state={txsState} onRetry={reloadTxs} />
          ) : isMobile ? (
            txs.length === 0 ? (
              <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
                {hasTxFilters ? t('stock.txs.emptyFiltered') : t('stock.txs.empty')}
              </div>
            ) : (
              <div className="space-y-3" data-testid="stock-txs-mobile-list">
                {txs.map((row) => {
                  const isNeg = row.qty_delta.trim().startsWith('-')
                  return (
                    <article
                      key={row.id}
                      className="space-y-2.5 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold break-all text-foreground tabular-nums">
                          {row.tx_no}
                        </span>
                        <Badge variant={txTypeBadgeVariant(row.tx_type)} dot>
                          {formatTxType(row.tx_type, locale)}
                        </Badge>
                      </div>

                      <div className="space-y-0.5">
                        <p className="text-sm font-semibold text-foreground">{row.item_name}</p>
                        <p className="font-mono text-xs break-all text-muted-foreground tabular-nums">
                          {row.sku}
                        </p>
                      </div>

                      <div className="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
                        <span>{row.warehouse_name}</span>
                        {row.tx_type === 'TRANSFER' && row.destination_warehouse_name && (
                          <>
                            <ArrowRight className="size-3.5 shrink-0" aria-hidden="true" />
                            <span>{row.destination_warehouse_name}</span>
                          </>
                        )}
                      </div>

                      <div className="grid grid-cols-2 gap-2 rounded-md border border-[var(--border-subtle)] bg-muted/20 p-2.5 text-xs">
                        <div>
                          <span className="text-muted-foreground">{t('stock.txs.col.delta')}</span>
                          <p
                            className={cn(
                              'font-mono text-sm font-semibold tabular-nums',
                              isNeg
                                ? 'text-[var(--status-danger-fg)]'
                                : 'text-[var(--status-success-fg)]',
                            )}
                          >
                            {formatSignedQty(row.qty_delta)} {row.base_uom_code}
                          </p>
                        </div>
                        <div>
                          <span className="text-muted-foreground">
                            {t('stock.txs.col.balanceAfter')}
                          </span>
                          <p className="font-mono text-sm font-medium text-foreground tabular-nums">
                            {formatQty(row.balance_after)} {row.base_uom_code}
                          </p>
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-muted-foreground">
                        <span>
                          {row.reference_no || row.vendor_name || row.work_order_no || '—'}
                        </span>
                        <span className="font-mono tabular-nums">
                          {row.created_by_name ? `${row.created_by_name} · ` : ''}
                          {formatDate(row.created_at)}
                        </span>
                      </div>
                    </article>
                  )
                })}
              </div>
            )
          ) : txs.length === 0 ? (
            <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
              {hasTxFilters ? t('stock.txs.emptyFiltered') : t('stock.txs.empty')}
            </div>
          ) : (
            <DataTable
              caption={t('stock.txs.tableCaption')}
              rows={txs}
              rowKey={(r) => r.id}
              columns={txColumns}
            />
          )}

          {txsTotal > PAGE_SIZE && (
            <Pager
              offset={txOffset}
              pageSize={PAGE_SIZE}
              total={txsTotal}
              onChange={setTxOffset}
            />
          )}
        </TabsContent>
      </Tabs>

      {/* Create / Edit Item Modal */}
      <StockItemModal
        open={itemModalState.open}
        onOpenChange={(open) => setItemModalState((prev) => ({ ...prev, open }))}
        token={token}
        item={itemModalState.item}
        onSaved={() => {
          reloadAll()
        }}
      />

      {/* Record Transaction Modal */}
      <StockTransactionModal
        open={txModalState.open}
        onOpenChange={(open) => setTxModalState((prev) => ({ ...prev, open }))}
        token={token}
        canMove={canMove}
        canAdjust={canAdjust}
        warehouses={warehouses}
        initialItemId={txModalState.itemId}
        initialWarehouseId={txModalState.warehouseId}
        onRecorded={() => {
          reloadAll()
        }}
      />

      {/* Item Detail Modal */}
      <StockItemDetailModal
        itemId={detailTarget?.id ?? null}
        initialItem={detailTarget?.initial}
        token={token}
        canManage={canManage}
        reloadNonce={detailReloadNonce}
        onClose={() => setDetailTarget(null)}
        onEdit={(item) => {
          setItemModalState({ open: true, item })
        }}
        onTransact={(itemId, warehouseId) => {
          setTxModalState({ open: true, itemId, warehouseId })
        }}
      />
    </div>
  )
}
