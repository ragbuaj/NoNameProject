import { useCallback, useEffect, useRef, useState } from 'react'

import { PageHeader } from '@/components/PageHeader'
import { employeeApi } from '@/employees/api'

import { ConditionsSection } from './ConditionsSection'
import { FailureCodesSection } from './FailureCodesSection'
import { FormatSection } from './FormatSection'
import { configErrorMessage } from './api'

/** Pengaturan → Konfigurasi tenant: asset code format, conditions, failure codes. */
export function TenantConfigPage({ token }: { token: string }) {
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset an open form.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [canManage, setCanManage] = useState(false)
  const [permError, setPermError] = useState<string | null>(null)

  // Only decides what to show; the server checks every write.
  useEffect(() => {
    const ctrl = new AbortController()
    employeeApi
      .myPermissions(getToken(), ctrl.signal)
      .then((p) => {
        setCanManage(p.includes('tenant.settings.manage'))
        setPermError(null)
      })
      .catch((err: unknown) => {
        if (!(err instanceof DOMException && err.name === 'AbortError')) setPermError(configErrorMessage(err))
      })
    return () => ctrl.abort()
  }, [getToken])

  return (
    <div className="space-y-4">
      <PageHeader kicker="Pengaturan" title="Konfigurasi tenant" />
      {permError && (
        <p role="alert" className="rounded-[12px] border border-danger-outline bg-tone-danger-bg px-4 py-3 text-[13px] font-medium text-tone-danger-fg">
          {permError}
        </p>
      )}
      {!canManage && !permError && (
        <p className="rounded-[12px] border border-border bg-surface px-4 py-2.5 text-[13px] font-medium text-ink-secondary">
          Anda bisa melihat konfigurasi ini, tetapi tidak mengubahnya.
        </p>
      )}
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)]">
        <FormatSection getToken={getToken} canManage={canManage} />
        <ConditionsSection getToken={getToken} canManage={canManage} />
      </div>
      <FailureCodesSection getToken={getToken} canManage={canManage} />
    </div>
  )
}
