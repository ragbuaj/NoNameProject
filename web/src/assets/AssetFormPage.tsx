import { useCallback } from 'react'
import { ArrowLeft } from 'lucide-react'

import { LoadStatus } from '@/components/load'
import { PageHeader } from '@/components/PageHeader'
import { Button } from '@/components/ui/button'
import { useLoad } from '@/components/useLoad'

import { assetApi, type Asset, type AssetInput } from './api'
import { AssetForm } from './AssetForm'

interface Props {
  token: string
  /** null: create a new asset (/aset/baru); string: edit an existing asset (/aset/:id/ubah). */
  assetId: string | null
  onSaved: (saved: Asset) => void
  onCancel: () => void
}

/** Full-page screen for creating or editing an asset. */
export function AssetFormPage({ token, assetId, onSaved, onCancel }: Props) {
  const editing = assetId !== null
  const [state, reload] = useLoad(
    useCallback(
      (s: AbortSignal) => (assetId ? assetApi.get(token, assetId, s) : Promise.resolve(null)),
      [token, assetId],
    ),
  )

  const asset = editing && state.kind === 'ok' ? state.data : null

  const handleSubmit = async (input: AssetInput) => {
    if (editing) {
      if (!asset) return
      const saved = await assetApi.update(token, asset, input)
      onSaved(saved)
    } else {
      const saved = await assetApi.create(token, input)
      onSaved(saved)
    }
  }

  return (
    <div className="mx-auto max-w-4xl space-y-4">
      <div>
        <Button variant="outline" size="sm" className="min-h-11 md:min-h-9" onClick={onCancel}>
          <ArrowLeft aria-hidden="true" /> {editing ? 'Kembali ke detail' : 'Kembali ke daftar'}
        </Button>
      </div>

      <PageHeader
        kicker="Aset"
        title={editing ? (asset ? `Ubah aset ${asset.asset_code}` : 'Ubah aset') : 'Tambah aset'}
        subtitle={
          editing
            ? 'Perbarui data aset. Perubahan dicatat di linimasa riwayat.'
            : 'Isi identitas, lokasi, dan detail perolehan aset.'
        }
      />

      {editing && !asset ? (
        <LoadStatus state={state} onRetry={reload} />
      ) : (
        <div className="rounded-[18px] border border-border bg-surface p-5 md:p-6">
          <AssetForm
            key={asset?.id ?? 'new'}
            token={token}
            initial={asset}
            hideHeader
            onSubmit={handleSubmit}
            onCancel={onCancel}
          />
        </div>
      )}
    </div>
  )
}
