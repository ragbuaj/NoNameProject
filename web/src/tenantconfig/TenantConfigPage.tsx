import { useCallback, useEffect, useRef, useState } from 'react'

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
      {permError && (
        <p role="alert" className="text-sm text-destructive">
          {permError}
        </p>
      )}
      {!canManage && !permError && (
        <p className="text-sm text-muted-foreground">Anda bisa melihat konfigurasi ini, tetapi tidak mengubahnya.</p>
      )}
      <FormatSection getToken={getToken} canManage={canManage} />
      <ConditionsSection getToken={getToken} canManage={canManage} />
      <FailureCodesSection getToken={getToken} canManage={canManage} />
    </div>
  )
}
