import { useEffect, useMemo, useRef, useState } from 'react'
import { AlertCircle } from 'lucide-react'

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
import { ApiError } from '@/org/api'
import { vendorApi, type Vendor } from '@/vendors/api'

import {
  formatTxType,
  stockApi,
  stockErrorMessage,
  type RecordStockTransactionInput,
  type StockItem,
  type StockTransaction,
  type StockTxType,
  type WarehouseOption,
} from './api'

const NONE_VALUE = '__none__'
const QTY_POS_RE = /^[0-9]{1,11}(\.[0-9]{1,3})?$/
const QTY_SIGNED_RE = /^[+-]?[0-9]{1,11}(\.[0-9]{1,3})?$/
const COST_RE = /^[0-9]{1,16}(\.[0-9]{1,2})?$/

function isZeroDecimal(raw: string): boolean {
  const cleaned = raw.replace(/^[+-]/, '')
  return /^0+(\.0+)?$/.test(cleaned)
}

interface StockTransactionModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  canMove: boolean
  canAdjust: boolean
  warehouses: WarehouseOption[]
  initialItemId?: string
  initialWarehouseId?: string
  onRecorded: (tx: StockTransaction) => void
}

export function StockTransactionModal({
  open,
  onOpenChange,
  token,
  canMove,
  canAdjust,
  warehouses,
  initialItemId,
  initialWarehouseId,
  onRecorded,
}: StockTransactionModalProps) {
  if (!open) return null
  return (
    <StockTransactionModalInner
      key={`${initialItemId ?? ''}-${initialWarehouseId ?? ''}`}
      onOpenChange={onOpenChange}
      token={token}
      canMove={canMove}
      canAdjust={canAdjust}
      warehouses={warehouses}
      initialItemId={initialItemId}
      initialWarehouseId={initialWarehouseId}
      onRecorded={onRecorded}
    />
  )
}

