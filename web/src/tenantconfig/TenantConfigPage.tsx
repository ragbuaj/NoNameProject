import { useCallback, useEffect, useRef, useState } from 'react'
import { Eye } from 'lucide-react'

import { employeeApi } from '@/employees/api'
import { useT } from '@/i18n'

import { ConditionsSection } from './ConditionsSection'
import { FailureCodesSection } from './FailureCodesSection'
import { FormatSection } from './FormatSection'
import { configErrorMessage } from './api'

/** Pengaturan → Konfigurasi tenant: asset code format, conditions, failure codes. */
export function TenantConfigPage({ token }: { token: string }) {
  const { locale, l } = useT()
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset an open form.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [canManage, setCanManage] = useState(false)
  const [permError, setPermError] = useState<unknown>(null)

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
        if (!(err instanceof DOMException && err.name === 'AbortError')) setPermError(err)
      })
    return () => ctrl.abort()
  }, [getToken])

  return (
    <div className="space-y-5">
      {permError !== null && (
        <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3.5 py-2.5 text-sm text-destructive">
          {configErrorMessage(permError, locale)}
        </p>
      )}
      {!canManage && permError === null && (
        <div className="flex items-center gap-2 rounded-lg border border-border bg-muted/40 px-3.5 py-2.5 text-sm text-muted-foreground">
          <Eye className="size-4 shrink-0" aria-hidden="true" />
          <span>{l('Anda bisa melihat konfigurasi ini, tetapi tidak mengubahnya.', 'You can view this configuration, but you cannot edit it.')}</span>
        </div>
      )}
      <FormatSection getToken={getToken} canManage={canManage} />
      <ConditionsSection getToken={getToken} canManage={canManage} />
      <FailureCodesSection getToken={getToken} canManage={canManage} />
    </div>
  )
}
