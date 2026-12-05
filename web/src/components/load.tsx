import { Button } from '@/components/ui/button'

import type { Load } from './useLoad'

export function LoadStatus({ state, onRetry }: { state: Load<unknown>; onRetry: () => void }) {
  if (state.kind === 'loading') {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Memuat…
      </p>
    )
  }
  if (state.kind === 'error') {
    return (
      <div className="space-y-2">
        <p role="alert" className="text-sm text-destructive">
          {state.message}
        </p>
        <Button size="sm" variant="outline" onClick={onRetry}>
          Coba lagi
        </Button>
      </div>
    )
  }
  return null
}
