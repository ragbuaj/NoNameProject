import { useEffect, useState } from 'react'

import { AccountPanel } from '@/auth/AccountPanel'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'

type CheckState = 'loading' | 'up' | 'down'

interface Checks {
  backend: CheckState
  database: CheckState
}

async function probe(path: string, signal: AbortSignal): Promise<CheckState> {
  try {
    const res = await fetch(path, { signal, headers: { Accept: 'application/json' } })
    return res.ok ? 'up' : 'down'
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    return 'down'
  }
}

const label: Record<CheckState, string> = {
  loading: 'Memeriksa…',
  up: 'Aktif',
  down: 'Tidak terhubung',
}

function StatusBadge({ state }: { state: CheckState }) {
  const variant = state === 'up' ? 'default' : state === 'down' ? 'destructive' : 'secondary'
  return <Badge variant={variant}>{label[state]}</Badge>
}

export default function App() {
  const [checks, setChecks] = useState<Checks>({ backend: 'loading', database: 'loading' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const ctrl = new AbortController()
    Promise.all([probe('/healthz', ctrl.signal), probe('/readyz', ctrl.signal)])
      .then(([backend, database]) => setChecks({ backend, database }))
      .catch(() => {
        // Aborted because the component unmounted or a re-check started.
      })
    return () => ctrl.abort()
  }, [attempt])

  const recheck = () => {
    setChecks({ backend: 'loading', database: 'loading' })
    setAttempt((n) => n + 1)
  }

  return (
    <main className="flex min-h-svh items-center justify-center bg-muted/40 p-4">
      <Card className="w-full max-w-md">
        <CardHeader>
          <CardTitle className="text-xl">NoNameProject</CardTitle>
          <CardDescription>Asset management · kerangka aplikasi</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <dl className="space-y-3">
            <div className="flex items-center justify-between">
              <dt className="text-sm text-muted-foreground">Backend</dt>
              <dd aria-live="polite" data-testid="status-backend">
                <StatusBadge state={checks.backend} />
              </dd>
            </div>
            <div className="flex items-center justify-between">
              <dt className="text-sm text-muted-foreground">Database</dt>
              <dd aria-live="polite" data-testid="status-database">
                <StatusBadge state={checks.database} />
              </dd>
            </div>
          </dl>
          <Button className="w-full" variant="outline" onClick={recheck}>
            Periksa ulang
          </Button>
          <section aria-labelledby="account-heading" className="space-y-2 border-t pt-4">
            <h2 id="account-heading" className="text-sm font-medium">
              Akun
            </h2>
            <AccountPanel />
          </section>
        </CardContent>
      </Card>
    </main>
  )
}
