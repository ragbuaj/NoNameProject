import { useCallback, useEffect, useState } from 'react'

import { errorMessage } from '@/org/api'

export type Load<T> = { kind: 'loading' } | { kind: 'ok'; data: T } | { kind: 'error'; error?: unknown; message: string }

/**
 * Loads with fetcher whenever its identity changes; reload() fetches again.
 * While a reload of the same fetcher runs, the previous data stays on screen.
 */
export function useLoad<T>(fetcher: (signal: AbortSignal) => Promise<T>) {
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<{ fetcher: typeof fetcher; attempt: number; load: Load<T> } | null>(null)
  useEffect(() => {
    const ctrl = new AbortController()
    fetcher(ctrl.signal)
      .then((data) => {
        if (ctrl.signal.aborted) return
        setResult({ fetcher, attempt, load: { kind: 'ok', data } })
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted) return
        if (err instanceof DOMException && err.name === 'AbortError') return
        setResult({ fetcher, attempt, load: { kind: 'error', error: err, message: errorMessage(err) } })
      })
    return () => ctrl.abort()
  }, [fetcher, attempt])
  const reload = useCallback(() => setAttempt((n) => n + 1), [])

  let state: Load<T> = { kind: 'loading' }
  if (result && result.fetcher === fetcher) {
    if (result.attempt === attempt || result.load.kind === 'ok') state = result.load
  }
  return [state, reload] as const
}
