import { useEffect, useId, useState } from 'react'

import { Button } from '@/components/ui/button'
import { ApiError } from '@/org/api'
import { inputClass } from '@/org/form'

import { employeeApi, employeeErrorMessage, type Employee, type LinkedUser } from './api'

const userLabel = (u: LinkedUser) => [u.display_name, u.email].filter(Boolean).join(' · ') || u.id

/** The one-to-one link between an employee and a login account. */
export function AccountLink({
  getToken,
  employee,
  onChanged,
  onStale,
}: {
  getToken: () => string
  employee: Employee
  onChanged: (e: Employee) => void
  onStale: (id: string) => void
}) {
  const [users, setUsers] = useState<LinkedUser[]>([])
  const [userId, setUserId] = useState('')
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  // Bumped to fetch the account list again after it turned out stale.
  const [attempt, setAttempt] = useState(0)
  const selectId = useId()
  const headingId = useId()
  const canPick = !employee.user && employee.is_active

  useEffect(() => {
    if (!canPick) return
    const ctrl = new AbortController()
    employeeApi
      .linkableUsers(getToken(), ctrl.signal)
      .then(setUsers)
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setMessage(employeeErrorMessage(err))
      })
    return () => ctrl.abort()
  }, [canPick, getToken, attempt])

  const run = async (action: () => Promise<Employee>) => {
    setBusy(true)
    setMessage(null)
    try {
      onChanged(await action())
      setUserId('')
      setUsers([])
    } catch (err) {
      setMessage(employeeErrorMessage(err))
      const code = err instanceof ApiError ? err.code : ''
      if (code === 'employee_linked' || code === 'employee_inactive') onStale(employee.id)
      if (code === 'user_linked' || code === 'user_inactive' || code === 'validation_failed') {
        setUserId('')
        setAttempt((n) => n + 1)
      }
    } finally {
      setBusy(false)
    }
  }

  const unlink = () => {
    if (!window.confirm(`Lepas tautan akun dari "${employee.name}"?`)) return
    void run(async () => {
      await employeeApi.unlink(getToken(), employee)
      return { ...employee, user: null }
    })
  }

  return (
    <section aria-labelledby={headingId} className="space-y-3 border-t border-border pt-4">
      <h3 id={headingId} className="text-[14px] font-bold text-ink">
        Akun pengguna
      </h3>
      {employee.user ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] border border-border bg-canvas px-3 py-2.5">
          <p className="font-mono text-xs font-semibold text-ink">{userLabel(employee.user)}</p>
          <Button size="sm" variant="outline" disabled={busy} onClick={unlink}>
            Lepas tautan
          </Button>
        </div>
      ) : !employee.is_active ? (
        <p className="text-[13px] text-ink-secondary">Pegawai nonaktif tidak bisa ditautkan.</p>
      ) : (
        <div className="space-y-2">
          <label htmlFor={selectId} className="block text-[13px] font-semibold text-ink">
            Akun yang belum tertaut
          </label>
          <select id={selectId} className={inputClass} value={userId} onChange={(e) => setUserId(e.target.value)}>
            <option value="">Pilih…</option>
            {users.map((u) => (
              <option key={u.id} value={u.id}>
                {userLabel(u)}
              </option>
            ))}
          </select>
          <Button
            size="sm"
            disabled={busy || !userId}
            onClick={() => void run(() => employeeApi.link(getToken(), employee, userId))}
          >
            Tautkan
          </Button>
        </div>
      )}
      {message && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
          {message}
        </p>
      )}
    </section>
  )
}
