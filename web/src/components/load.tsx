import { Button } from '@/components/ui/button'
import { useT } from '@/i18n'
import { errorMessage } from '@/org/api'

import type { Load } from './useLoad'

export function LoadStatus({ state, onRetry }: { state: Load<unknown>; onRetry: () => void }) {
  const { locale, t } = useT()
  if (state.kind === 'loading') {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('common.loading')}
      </p>
    )
  }
  if (state.kind === 'error') {
    const message = state.error !== undefined ? errorMessage(state.error, locale) : state.message
    return (
      <div className="space-y-2">
        <p role="alert" className="text-sm text-destructive">
          {message}
        </p>
        <Button size="sm" variant="outline" onClick={onRetry}>
          {t('common.retry')}
        </Button>
      </div>
    )
  }
  return null
}
