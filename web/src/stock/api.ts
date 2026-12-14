// Client for /api/v1/stock (issue #22, spare part stock: items, warehouse balances, transactions).

import type { BadgeProps } from '@/components/ui/badge'
import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export type StockTxType = 'MASUK' | 'KELUAR' | 'TRANSFER' | 'PENYESUAIAN'

export const STOCK_TX_TYPES: readonly StockTxType[] = [
  'MASUK',
  'KELUAR',
  'TRANSFER',
  'PENYESUAIAN',
]

export interface StockUoM {
  id: string
  code: string
  name: string
  is_active: boolean
  created_at: string
  updated_at: string
}

export interface CreateUoMInput {
  code: string
  name: string
}

export interface WarehouseOption {
  id: string
  code: string
  name: string
  site_id: string
  site_code: string
  site_name: string
  company_id: string
}

export interface StockItemSummary {
  total_items: number
  active_items: number
  low_stock_items: number
  warehouse_count: number
}

export interface StockItem {
  id: string
  sku: string
  name: string
  base_uom_id: string
  base_uom_code: string
  base_uom_name: string
  category: string
  min_stock: string
  default_unit_cost: string | null
  notes: string
  is_active: boolean
  total_qty: string
  warehouse_count: number
  is_low_stock: boolean
  version: number
  created_at: string
  updated_at: string
}

export interface ItemBalance {
  warehouse_location_id: string
  warehouse_code: string
  warehouse_name: string
  site_id: string
  site_code: string
  site_name: string
  company_id: string
  qty: string
  updated_at: string
}

export interface StockItemDetail extends StockItem {
  balances: ItemBalance[]
}

export interface StockItemListResponse {
  items: StockItem[]
  total: number
  summary: StockItemSummary
}

export interface StockItemListFilter {
  q?: string
  category?: string
  only_active?: boolean
  low_stock_only?: boolean
  limit?: number
  offset?: number
}

export interface CreateStockItemInput {
  sku: string
  name: string
  base_uom_id: string
  category?: string
  min_stock?: string
  default_unit_cost?: string | null
  notes?: string
}

export interface UpdateStockItemInput {
  version: number
  name: string
  category?: string
  min_stock?: string
  default_unit_cost?: string | null
  notes?: string
  is_active?: boolean
}

export interface BalanceRow {
  id: string
  stock_item_id: string
  sku: string
  item_name: string
  category: string
  base_uom_code: string
  min_stock: string
  warehouse_location_id: string
  warehouse_code: string
  warehouse_name: string
  site_id: string
  site_code: string
  site_name: string
  company_id: string
  qty: string
  is_low_stock: boolean
  updated_at: string
}

export interface BalanceListFilter {
  stock_item_id?: string
  warehouse_location_id?: string
  site_id?: string
  low_stock_only?: boolean
  q?: string
  limit?: number
  offset?: number
}

export interface BalanceListResponse {
  items: BalanceRow[]
  total: number
}

export interface StockTransaction {
  id: string
  tx_no: string
  tx_type: StockTxType
  stock_item_id: string
  sku: string
  item_name: string
  base_uom_code: string
  warehouse_location_id: string
  warehouse_code: string
  warehouse_name: string
  destination_warehouse_location_id: string | null
  destination_warehouse_code: string
  destination_warehouse_name: string
  company_id: string
  site_id: string
  site_code: string
  site_name: string
  destination_site_id: string | null
  destination_site_code: string
  destination_site_name: string
  vendor_id: string | null
  vendor_name: string
  work_order_id: string | null
  work_order_no: string
  qty_delta: string
  balance_after: string
  unit_cost: string | null
  reference_no: string
  notes: string
  created_by: string
  created_by_name: string
  created_at: string
}

export interface TransactionListFilter {
  stock_item_id?: string
  warehouse_location_id?: string
  site_id?: string
  tx_type?: StockTxType | ''
  work_order_id?: string
  q?: string
  limit?: number
  offset?: number
}

export interface TransactionListResponse {
  items: StockTransaction[]
  total: number
}

export interface RecordStockTransactionInput {
  tx_type: StockTxType
  stock_item_id: string
  warehouse_location_id: string
  destination_warehouse_location_id?: string | null
  vendor_id?: string | null
  work_order_id?: string | null
  qty: string
  unit_cost?: string | null
  reference_no?: string
  notes?: string
}

const base = '/api/v1/stock'

function buildQuery(params: Record<string, string | number | boolean | undefined>): string {
  const qs = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '') {
      qs.set(k, String(v))
    }
  }
  const s = qs.toString()
  return s ? `?${s}` : ''
}

