import { Info, RefreshCw, WifiOff } from 'lucide-react'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { useT } from '@/i18n'
import { applyUpdate, useUpdateAvailable } from '@/pwa/register'

import { useOnline } from './hooks'

/** Shown while the browser has no network (ADR-0018: say it, do not fail quietly). */
export function OfflineBanner() {
  const { t } = useT()
  const online = useOnline()
  if (online) return null
  return (
    <Alert
      role="status"
      className="flex items-center gap-2.5 rounded-none border-x-0 border-t-0 border-b border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] px-4 py-2.5 text-[13px] font-medium text-[var(--status-warning-fg)] [&>svg]:translate-y-0"
    >
      <WifiOff className="size-4 shrink-0" aria-hidden="true" />
      <AlertDescription className="text-[13px] font-medium text-current">
        {t('banner.offline')}
      </AlertDescription>
    </Alert>
  )
}

/** A new version of the app shell is waiting (the service worker kept the old one). */
export function UpdateBanner() {
  const { t } = useT()
  const available = useUpdateAvailable()
  if (!available) return null
  return (
    <Alert
      role="status"
      className="flex items-center justify-between gap-3 rounded-none border-x-0 border-t-0 border-b border-[var(--status-info-border)] bg-[var(--status-info-bg)] px-4 py-2 text-[13px] font-medium text-[var(--status-info-fg)] [&>svg]:translate-y-0"
    >
      <div className="flex items-center gap-2">
        <Info className="size-4 shrink-0" aria-hidden="true" />
        <AlertDescription className="text-[13px] font-medium text-current">
          {t('banner.updateAvailable')}
        </AlertDescription>
      </div>
      <Button size="sm" variant="outline" onClick={applyUpdate}>
        <RefreshCw aria-hidden="true" /> {t('banner.reload')}
      </Button>
    </Alert>
  )
}
