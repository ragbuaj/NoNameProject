import { useEffect, useRef, useState } from 'react'
import { AlertCircle, Plus } from 'lucide-react'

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
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { ApiError } from '@/org/api'

import {
  formatQty,
  stockApi,
  stockErrorMessage,
  type StockItem,
  type StockUoM,
} from './api'

const QTY_NONNEG_RE = /^[0-9]{1,11}(\.[0-9]{1,3})?$/
const COST_RE = /^[0-9]{1,16}(\.[0-9]{1,2})?$/
const UOM_CODE_RE = /^[A-Z][A-Z0-9_]{0,19}$/

interface StockItemModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  item?: StockItem | null
  onSaved: (saved: StockItem) => void
}

export function StockItemModal({
  open,
  onOpenChange,
  token,
  item,
  onSaved,
}: StockItemModalProps) {
  if (!open) return null
  return (
    <StockItemModalInner
      key={item ? `edit-${item.id}-${item.version}` : 'create'}
      onOpenChange={onOpenChange}
      token={token}
      item={item ?? null}
      onSaved={onSaved}
    />
  )
}

function StockItemModalInner({
  onOpenChange,
  token,
  item,
  onSaved,
}: Omit<StockItemModalProps, 'open' | 'item'> & { item: StockItem | null }) {
  const { locale, t } = useT()
  const { toast } = useToast()
  const isEdit = Boolean(item)

  const [uomsState, setUomsState] = useState<{ loaded: boolean; items: StockUoM[] }>({
    loaded: false,
    items: [],
  })

  const [sku, setSku] = useState(item?.sku ?? '')
  const [name, setName] = useState(item?.name ?? '')
  const [baseUomId, setBaseUomId] = useState(item?.base_uom_id ?? '')
  const [category, setCategory] = useState(item?.category ?? '')
  const [minStock, setMinStock] = useState(item ? formatQty(item.min_stock) : '0')
  const [defaultUnitCost, setDefaultUnitCost] = useState(item?.default_unit_cost ?? '')
  const [notes, setNotes] = useState(item?.notes ?? '')
  const [isActive, setIsActive] = useState(item ? item.is_active : true)

  // Inline "+ Tambah Satuan" form state
  const [addingUom, setAddingUom] = useState(false)
  const [newUomCode, setNewUomCode] = useState('')
  const [newUomName, setNewUomName] = useState('')
  const [uomError, setUomError] = useState('')
  const [savingUom, setSavingUom] = useState(false)

  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const formRef = useRef<HTMLFormElement>(null)

  useEffect(() => {
    const ctrl = new AbortController()
    stockApi
      .listUoMs(token, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          const list = Array.isArray(res?.items) ? res.items : []
          const sorted = [...list].sort((a, b) => a.code.localeCompare(b.code))
          setUomsState({ loaded: true, items: sorted })
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) setUomsState({ loaded: true, items: [] })
      })
    return () => ctrl.abort()
  }, [token])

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

  const handleCreateUom = async () => {
    const code = newUomCode.trim().toUpperCase()
    const uomName = newUomName.trim()

    if (!code) {
      setUomError(t('stock.itemForm.errUomCodeRequired'))
      return
    }
    if (!UOM_CODE_RE.test(code)) {
      setUomError(t('stock.itemForm.errUomCodeFormat'))
      return
    }
    if (!uomName) {
      setUomError(t('stock.itemForm.errUomNameRequired'))
      return
    }

    setSavingUom(true)
    setUomError('')
    try {
      const created = await stockApi.createUoM(token, { code, name: uomName })
      setUomsState((prev) => ({
        loaded: true,
        items: [...prev.items.filter((u) => u.id !== created.id), created].sort((a, b) =>
          a.code.localeCompare(b.code),
        ),
      }))
      setBaseUomId(created.id)
      clearError('base_uom_id')
      setNewUomCode('')
      setNewUomName('')
      setAddingUom(false)
      toast({
        title: t('stock.toast.uomCreatedTitle'),
        description: t('stock.toast.uomCreatedDesc', { code: created.code, name: created.name }),
        variant: 'success',
      })
    } catch (err) {
      const msg = stockErrorMessage(err, locale)
      setUomError(msg)
      toast({
        title: t('stock.toast.uomSaveFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      setSavingUom(false)
    }
  }

  const validate = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    if (!isEdit && !sku.trim()) {
      errs.sku = t('stock.itemForm.errSkuRequired')
    }
    if (!name.trim()) {
      errs.name = t('stock.itemForm.errNameRequired')
    }
    if (!isEdit && !baseUomId) {
      errs.base_uom_id = t('stock.itemForm.errUomRequired')
    }
    const minStr = minStock.trim()
    if (minStr && !QTY_NONNEG_RE.test(minStr)) {
      errs.min_stock = t('stock.itemForm.errMinStockInvalid')
    }
    const costStr = defaultUnitCost.trim()
    if (costStr && !COST_RE.test(costStr)) {
      errs.default_unit_cost = t('stock.itemForm.errUnitCostInvalid')
    }
    return errs
  }

  const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const errs = validate()
    setFieldErrors(errs)
    if (Object.keys(errs).length > 0) {
      setFormError(t('stock.itemForm.validationSummary'))
      const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
      firstInvalid?.focus()
      return
    }

    const minStr = minStock.trim() || '0'
    const costStr = defaultUnitCost.trim()

    setSubmitting(true)
    setFormError('')
    try {
      let saved: StockItem
      if (isEdit && item) {
        saved = await stockApi.updateItem(token, item.id, {
          version: item.version,
          name: name.trim(),
          category: category.trim() || undefined,
          min_stock: minStr,
          default_unit_cost: costStr ? costStr : null,
          notes: notes.trim() || undefined,
          is_active: isActive,
        })
        toast({
          title: t('stock.toast.itemUpdatedTitle'),
          description: t('stock.toast.itemUpdatedDesc', { sku: saved.sku }),
          variant: 'success',
        })
      } else {
        saved = await stockApi.createItem(token, {
          sku: sku.trim(),
          name: name.trim(),
          base_uom_id: baseUomId,
          category: category.trim() || undefined,
          min_stock: minStr,
          default_unit_cost: costStr ? costStr : null,
          notes: notes.trim() || undefined,
        })
        toast({
          title: t('stock.toast.itemCreatedTitle'),
          description: t('stock.toast.itemCreatedDesc', { sku: saved.sku, name: saved.name }),
          variant: 'success',
        })
      }
      onSaved(saved)
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && Object.keys(err.fields).length > 0) {
        const mapped: Record<string, string> = {}
        for (const [k, code] of Object.entries(err.fields)) {
          if (!code) continue
          if (k === 'sku' && code === 'required') mapped.sku = t('stock.itemForm.errSkuRequired')
          else if (k === 'name' && code === 'required')
            mapped.name = t('stock.itemForm.errNameRequired')
          else if (k === 'base_uom_id' && code === 'required')
            mapped.base_uom_id = t('stock.itemForm.errUomRequired')
          else if (k === 'min_stock') mapped.min_stock = t('stock.itemForm.errMinStockInvalid')
          else if (k === 'default_unit_cost')
            mapped.default_unit_cost = t('stock.itemForm.errUnitCostInvalid')
          else mapped[k] = code.replaceAll('_', ' ')
        }
        setFieldErrors(mapped)
        setFormError(t('stock.itemForm.validationSummary'))
      } else {
        const msg = stockErrorMessage(err, locale)
        setFormError(msg)
        toast({
          title: t('stock.toast.itemSaveFailTitle'),
          description: msg,
          variant: 'danger',
        })
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open onOpenChange={(next) => (!submitting && !savingUom ? onOpenChange(next) : undefined)}>
      <DialogContent className="flex max-h-[90vh] flex-col overflow-hidden sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>
            {isEdit ? t('stock.itemForm.editTitle') : t('stock.itemForm.createTitle')}
          </DialogTitle>
          <DialogDescription>
            {isEdit ? t('stock.itemForm.editSubtitle') : t('stock.itemForm.createSubtitle')}
          </DialogDescription>
        </DialogHeader>

        <form
          ref={formRef}
          noValidate
          onSubmit={handleSubmit}
          aria-label={isEdit ? t('stock.itemForm.editTitle') : t('stock.itemForm.createTitle')}
          className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden"
        >
          <div className="flex-1 space-y-4 overflow-y-auto pr-1">
            {formError && (
              <Alert variant="destructive">
                <AlertCircle className="size-4" aria-hidden="true" />
                <AlertDescription>{formError}</AlertDescription>
              </Alert>
            )}

            {/* SKU & Category */}
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="stock-item-sku">
                  {t('stock.itemForm.sku')}
                  <FieldRequirement required />
                </Label>
                <Input
                  id="stock-item-sku"
                  value={sku}
                  disabled={isEdit}
                  onChange={(e) => {
                    setSku(e.target.value)
                    clearError('sku')
                  }}
                  placeholder={t('stock.itemForm.skuPlaceholder')}
                  aria-invalid={Boolean(fieldErrors.sku)}
                  aria-describedby={fieldErrors.sku ? 'stock-item-sku-err' : undefined}
                  className="min-h-11 font-mono text-base sm:min-h-9 sm:text-sm"
                />
                {fieldErrors.sku && (
                  <p id="stock-item-sku-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.sku}
                  </p>
                )}
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="stock-item-category">
                  {t('stock.itemForm.category')}
                  <FieldRequirement />
                </Label>
                <Input
                  id="stock-item-category"
                  value={category}
                  onChange={(e) => {
                    setCategory(e.target.value)
                    clearError('category')
                  }}
                  placeholder={t('stock.itemForm.categoryPlaceholder')}
                  className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                />
              </div>
            </div>

            {/* Name */}
            <div className="space-y-1.5">
              <Label htmlFor="stock-item-name">
                {t('stock.itemForm.name')}
                <FieldRequirement required />
              </Label>
              <Input
                id="stock-item-name"
                value={name}
                onChange={(e) => {
                  setName(e.target.value)
                  clearError('name')
                }}
                placeholder={t('stock.itemForm.namePlaceholder')}
                aria-invalid={Boolean(fieldErrors.name)}
                aria-describedby={fieldErrors.name ? 'stock-item-name-err' : undefined}
                className="min-h-11 text-base sm:min-h-9 sm:text-sm"
              />
              {fieldErrors.name && (
                <p id="stock-item-name-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.name}
                </p>
              )}
            </div>

            {/* Base UoM + inline quick add */}
            <div className="space-y-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <Label htmlFor="stock-item-uom">
                  {t('stock.itemForm.baseUom')}
                  <FieldRequirement required />
                </Label>
                {!isEdit && !addingUom && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setUomError('')
                      setAddingUom(true)
                    }}
                    className="h-8 px-2 text-xs text-primary"
                  >
                    <Plus className="size-3.5" aria-hidden="true" />
                    {t('stock.itemForm.addUomBtn')}
                  </Button>
                )}
              </div>

              {isEdit && item ? (
                <Input
                  id="stock-item-uom"
                  value={`${item.base_uom_code} — ${item.base_uom_name}`}
                  disabled
                  className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                />
              ) : (
                <Select
                  value={baseUomId}
                  onValueChange={(v) => {
                    setBaseUomId(v)
                    clearError('base_uom_id')
                  }}
                  disabled={!uomsState.loaded}
                >
                  <SelectTrigger
                    id="stock-item-uom"
                    className="min-h-11 w-full sm:min-h-9"
                    aria-invalid={Boolean(fieldErrors.base_uom_id)}
                    aria-describedby={fieldErrors.base_uom_id ? 'stock-item-uom-err' : undefined}
                  >
                    <SelectValue
                      placeholder={
                        !uomsState.loaded
                          ? t('stock.itemForm.baseUomLoading')
                          : t('stock.itemForm.baseUomPlaceholder')
                      }
                    />
                  </SelectTrigger>
                  <SelectContent>
                    {uomsState.items
                      .filter((u) => u.is_active)
                      .map((u) => (
                        <SelectItem key={u.id} value={u.id}>
                          {u.code} · {u.name}
                        </SelectItem>
                      ))}
                  </SelectContent>
                </Select>
              )}

              {fieldErrors.base_uom_id && (
                <p id="stock-item-uom-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.base_uom_id}
                </p>
              )}

              {!isEdit && addingUom && (
                <div
                  data-testid="inline-uom-form"
                  className="space-y-3 rounded-lg border border-border bg-muted/30 p-3"
                >
                  <div className="grid gap-3 sm:grid-cols-2">
                    <div className="space-y-1">
                      <Label htmlFor="stock-new-uom-code" className="text-xs">
                        {t('stock.itemForm.newUomCode')}
                        <FieldRequirement required />
                      </Label>
                      <Input
                        id="stock-new-uom-code"
                        value={newUomCode}
                        onChange={(e) => {
                          setNewUomCode(e.target.value.toUpperCase())
                          setUomError('')
                        }}
                        placeholder={t('stock.itemForm.newUomCodePlaceholder')}
                        className="min-h-11 font-mono text-base uppercase sm:min-h-9 sm:text-sm"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="stock-new-uom-name" className="text-xs">
                        {t('stock.itemForm.newUomName')}
                        <FieldRequirement required />
                      </Label>
                      <Input
                        id="stock-new-uom-name"
                        value={newUomName}
                        onChange={(e) => {
                          setNewUomName(e.target.value)
                          setUomError('')
                        }}
                        placeholder={t('stock.itemForm.newUomNamePlaceholder')}
                        className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                      />
                    </div>
                  </div>
                  {uomError && (
                    <p role="alert" className="text-xs text-destructive">
                      {uomError}
                    </p>
                  )}
                  <div className="flex flex-wrap justify-end gap-2">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={savingUom}
                      onClick={() => {
                        setAddingUom(false)
                        setUomError('')
                      }}
                      className="min-h-11 sm:min-h-8"
                    >
                      {t('stock.itemForm.cancelUom')}
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      disabled={savingUom}
                      onClick={() => void handleCreateUom()}
                      className="min-h-11 sm:min-h-8"
                    >
                      {savingUom ? t('stock.itemForm.savingUom') : t('stock.itemForm.saveUom')}
                    </Button>
                  </div>
                </div>
              )}
            </div>

            {/* Min Stock & Default Unit Cost */}
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="stock-item-min-stock">
                  {t('stock.itemForm.minStock')}
                  <FieldRequirement />
                </Label>
                <Input
                  id="stock-item-min-stock"
                  inputMode="decimal"
                  value={minStock}
                  onChange={(e) => {
                    setMinStock(e.target.value)
                    clearError('min_stock')
                  }}
                  placeholder={t('stock.itemForm.minStockPlaceholder')}
                  aria-invalid={Boolean(fieldErrors.min_stock)}
                  aria-describedby={fieldErrors.min_stock ? 'stock-item-min-err' : undefined}
                  className="min-h-11 font-mono text-base tabular-nums sm:min-h-9 sm:text-sm"
                />
                {fieldErrors.min_stock && (
                  <p id="stock-item-min-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.min_stock}
                  </p>
                )}
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="stock-item-unit-cost">
                  {t('stock.itemForm.defaultUnitCost')}
                  <FieldRequirement />
                </Label>
                <Input
                  id="stock-item-unit-cost"
                  inputMode="decimal"
                  value={defaultUnitCost}
                  onChange={(e) => {
                    setDefaultUnitCost(e.target.value)
                    clearError('default_unit_cost')
                  }}
                  placeholder={t('stock.itemForm.defaultUnitCostPlaceholder')}
                  aria-invalid={Boolean(fieldErrors.default_unit_cost)}
                  aria-describedby={
                    fieldErrors.default_unit_cost ? 'stock-item-cost-err' : undefined
                  }
                  className="min-h-11 font-mono text-base tabular-nums sm:min-h-9 sm:text-sm"
                />
                {fieldErrors.default_unit_cost && (
                  <p id="stock-item-cost-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.default_unit_cost}
                  </p>
                )}
              </div>
            </div>

            {/* Notes */}
            <div className="space-y-1.5">
              <Label htmlFor="stock-item-notes">
                {t('stock.itemForm.notes')}
                <FieldRequirement />
              </Label>
              <Textarea
                id="stock-item-notes"
                rows={3}
                value={notes}
                onChange={(e) => setNotes(e.target.value)}
                placeholder={t('stock.itemForm.notesPlaceholder')}
              />
            </div>

            {/* Active switch on edit */}
            {isEdit && (
              <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-muted/20 p-3">
                <div className="space-y-0.5">
                  <Label htmlFor="stock-item-active" className="text-sm font-medium">
                    {t('stock.itemForm.isActive')}
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    {t('stock.itemForm.isActiveHint')}
                  </p>
                </div>
                <Switch
                  id="stock-item-active"
                  checked={isActive}
                  onCheckedChange={setIsActive}
                  aria-label={t('stock.itemForm.isActive')}
                />
              </div>
            )}
          </div>

          <DialogFooter className="gap-2 border-t border-border pt-3">
            <Button
              type="button"
              variant="outline"
              disabled={submitting || savingUom}
              onClick={() => onOpenChange(false)}
              className="min-h-11 sm:min-h-9"
            >
              {t('common.cancel')}
            </Button>
            <Button
              type="submit"
              disabled={submitting || savingUom}
              className="min-h-11 sm:min-h-9"
            >
              {submitting
                ? t('stock.itemForm.submitting')
                : isEdit
                  ? t('stock.itemForm.submitEdit')
                  : t('stock.itemForm.submitCreate')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