export const stockApi = {
  listUoMs: (t: string, signal?: AbortSignal) =>
    call<{ items: StockUoM[] }>(t, 'GET', `${base}/uoms`, undefined, signal),

  createUoM: (t: string, input: CreateUoMInput) =>
    call<StockUoM>(t, 'POST', `${base}/uoms`, input),

  listWarehouses: (t: string, signal?: AbortSignal) =>
    call<{ items: WarehouseOption[] }>(t, 'GET', `${base}/warehouses`, undefined, signal),

  listItems: (t: string, filter: StockItemListFilter = {}, signal?: AbortSignal) =>
    call<StockItemListResponse>(
      t,
      'GET',
      `${base}/items${buildQuery({
        q: filter.q?.trim() || undefined,
        category: filter.category?.trim() || undefined,
        only_active: filter.only_active ? true : undefined,
        low_stock_only: filter.low_stock_only ? true : undefined,
        limit: filter.limit,
        offset: filter.offset,
      })}`,
      undefined,
      signal,
    ),

  createItem: (t: string, input: CreateStockItemInput) =>
    call<StockItem>(t, 'POST', `${base}/items`, input),

  getItem: (t: string, id: string, signal?: AbortSignal) =>
    call<StockItemDetail>(t, 'GET', `${base}/items/${encodeURIComponent(id)}`, undefined, signal),

  updateItem: (t: string, id: string, input: UpdateStockItemInput) =>
    call<StockItem>(t, 'PATCH', `${base}/items/${encodeURIComponent(id)}`, input),

  listBalances: (t: string, filter: BalanceListFilter = {}, signal?: AbortSignal) =>
    call<BalanceListResponse>(
      t,
      'GET',
      `${base}/balances${buildQuery({
        stock_item_id: filter.stock_item_id || undefined,
        warehouse_location_id: filter.warehouse_location_id || undefined,
        site_id: filter.site_id || undefined,
        low_stock_only: filter.low_stock_only ? true : undefined,
        q: filter.q?.trim() || undefined,
        limit: filter.limit,
        offset: filter.offset,
      })}`,
      undefined,
      signal,
    ),

  listTransactions: (t: string, filter: TransactionListFilter = {}, signal?: AbortSignal) =>
    call<TransactionListResponse>(
      t,
      'GET',
      `${base}/transactions${buildQuery({
        stock_item_id: filter.stock_item_id || undefined,
        warehouse_location_id: filter.warehouse_location_id || undefined,
        site_id: filter.site_id || undefined,
        tx_type: filter.tx_type || undefined,
        work_order_id: filter.work_order_id || undefined,
        q: filter.q?.trim() || undefined,
        limit: filter.limit,
        offset: filter.offset,
      })}`,
      undefined,
      signal,
    ),

  recordTransaction: (t: string, input: RecordStockTransactionInput) =>
    call<StockTransaction>(t, 'POST', `${base}/transactions`, input),
}

/**
 * Formats a decimal quantity string cleanly by stripping insignificant trailing
 * fractional zeros (e.g. "10.000" -> "10", "2.500" -> "2.5", "-0.000" -> "0").
 */
export function formatQty(raw: string | number | null | undefined): string {
  if (raw === null || raw === undefined) return '0'
  const str = String(raw).trim()
  if (!str) return '0'
  if (!/^-?\d+(\.\d+)?$/.test(str)) return str

  const negative = str.startsWith('-')
  const unsigned = negative ? str.slice(1) : str
  const [intPartRaw, fracPartRaw] = unsigned.split('.')
  const intPart = intPartRaw.replace(/^0+(?=\d)/, '') || '0'
  const fracPart = fracPartRaw ? fracPartRaw.replace(/0+$/, '') : ''
  const normalized = fracPart ? `${intPart}.${fracPart}` : intPart

  if (normalized === '0') return '0'
  return negative ? `-${normalized}` : normalized
}

/** Formats a signed quantity delta with explicit `+` or `-` sign (e.g. "+10", "-2.5"). */
export function formatSignedQty(raw: string | number | null | undefined): string {
  const formatted = formatQty(raw)
  if (formatted === '0' || formatted.startsWith('-')) return formatted
  return `+${formatted}`
}

export function formatTxType(txType: StockTxType, locale: Locale = 'id'): string {
  const idMap: Record<StockTxType, string> = {
    MASUK: 'Masuk',
    KELUAR: 'Keluar',
    TRANSFER: 'Transfer',
    PENYESUAIAN: 'Penyesuaian',
  }
  const enMap: Record<StockTxType, string> = {
    MASUK: 'Inbound',
    KELUAR: 'Outbound',
    TRANSFER: 'Transfer',
    PENYESUAIAN: 'Adjustment',
  }
  return (locale === 'en' ? enMap : idMap)[txType] ?? txType.replaceAll('_', ' ')
}

export function txTypeBadgeVariant(txType: StockTxType): NonNullable<BadgeProps['variant']> {
  switch (txType) {
    case 'MASUK':
      return 'success'
    case 'KELUAR':
      return 'warning'
    case 'TRANSFER':
      return 'info'
    case 'PENYESUAIAN':
      return 'accent'
    default:
      return 'neutral'
  }
}

export function stockErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      switch (err.code) {
        case 'insufficient_stock':
          return 'Warehouse balance is insufficient for this transaction (balance cannot go negative).'
        case 'not_warehouse':
          return 'The selected location is not an active Warehouse.'
        case 'duplicate':
          return 'This SKU or unit code is already in use.'
        case 'version_conflict':
          return 'This stock item was updated by someone else. Please reload to get the latest version.'
        case 'not_found':
          return 'Stock record not found or outside your access scope.'
        case 'busy':
          return 'This stock record is currently being updated by someone else. Please try again shortly.'
      }
    } else {
      switch (err.code) {
        case 'insufficient_stock':
          return 'Saldo gudang tidak mencukupi untuk transaksi ini (saldo tidak boleh minus).'
        case 'not_warehouse':
          return 'Lokasi yang dipilih bukan bertipe Gudang aktif.'
        case 'duplicate':
          return 'Kode SKU atau satuan sudah digunakan.'
        case 'version_conflict':
          return 'Data item stok sudah diubah pengguna lain. Muat ulang untuk melihat versi terbaru.'
        case 'not_found':
          return 'Data stok tidak ditemukan atau berada di luar cakupan akses Anda.'
        case 'busy':
          return 'Data stok sedang diproses pengguna lain. Coba lagi sebentar.'
      }
    }
  }
  return errorMessage(err, locale)
}
