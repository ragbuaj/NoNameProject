import { RefreshCw, WifiOff } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { applyUpdate, useUpdateAvailable } from '@/pwa/register'

import { useOnline } from './hooks'

/** Shown while the browser has no network (ADR-0018: say it, do not fail quietly). */
export function OfflineBanner() {
  const online = useOnline()
  if (online) return null
  return (
    <div role="status" className="flex items-center gap-2 border-b bg-warning-soft px-4 py-2 text-sm text-warning">
      <WifiOff className="size-4 shrink-0" aria-hidden="true" />
      <span>Offline. Data tidak bisa dimuat atau disimpan sampai koneksi kembali.</span>
    </div>
  )
}

/** A new version of the app shell is waiting (the service worker kept the old one). */
export function UpdateBanner() {
  const available = useUpdateAvailable()
  if (!available) return null
  return (
    <div role="status" className="flex items-center justify-between gap-2 border-b bg-info-soft px-4 py-2 text-sm text-info">
      <span>Versi baru tersedia.</span>
      <Button size="sm" variant="outline" onClick={applyUpdate}>
        <RefreshCw aria-hidden="true" /> Muat ulang
      </Button>
    </div>
  )
}