function StockTransactionModalInner({
  onOpenChange,
  token,
  canMove,
  canAdjust,
  warehouses,
  initialItemId,
  initialWarehouseId,
  onRecorded,
}: Omit<StockTransactionModalProps, 'open'>) {
  const { locale, t } = useT()
  const { toast } = useToast()

  const allowedTxTypes = useMemo<StockTxType[]>(() => {
    const list: StockTxType[] = []
    if (canMove) list.push('MASUK', 'KELUAR', 'TRANSFER')
    if (canAdjust) list.push('PENYESUAIAN')
    return list
  }, [canMove, canAdjust])

  const [txType, setTxType] = useState<StockTxType>(() => allowedTxTypes[0] ?? 'MASUK')
  const [itemId, setItemId] = useState(initialItemId ?? '')
  const [warehouseId, setWarehouseId] = useState(initialWarehouseId ?? '')
  const [destWarehouseId, setDestWarehouseId] = useState('')
  const [vendorId, setVendorId] = useState('')
  const [qty, setQty] = useState('')
  const [unitCost, setUnitCost] = useState('')
  const [referenceNo, setReferenceNo] = useState('')
  const [notes, setNotes] = useState('')

  const [itemsState, setItemsState] = useState<{ loaded: boolean; items: StockItem[] }>({
    loaded: false,
    items: [],
  })
  const [vendors, setVendors] = useState<Vendor[]>([])

  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const formRef = useRef<HTMLFormElement>(null)

  useEffect(() => {
    const ctrl = new AbortController()
    stockApi
      .listItems(token, { only_active: true, limit: 200, offset: 0 }, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          setItemsState({ loaded: true, items: Array.isArray(res?.items) ? res.items : [] })
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) setItemsState({ loaded: true, items: [] })
      })

    vendorApi
      .list(token, { role: '', active: 'true', query: '' }, null, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          const list = Array.isArray(res?.items) ? res.items : []
          setVendors(list.filter((v) => v.is_active))
        }
      })
      .catch(() => {
        // Optional lookup; keep vendor dropdown gracefully empty if caller lacks access.
      })

    return () => ctrl.abort()
  }, [token])

  const selectedItem = useMemo(
    () => itemsState.items.find((it) => it.id === itemId) ?? null,
    [itemsState.items, itemId],
  )

  const destinationWarehouses = useMemo(
    () => warehouses.filter((w) => w.id !== warehouseId),
    [warehouses, warehouseId],
  )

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

  const handleTxTypeChange = (next: StockTxType) => {
    setTxType(next)
    if (next !== 'TRANSFER') setDestWarehouseId('')
    if (next !== 'MASUK') {
      setVendorId('')
      setUnitCost('')
    }
    clearError('tx_type', 'destination_warehouse_location_id', 'qty', 'unit_cost', 'notes')
  }

  const handleWarehouseChange = (nextId: string) => {
    setWarehouseId(nextId)
    if (destWarehouseId === nextId) {
      setDestWarehouseId('')
    }
    clearError('warehouse_location_id', 'destination_warehouse_location_id')
  }

  const validate = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    if (!txType) {
      errs.tx_type = t('stock.txForm.errTxTypeRequired')
    }
    if (!itemId) {
      errs.stock_item_id = t('stock.txForm.errItemRequired')
    }
    if (!warehouseId) {
      errs.warehouse_location_id = t('stock.txForm.errWarehouseRequired')
    }
    if (txType === 'TRANSFER') {
      if (!destWarehouseId) {
        errs.destination_warehouse_location_id = t('stock.txForm.errDestWarehouseRequired')
      } else if (destWarehouseId === warehouseId) {
        errs.destination_warehouse_location_id = t('stock.txForm.errSameWarehouse')
      }
    }

    const qtyTrim = qty.trim()
    if (!qtyTrim) {
      errs.qty = t('stock.txForm.errQtyRequired')
    } else if (txType === 'PENYESUAIAN') {
      if (!QTY_SIGNED_RE.test(qtyTrim) || isZeroDecimal(qtyTrim)) {
        errs.qty = t('stock.txForm.errQtyNonZero')
      }
    } else {
      if (!QTY_POS_RE.test(qtyTrim) || isZeroDecimal(qtyTrim)) {
        errs.qty = t('stock.txForm.errQtyPositive')
      }
    }

    if (txType === 'MASUK') {
      const costTrim = unitCost.trim()
      if (costTrim && !COST_RE.test(costTrim)) {
        errs.unit_cost = t('stock.txForm.errUnitCostInvalid')
      }
    }

    if (txType === 'PENYESUAIAN' && !notes.trim()) {
      errs.notes = t('stock.txForm.errNotesRequired')
    }

    return errs
  }

  const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const errs = validate()
    setFieldErrors(errs)
    if (Object.keys(errs).length > 0) {
      setFormError(t('stock.txForm.validationSummary'))
      const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
      firstInvalid?.focus()
      return
    }

    const normalizedQty = qty.trim().replace(/^\+/, '')
    const payload: RecordStockTransactionInput = {
      tx_type: txType,
      stock_item_id: itemId,
      warehouse_location_id: warehouseId,
      destination_warehouse_location_id: txType === 'TRANSFER' ? destWarehouseId : null,
      vendor_id: txType === 'MASUK' && vendorId ? vendorId : null,
      qty: normalizedQty,
      unit_cost: txType === 'MASUK' && unitCost.trim() ? unitCost.trim() : null,
      reference_no: referenceNo.trim() || undefined,
      notes: notes.trim() || undefined,
    }

    setSubmitting(true)
    setFormError('')
    try {
      const created = await stockApi.recordTransaction(token, payload)
      toast({
        title: t('stock.toast.txCreatedTitle'),
        description: t('stock.toast.txCreatedDesc', { txNo: created.tx_no }),
        variant: 'success',
      })
      onRecorded(created)
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && Object.keys(err.fields).length > 0) {
        const mapped: Record<string, string> = {}
        for (const [k, code] of Object.entries(err.fields)) {
          if (!code) continue
          if (k === 'stock_item_id') mapped.stock_item_id = t('stock.txForm.errItemRequired')
          else if (k === 'warehouse_location_id')
            mapped.warehouse_location_id = t('stock.txForm.errWarehouseRequired')
          else if (k === 'destination_warehouse_location_id')
            mapped.destination_warehouse_location_id =
              code === 'same_warehouse'
                ? t('stock.txForm.errSameWarehouse')
                : t('stock.txForm.errDestWarehouseRequired')
          else if (k === 'qty')
            mapped.qty =
              txType === 'PENYESUAIAN'
                ? t('stock.txForm.errQtyNonZero')
                : t('stock.txForm.errQtyPositive')
          else if (k === 'unit_cost') mapped.unit_cost = t('stock.txForm.errUnitCostInvalid')
          else if (k === 'notes') mapped.notes = t('stock.txForm.errNotesRequired')
          else mapped[k] = code.replaceAll('_', ' ')
        }
        setFieldErrors(mapped)
        setFormError(t('stock.txForm.validationSummary'))
      } else {
        const msg = stockErrorMessage(err, locale)
        setFormError(msg)
        toast({
          title: t('stock.toast.txSaveFailTitle'),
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
      <DialogContent className="flex max-h-[90vh] flex-col overflow-hidden sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('stock.txForm.title')}</DialogTitle>
          <DialogDescription>{t('stock.txForm.subtitle')}</DialogDescription>
        </DialogHeader>

        <form
          ref={formRef}
          noValidate
          onSubmit={handleSubmit}
          aria-label={t('stock.txForm.title')}
          className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden"
        >
          <div className="flex-1 space-y-4 overflow-y-auto pr-1">
            {formError && (
              <Alert variant="destructive" data-testid="tx-form-error">
                <AlertCircle className="size-4" aria-hidden="true" />
                <AlertDescription>{formError}</AlertDescription>
              </Alert>
            )}

            {/* Transaction Type */}
            <div className="space-y-1.5">
              <Label htmlFor="stock-tx-type">
                {t('stock.txForm.txType')}
                <FieldRequirement required />
              </Label>
              <Select
                value={txType}
                onValueChange={(v) => handleTxTypeChange(v as StockTxType)}
              >
                <SelectTrigger
                  id="stock-tx-type"
                  className="min-h-11 w-full sm:min-h-9"
                  aria-invalid={Boolean(fieldErrors.tx_type)}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {allowedTxTypes.map((type) => (
                    <SelectItem key={type} value={type}>
                      {formatTxType(type, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {/* Item Selector */}
            <div className="space-y-1.5">
              <Label htmlFor="stock-tx-item">
                {t('stock.txForm.item')}
                <FieldRequirement required />
              </Label>
              <Select
                value={itemId}
                onValueChange={(v) => {
                  setItemId(v)
                  clearError('stock_item_id')
                }}
                disabled={!itemsState.loaded}
              >
                <SelectTrigger
                  id="stock-tx-item"
                  className="min-h-11 w-full sm:min-h-9"
                  aria-invalid={Boolean(fieldErrors.stock_item_id)}
                  aria-describedby={fieldErrors.stock_item_id ? 'stock-tx-item-err' : undefined}
                >
                  <SelectValue
                    placeholder={
                      !itemsState.loaded
                        ? t('stock.txForm.itemLoading')
                        : t('stock.txForm.itemPlaceholder')
                    }
                  />
                </SelectTrigger>
                <SelectContent>
                  {itemsState.items.map((it) => (
                    <SelectItem key={it.id} value={it.id}>
                      {it.sku} · {it.name} ({it.base_uom_code})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {fieldErrors.stock_item_id && (
                <p id="stock-tx-item-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.stock_item_id}
                </p>
              )}
            </div>

            {/* Warehouse & Destination Warehouse */}
            <div className={txType === 'TRANSFER' ? 'grid gap-4 sm:grid-cols-2' : 'space-y-1.5'}>
              <div className="space-y-1.5">
                <Label htmlFor="stock-tx-warehouse">
                  {txType === 'TRANSFER'
                    ? t('stock.txForm.warehouseSource')
                    : t('stock.txForm.warehouse')}
                  <FieldRequirement required />
                </Label>
                <Select
                  value={warehouseId}
                  onValueChange={handleWarehouseChange}
                  disabled={warehouses.length === 0}
                >
                  <SelectTrigger
                    id="stock-tx-warehouse"
                    className="min-h-11 w-full sm:min-h-9"
                    aria-invalid={Boolean(fieldErrors.warehouse_location_id)}
                    aria-describedby={
                      fieldErrors.warehouse_location_id ? 'stock-tx-wh-err' : undefined
                    }
                  >
                    <SelectValue
                      placeholder={
                        warehouses.length === 0
                          ? t('stock.txForm.warehouseEmpty')
                          : t('stock.txForm.warehousePlaceholder')
                      }
                    />
                  </SelectTrigger>
                  <SelectContent>
                    {warehouses.map((w) => (
                      <SelectItem key={w.id} value={w.id}>
                        {w.code} · {w.name} ({w.site_name})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {fieldErrors.warehouse_location_id && (
                  <p id="stock-tx-wh-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.warehouse_location_id}
                  </p>
                )}
              </div>

              {txType === 'TRANSFER' && (
                <div className="space-y-1.5">
                  <Label htmlFor="stock-tx-dest-warehouse">
                    {t('stock.txForm.destWarehouse')}
                    <FieldRequirement required />
                  </Label>
                  <Select
                    value={destWarehouseId}
                    onValueChange={(v) => {
                      setDestWarehouseId(v)
                      clearError('destination_warehouse_location_id')
                    }}
                    disabled={destinationWarehouses.length === 0}
                  >
                    <SelectTrigger
                      id="stock-tx-dest-warehouse"
                      className="min-h-11 w-full sm:min-h-9"
                      aria-invalid={Boolean(fieldErrors.destination_warehouse_location_id)}
                      aria-describedby={
                        fieldErrors.destination_warehouse_location_id
                          ? 'stock-tx-dest-wh-err'
                          : undefined
                      }
                    >
                      <SelectValue placeholder={t('stock.txForm.destWarehousePlaceholder')} />
                    </SelectTrigger>
                    <SelectContent>
                      {destinationWarehouses.map((w) => (
                        <SelectItem key={w.id} value={w.id}>
                          {w.code} · {w.name} ({w.site_name})
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {fieldErrors.destination_warehouse_location_id && (
                    <p
                      id="stock-tx-dest-wh-err"
                      role="alert"
                      className="text-xs text-destructive"
                    >
                      {fieldErrors.destination_warehouse_location_id}
                    </p>
                  )}
                </div>
              )}
            </div>

            {/* Qty & Unit Cost (MASUK) */}
            <div className={txType === 'MASUK' ? 'grid gap-4 sm:grid-cols-2' : 'space-y-1.5'}>
              <div className="space-y-1.5">
                <Label htmlFor="stock-tx-qty">
                  {txType === 'PENYESUAIAN' ? t('stock.txForm.qtyAdjust') : t('stock.txForm.qty')}
                  {selectedItem ? ` (${selectedItem.base_uom_code})` : ''}
                  <FieldRequirement required />
                </Label>
                <Input
                  id="stock-tx-qty"
                  inputMode={txType === 'PENYESUAIAN' ? 'text' : 'decimal'}
                  value={qty}
                  onChange={(e) => {
                    setQty(e.target.value)
                    clearError('qty')
                  }}
                  placeholder={
                    txType === 'PENYESUAIAN'
                      ? t('stock.txForm.qtyAdjustPlaceholder')
                      : t('stock.txForm.qtyPlaceholder')
                  }
                  aria-invalid={Boolean(fieldErrors.qty)}
                  aria-describedby={fieldErrors.qty ? 'stock-tx-qty-err' : undefined}
                  className="min-h-11 font-mono text-base tabular-nums sm:min-h-9 sm:text-sm"
                />
                {txType === 'PENYESUAIAN' && (
                  <p className="text-xs text-muted-foreground">{t('stock.txForm.qtyAdjustHint')}</p>
                )}
                {fieldErrors.qty && (
                  <p id="stock-tx-qty-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.qty}
                  </p>
                )}
              </div>

              {txType === 'MASUK' && (
                <div className="space-y-1.5">
                  <Label htmlFor="stock-tx-unit-cost">
                    {t('stock.txForm.unitCost')}
                    <FieldRequirement />
                  </Label>
                  <Input
                    id="stock-tx-unit-cost"
                    inputMode="decimal"
                    value={unitCost}
                    onChange={(e) => {
                      setUnitCost(e.target.value)
                      clearError('unit_cost')
                    }}
                    placeholder={t('stock.txForm.unitCostPlaceholder')}
                    aria-invalid={Boolean(fieldErrors.unit_cost)}
                    aria-describedby={fieldErrors.unit_cost ? 'stock-tx-cost-err' : undefined}
                    className="min-h-11 font-mono text-base tabular-nums sm:min-h-9 sm:text-sm"
                  />
                  {fieldErrors.unit_cost && (
                    <p id="stock-tx-cost-err" role="alert" className="text-xs text-destructive">
                      {fieldErrors.unit_cost}
                    </p>
                  )}
                </div>
              )}
            </div>

            {/* Vendor (optional for MASUK) */}
            {txType === 'MASUK' && (
              <div className="space-y-1.5">
                <Label htmlFor="stock-tx-vendor">
                  {t('stock.txForm.vendor')}
                  <FieldRequirement />
                </Label>
                <Select
                  value={vendorId || NONE_VALUE}
                  onValueChange={(v) => setVendorId(v === NONE_VALUE ? '' : v)}
                >
                  <SelectTrigger id="stock-tx-vendor" className="min-h-11 w-full sm:min-h-9">
                    <SelectValue placeholder={t('stock.txForm.vendorPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE_VALUE}>{t('stock.txForm.vendorPlaceholder')}</SelectItem>
                    {vendors.map((v) => (
                      <SelectItem key={v.id} value={v.id}>
                        {v.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            )}

            {/* Reference No */}
            <div className="space-y-1.5">
              <Label htmlFor="stock-tx-ref">
                {t('stock.txForm.referenceNo')}
                <FieldRequirement />
              </Label>
              <Input
                id="stock-tx-ref"
                value={referenceNo}
                onChange={(e) => {
                  setReferenceNo(e.target.value)
                  clearError('reference_no')
                }}
                placeholder={t('stock.txForm.referenceNoPlaceholder')}
                className="min-h-11 font-mono text-base sm:min-h-9 sm:text-sm"
              />
            </div>

            {/* Notes */}
            <div className="space-y-1.5">
              <Label htmlFor="stock-tx-notes">
                {txType === 'PENYESUAIAN' ? t('stock.txForm.notesAdjust') : t('stock.txForm.notes')}
                <FieldRequirement required={txType === 'PENYESUAIAN'} />
              </Label>
              <Textarea
                id="stock-tx-notes"
                rows={3}
                value={notes}
                onChange={(e) => {
                  setNotes(e.target.value)
                  clearError('notes')
                }}
                placeholder={
                  txType === 'PENYESUAIAN'
                    ? t('stock.txForm.notesAdjustPlaceholder')
                    : t('stock.txForm.notesPlaceholder')
                }
                aria-invalid={Boolean(fieldErrors.notes)}
                aria-describedby={fieldErrors.notes ? 'stock-tx-notes-err' : undefined}
              />
              {fieldErrors.notes && (
                <p id="stock-tx-notes-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.notes}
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
              {submitting ? t('stock.txForm.submitting') : t('stock.txForm.submit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
