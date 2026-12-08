import { RefreshCw, WifiOff } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { applyUpdate, useUpdateAvailable } from '@/pwa/register'

import { useOnline } from './hooks'

/** Shown while the browser has no network (ADR-0018: say it, do not fail quietly). */
export function OfflineBanner() {
  const online = useOnline()
  if (online) return null
  return (
    <div
      role="status"
      className="flex items-center gap-2.5 border-b border-tone-warning-border bg-tone-warning-bg px-4 py-2.5 text-[13px]"
    >
      <WifiOff className="size-[18px] shrink-0 text-tone-warning-fg" aria-hidden="true" />
      <span className="font-medium text-ink-secondary">
        <strong className="font-bold text-tone-warning-fg">Offline.</strong> Data tidak bisa dimuat atau disimpan sampai koneksi kembali.
      </span>
    </div>
  )
}

/** A new version of the app shell is waiting (the service worker kept the old one). */
export function UpdateBanner() {
  const available = useUpdateAvailable()
  if (!available) return null
  return (
    <div
      role="status"
      className="flex items-center justify-between gap-2.5 border-b border-border bg-cobalt-tint px-4 py-2.5 text-[13px] font-semibold text-ink"
    >
      <span>Versi baru tersedia.</span>
      <Button size="sm" variant="outline" onClick={applyUpdate}>
        <RefreshCw aria-hidden="true" /> Muat ulang
      </Button>
    </div>
  )
}
