import { useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { Link2, Unlink } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { ApiError, fieldMessage } from '@/org/api'

import { employeeApi, employeeErrorMessage, type Employee, type LinkedUser } from './api'

const NONE = '__none__'
const userLabel = (u: LinkedUser) => [u.display_name, u.email].filter(Boolean).join(' · ') || u.id

/** The one-to-one link between an employee and a login account. */
export function AccountLink({
  getToken,
  employee,
  hideTitle = false,
  onChanged,
  onStale,
  onClose,
}: {
  getToken: () => string
  employee: Employee
  hideTitle?: boolean
  onChanged: (e: Employee) => void
  onStale: (id: string) => void
  onClose?: () => void
}) {
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const [users, setUsers] = useState<LinkedUser[]>([])
  const [userId, setUserId] = useState('')
  const [userError, setUserError] = useState<string | undefined>(undefined)
  const [focusErrorTick, setFocusErrorTick] = useState(0)
  const [message, setMessage] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  // Bumped to fetch the account list again after it turned out stale.
  const [attempt, setAttempt] = useState(0)
  const selectId = useId()
  const headingId = useId()
  const formRef = useRef<HTMLFormElement>(null)
  const canPick = !employee.user && employee.is_active

  useEffect(() => {
    if (focusErrorTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusErrorTick])

  useEffect(() => {
    if (!canPick) return
    const ctrl = new AbortController()
    employeeApi
      .linkableUsers(getToken(), ctrl.signal)
      .then(setUsers)
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setMessage(err)
      })
    return () => ctrl.abort()
  }, [canPick, getToken, attempt])

  const run = async (
    action: () => Promise<Employee>,
    labels: { successTitle: string; successDesc: string; errorTitle: string },
  ) => {
    setBusy(true)
    setMessage(null)
    try {
      onChanged(await action())
      setUserId('')
      setUsers([])
      toast({ title: labels.successTitle, description: labels.successDesc, variant: 'success' })
    } catch (err) {
      const msg = employeeErrorMessage(err, locale)
      setMessage(err)
      toast({ title: labels.errorTitle, description: msg, variant: 'danger' })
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
    if (!window.confirm(l(`Lepas tautan akun dari "${employee.name}"?`, `Unlink account from "${employee.name}"?`))) return
    void run(
      async () => {
        await employeeApi.unlink(getToken(), employee)
        return { ...employee, user: null }
      },
      {
        successTitle: l('Tautan akun dilepas', 'Account unlinked'),
        successDesc: employee.name,
        errorTitle: l('Gagal melepas tautan akun', 'Failed to unlink account'),
      },
    )
  }

  const link = (e: FormEvent) => {
    e.preventDefault()
    if (!userId) {
      setUserError('required')
      setFocusErrorTick((n) => n + 1)
      return
    }
    setUserError(undefined)
    void run(() => employeeApi.link(getToken(), employee, userId), {
      successTitle: l('Akun ditautkan', 'Account linked'),
      successDesc: employee.name,
      errorTitle: l('Gagal menautkan akun', 'Failed to link account'),
    })
  }

  return (
    <section
      aria-label={hideTitle ? l('Akun pengguna', 'User account') : undefined}
      aria-labelledby={hideTitle ? undefined : headingId}
      className="space-y-3"
    >
      {!hideTitle && <Separator />}
      <div className="flex items-center justify-between gap-2">
        {!hideTitle ? (
          <h3 id={headingId} className="text-sm font-semibold text-foreground">
            {l('Akun pengguna', 'User account')}
          </h3>
        ) : (
          <span className="text-xs font-medium text-muted-foreground">{l('Status tautan', 'Link status')}</span>
        )}
        <Badge variant={employee.user ? 'info' : 'neutral'} dot={Boolean(employee.user)}>
          {employee.user ? t('master.account.linked') : t('master.account.unlinked')}
        </Badge>
      </div>
      {employee.user ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/30 p-2.5">
          <p className="text-xs font-medium text-foreground">{userLabel(employee.user)}</p>
          <Button size="xs" variant="outline" disabled={busy} onClick={unlink}>
            <Unlink className="size-3" aria-hidden="true" /> {l('Lepas tautan', 'Unlink')}
          </Button>
        </div>
      ) : !employee.is_active ? (
        <p className="text-xs text-muted-foreground">{l('Pegawai nonaktif tidak bisa ditautkan.', 'Inactive employees cannot be linked.')}</p>
      ) : (
        <form ref={formRef} onSubmit={link} className="space-y-2" noValidate>
          <div className="space-y-1.5">
            <Label htmlFor={selectId}>
              {l('Akun yang belum tertaut', 'Unlinked accounts')}
              <FieldRequirement required />
            </Label>
            <Select
              value={userId || NONE}
              onValueChange={(v) => {
                setUserId(v === NONE ? '' : v)
                setUserError(undefined)
              }}
            >
              <SelectTrigger
                id={selectId}
                className="w-full"
                aria-required="true"
                aria-invalid={userError ? true : undefined}
                aria-describedby={userError ? `${selectId}-err` : undefined}
              >
                <SelectValue placeholder={t('master.select')} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE}>{t('master.select')}</SelectItem>
                {users.map((u) => (
                  <SelectItem key={u.id} value={u.id}>
                    {userLabel(u)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {userError && (
              <p id={`${selectId}-err`} role="alert" className="text-xs font-medium text-destructive">
                {fieldMessage(userError, locale)}
              </p>
            )}
          </div>
          <div className="flex gap-2">
            <Button type="submit" size="sm" disabled={busy}>
              <Link2 className="size-3.5" aria-hidden="true" /> {l('Tautkan', 'Link')}
            </Button>
            {onClose && (
              <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onClose}>
                {t('common.close')}
              </Button>
            )}
          </div>
        </form>
      )}
      {(employee.user || !employee.is_active) && onClose && (
        <>
          <Separator />
          <div className="flex justify-end">
            <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onClose}>
              {t('common.close')}
            </Button>
          </div>
        </>
      )}
      {message !== null && (
        <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs font-medium text-destructive">
          {employeeErrorMessage(message, locale)}
        </p>
      )}
    </section>
  )
}
