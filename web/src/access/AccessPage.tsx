import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import { Copy, Lock, Plus, Shield, Trash2 } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { formatStatusLabel } from '@/components/ui/status'
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { TabButton, TabList, TabPanel, Tabs } from '@/components/ui/tabs'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { ApiError, orgApi, type Company, type Department, type Site } from '@/org/api'

import {
  accessApi,
  accessErrorMessage,
  accessFieldMessage,
  type Assignment,
  type DataScope,
  type DepartmentMode,
  type Permission,
  type Role,
  type RolePermission,
  type ScopeType,
  type User,
} from './api'

type Load<T> = { kind: 'loading' } | { kind: 'ok'; data: T } | { kind: 'error'; error: unknown }

/** Loads with fetcher whenever it or the reload counter changes. */
function useLoad<T>(fetcher: (signal: AbortSignal) => Promise<T>) {
  const [attempt, setAttempt] = useState(0)
  const [state, setState] = useState<Load<T>>({ kind: 'loading' })
  useEffect(() => {
    const ctrl = new AbortController()
    fetcher(ctrl.signal)
      .then((data) => setState({ kind: 'ok', data }))
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setState({ kind: 'error', error: err })
      })
    return () => ctrl.abort()
  }, [fetcher, attempt])
  const reload = useCallback(() => setAttempt((n) => n + 1), [])
  return [state, reload] as const
}

function Status({ state, onRetry }: { state: Load<unknown>; onRetry: () => void }) {
  const { locale, t } = useT()
  if (state.kind === 'loading') {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('common.loading')}
      </p>
    )
  }
  if (state.kind === 'error') {
    return (
      <Card>
        <CardContent className="space-y-3">
          <p role="alert" className="text-sm text-destructive">
            {accessErrorMessage(state.error, undefined, locale)}
          </p>
          <Button size="sm" variant="outline" onClick={onRetry}>
            {t('common.retry')}
          </Button>
        </CardContent>
      </Card>
    )
  }
  return null
}

type Tab = 'roles' | 'assignments'

/** Role & hak akses: roles with their permission matrix, and who holds which role where. */
export function AccessPage({ token }: { token: string }) {
  const { l } = useT()
  // The access token is renewed every few minutes. Calls read the latest
  // one through getToken, which never changes identity, so a renewal does
  // not refetch everything or reset open forms.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])
  const [tab, setTab] = useState<Tab>('roles')
  const fetchBasics = useCallback(
    (signal: AbortSignal) =>
      Promise.all([accessApi.listPermissions(getToken(), signal), accessApi.listRoles(getToken(), signal)]).then(
        ([permissions, roles]) => ({ permissions, roles }),
      ),
    [getToken],
  )
  const [basics, reload] = useLoad(fetchBasics)

  if (basics.kind !== 'ok') return <Status state={basics} onRetry={reload} />
  const { permissions, roles } = basics.data

  return (
    <Tabs value={tab} onValueChange={(v) => setTab(v as Tab)} className="space-y-4">
      <TabList aria-label={l('Role & hak akses', 'Roles & permissions')}>
        <TabButton value="roles">{l('Role', 'Roles')}</TabButton>
        <TabButton value="assignments">{l('Penugasan', 'Assignments')}</TabButton>
      </TabList>
      {/* Both panels stay mounted, so switching tabs keeps a half-edited role. */}
      <TabPanel value="roles" forceMount hidden={tab !== 'roles'}>
        <RolesPanel getToken={getToken} permissions={permissions} roles={roles} onChanged={reload} />
      </TabPanel>
      <TabPanel value="assignments" forceMount hidden={tab !== 'assignments'}>
        <AssignmentsPanel getToken={getToken} permissions={permissions} roles={roles} onChanged={reload} />
      </TabPanel>
    </Tabs>
  )
}

// ------------------------------------------------------------------ roles

function labeler(permissions: Permission[]) {
  const byCode = new Map(permissions.map((p) => [p.code, p.label]))
  return (code: string) => byCode.get(code) ?? code
}

type Draft = {
  name: string
  description: string
  perms: Map<string, DataScope>
}

function draftOf(role: Role | null): Draft {
  return {
    name: role?.name ?? '',
    description: role?.description ?? '',
    perms: new Map((role?.permissions ?? []).map((p) => [p.code, p.data_scope])),
  }
}

function RolesPanel({
  getToken,
  permissions,
  roles,
  onChanged,
}: {
  getToken: () => string
  permissions: Permission[]
  roles: Role[]
  onChanged: () => void
}) {
  const { t, l } = useT()
  const [modal, setModal] = useState<{ seq: number; target: 'new' | string } | null>(null)
  const [busy, setBusy] = useState(false)
  const seqRef = useRef(0)
  const openModal = (target: 'new' | string) => {
    seqRef.current += 1
    setModal({ seq: seqRef.current, target })
  }
  const closeModal = () => {
    if (busy) return
    seqRef.current += 1
    setModal(null)
  }
  const activeRole = modal && modal.target !== 'new' ? (roles.find((r) => r.id === modal.target) ?? null) : null
  const isNew = modal?.target === 'new'
  const readOnly = activeRole?.builtin_key != null

  return (
    <>
      <Card>
        <CardHeader className="border-b">
          <CardTitle>{l('Role', 'Roles')}</CardTitle>
          <CardDescription>{l('Pilih role untuk melihat atau mengubah matriks izin.', 'Select a role to view or edit its permission matrix.')}</CardDescription>
          <CardAction>
            <Button size="sm" onClick={() => openModal('new')}>
              <Plus aria-hidden="true" /> {l('Role baru', 'New role')}
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent>
          {roles.length === 0 ? (
            <p className="text-sm text-muted-foreground">{l('Belum ada role.', 'No roles yet.')}</p>
          ) : (
            <ul className="divide-y divide-[var(--border-subtle)] rounded-lg border border-border">
              {roles.map((r) => (
                <li key={r.id}>
                  <button
                    type="button"
                    onClick={() => openModal(r.id)}
                    className="flex w-full cursor-pointer items-center justify-between gap-3 px-4 py-3 text-left text-sm transition-colors hover:bg-muted/50"
                  >
                    <span className="flex min-w-0 items-center gap-2.5">
                      <Shield className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                      <span className="min-w-0">
                        <span className="block truncate font-medium text-foreground">{r.name}</span>
                        {r.description && (
                          <span className="block truncate text-xs text-muted-foreground">{r.description}</span>
                        )}
                      </span>
                    </span>
                    <span className="flex shrink-0 items-center gap-2">
                      {r.builtin_key && <Badge variant="neutral">{t('master.access.builtin')}</Badge>}
                      <span className="text-xs text-muted-foreground tabular-nums">
                        {l(`${r.permissions.length} izin`, `${r.permissions.length} permissions`)}
                      </span>
                      <span
                        className="inline-flex min-w-6 items-center justify-center rounded-sm bg-muted px-1.5 py-0.5 font-mono text-[11px] font-semibold text-muted-foreground tabular-nums"
                        title={l('Jumlah pengguna', 'Assigned users')}
                      >
                        {r.assigned_users}
                      </span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>

      <Dialog open={modal !== null} onOpenChange={(open) => { if (!open) closeModal() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <div className="flex flex-wrap items-center gap-2">
              <DialogTitle>{isNew ? l('Role baru', 'New role') : (activeRole?.name ?? l('Role', 'Role'))}</DialogTitle>
              {readOnly && (
                <Badge variant="neutral">
                  <Lock className="size-3" aria-hidden="true" /> {t('master.access.builtin')}
                </Badge>
              )}
            </div>
            <DialogDescription>
              {isNew
                ? l('Buat role baru dan pilih hak akses serta cakupan datanya.', 'Create a new role and select its permissions and data scopes.')
                : activeRole && activeRole.assigned_users > 0
                  ? l(
                      `Dipakai ${activeRole.assigned_users} pengguna. Perubahan langsung berlaku untuk mereka (paling lambat ±1 menit).`,
                      `Used by ${activeRole.assigned_users} users. Changes apply to them immediately (at most ~1 minute).`,
                    )
                  : readOnly
                    ? l(
                        'Role bawaan terkunci. Duplikat untuk membuat versi yang bisa diubah.',
                        'Built-in roles are locked. Duplicate to create an editable version.',
                      )
                    : l('Atur nama, keterangan, dan matriks hak akses untuk role ini.', 'Configure name, description, and permission matrix for this role.')}
            </DialogDescription>
          </DialogHeader>
          {modal && (isNew || activeRole) && (
            <RoleEditor
              // Remount on another role or a newer version, so a draft is never
              // sent with a version it was not based on (that would overwrite
              // someone else's change instead of failing with version_conflict).
              key={isNew ? `new:${modal.seq}` : `${modal.seq}:${activeRole!.id}-${activeRole!.version}`}
              getToken={getToken}
              permissions={permissions}
              role={isNew ? null : activeRole}
              onBusyChange={setBusy}
              onCancel={closeModal}
              onSaved={() => {
                if (seqRef.current === modal.seq) setModal(null)
                onChanged()
              }}
              onDeleted={() => {
                if (seqRef.current === modal.seq) setModal(null)
                onChanged()
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}

function RoleEditor({
  getToken,
  permissions,
  role,
  onBusyChange,
  onCancel,
  onSaved,
  onDeleted,
}: {
  getToken: () => string
  permissions: Permission[]
  role: Role | null
  onBusyChange?: (busy: boolean) => void
  onCancel: () => void
  onSaved: (role: Role) => void
  onDeleted: (id: string) => void
}) {
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const [draft, setDraft] = useState<Draft>(() => draftOf(role))
  const [copyName, setCopyName] = useState(() => (role ? `${role.name} (${l('salinan', 'copy')})` : ''))
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Partial<Record<string, string>>>({})
  const [focusErrorTick, setFocusErrorTick] = useState(0)
  const [busy, setBusy] = useState(false)
  const readOnly = role?.builtin_key != null
  const label = useMemo(() => labeler(permissions), [permissions])
  const nameId = useId()
  const descId = useId()
  const copyId = useId()
  const permBaseId = useId()
  const permErrorId = useId()
  const formRef = useRef<HTMLFormElement>(null)

  useEffect(() => {
    if (focusErrorTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusErrorTick])

  const clearField = (...keys: string[]) => {
    setFields((prev) => {
      let changed = false
      const next = { ...prev }
      for (const k of keys) {
        if (next[k]) {
          delete next[k]
          changed = true
        }
      }
      return changed ? next : prev
    })
  }

  const groups = useMemo(() => {
    const out = new Map<string, Permission[]>()
    for (const p of permissions) out.set(p.group, [...(out.get(p.group) ?? []), p])
    return [...out.entries()]
  }, [permissions])

  const run = async (action: () => Promise<void>, errorTitle: string) => {
    setBusy(true)
    onBusyChange?.(true)
    setError(null)
    setFields({})
    try {
      await action()
    } catch (err) {
      const msg = accessErrorMessage(err, label, locale)
      setError(msg)
      if (err instanceof ApiError) {
        setFields(err.fields)
        if (Object.keys(err.fields).length > 0) setFocusErrorTick((n) => n + 1)
      }
      toast({ title: errorTitle, description: msg, variant: 'danger' })
    } finally {
      setBusy(false)
      onBusyChange?.(false)
    }
  }

  const input = () => ({
    name: draft.name.trim(),
    description: draft.description,
    permissions: permissions
      .filter((p) => draft.perms.has(p.code))
      .map<RolePermission>((p) => ({
        code: p.code,
        data_scope: draft.perms.get(p.code) ?? 'ALL',
      })),
  })

  const save = (e: FormEvent) => {
    e.preventDefault()
    if (readOnly) return
    const local: Partial<Record<string, string>> = {}
    if (!draft.name.trim()) local.name = 'required'
    if (draft.perms.size === 0) local.permissions = 'required'
    if (Object.keys(local).length > 0) {
      setFields(local)
      setError(t('master.checkFields'))
      setFocusErrorTick((n) => n + 1)
      return
    }
    void run(
      async () => {
        const saved = role
          ? await accessApi.updateRole(getToken(), role, input())
          : await accessApi.createRole(getToken(), input())
        toast({
          title: role ? l('Role diperbarui', 'Role updated') : l('Role ditambahkan', 'Role added'),
          description: saved.name,
          variant: 'success',
        })
        onSaved(saved)
      },
      role ? l('Gagal memperbarui role', 'Failed to update role') : l('Gagal menambahkan role', 'Failed to add role'),
    )
  }

  const remove = () => {
    if (!role || !window.confirm(l(`Hapus role "${role.name}"?`, `Delete role "${role.name}"?`))) return
    void run(async () => {
      await accessApi.deleteRole(getToken(), role)
      toast({ title: l('Role dihapus', 'Role deleted'), description: role.name, variant: 'success' })
      onDeleted(role.id)
    }, l('Gagal menghapus role', 'Failed to delete role'))
  }

  const duplicate = () => {
    if (!role) return
    void run(async () => {
      const copy = await accessApi.duplicateRole(getToken(), role, copyName)
      toast({ title: l('Role diduplikat', 'Role duplicated'), description: copy.name, variant: 'success' })
      onSaved(copy)
    }, l('Gagal menduplikat role', 'Failed to duplicate role'))
  }

  const toggle = (code: string, on: boolean) => {
    setDraft((d) => {
      const perms = new Map(d.perms)
      if (on) perms.set(code, 'ALL')
      else perms.delete(code)
      return { ...d, perms }
    })
    clearField('permissions', `permissions.${code}`)
  }
  const setScope = (code: string, scope: DataScope) => {
    setDraft((d) => ({ ...d, perms: new Map(d.perms).set(code, scope) }))
    clearField(`permissions.${code}`)
  }

  return (
    <form ref={formRef} onSubmit={save} className="space-y-5" noValidate>
      {readOnly ? (
        <div className="space-y-3 rounded-lg border border-border bg-muted/40 p-3.5 text-sm">
          <p className="text-muted-foreground">
            {l('Role bawaan terkunci. Duplikat untuk membuat versi yang bisa diubah.', 'Built-in roles are locked. Duplicate to create an editable version.')}
          </p>
          <div className="flex flex-wrap items-end gap-2">
            <div className="min-w-56 flex-1 space-y-1.5">
              <Label htmlFor={copyId} className="text-xs text-muted-foreground">
                {l('Nama salinan', 'Copy name')}
                <FieldRequirement required />
              </Label>
              <Input
                id={copyId}
                value={copyName}
                aria-required="true"
                aria-invalid={fields.name ? true : undefined}
                aria-describedby={fields.name ? `${copyId}-err` : undefined}
                onChange={(e) => {
                  setCopyName(e.target.value)
                  clearField('name')
                }}
              />
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={duplicate}
              disabled={busy || copyName.trim() === ''}
            >
              <Copy aria-hidden="true" /> {l('Duplikat', 'Duplicate')}
            </Button>
          </div>
          {fields.name && (
            <p id={`${copyId}-err`} role="alert" className="text-xs font-medium text-destructive">
              {accessFieldMessage(fields.name, locale)}
            </p>
          )}
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor={nameId}>
              {t('master.name')}
              <FieldRequirement required />
            </Label>
            <Input
              id={nameId}
              value={draft.name}
              maxLength={100}
              aria-required="true"
              aria-invalid={fields.name ? true : undefined}
              aria-describedby={fields.name ? `${nameId}-err` : undefined}
              onChange={(e) => {
                setDraft({ ...draft, name: e.target.value })
                clearField('name')
              }}
            />
            {fields.name && (
              <p id={`${nameId}-err`} role="alert" className="text-xs font-medium text-destructive">
                {accessFieldMessage(fields.name, locale)}
              </p>
            )}
          </div>
          <div className="space-y-1.5">
            <Label htmlFor={descId}>
              {l('Keterangan', 'Description')}
              <FieldRequirement />
            </Label>
            <Input
              id={descId}
              value={draft.description}
              maxLength={500}
              onChange={(e) => setDraft({ ...draft, description: e.target.value })}
            />
          </div>
        </div>
      )}

      <div className="space-y-2">
        <div className="rounded-lg border border-border">
          <Table>
            <TableCaption className="sr-only">{l('Hak akses role', 'Role permissions')}</TableCaption>
            <TableHeader className="bg-[#F9FAFB] text-xs font-semibold text-muted-foreground">
              <TableRow className="hover:bg-transparent">
                <TableHead scope="col" className="px-3.5 py-2.5 text-xs font-semibold text-muted-foreground">
                  <span className="inline-flex items-center gap-1.5">
                    {l('Hak akses', 'Permission')}
                    {!readOnly && <FieldRequirement required />}
                  </span>
                </TableHead>
                <TableHead scope="col" className="w-52 px-3.5 py-2.5 text-xs font-semibold text-muted-foreground">
                  {l('Cakupan data', 'Data scope')}
                </TableHead>
              </TableRow>
            </TableHeader>
            {groups.map(([group, perms]) => (
              <TableBody key={group}>
                <TableRow className="border-b border-[var(--border-subtle)] bg-muted/30 hover:bg-muted/30">
                  <TableHead
                    scope="rowgroup"
                    colSpan={2}
                    className="h-auto px-3.5 py-2 text-left text-xs font-semibold tracking-wide text-muted-foreground uppercase"
                  >
                    {group}
                  </TableHead>
                </TableRow>
                {perms.map((p) => {
                  const scope = draft.perms.get(p.code)
                  const err = fields[`permissions.${p.code}`]
                  const permId = `${permBaseId}-${p.code}`
                  return (
                    <TableRow key={p.code} className="border-b border-[var(--border-subtle)] last:border-0 hover:bg-[#F9FAFB]">
                      <TableCell className="px-3.5 py-2 whitespace-normal">
                        <div className="flex flex-wrap items-center gap-2.5">
                          <Checkbox
                            id={permId}
                            checked={scope !== undefined}
                            disabled={readOnly || busy}
                            aria-invalid={fields.permissions || err ? true : undefined}
                            aria-describedby={err ? `${permId}-err` : fields.permissions ? permErrorId : undefined}
                            onCheckedChange={(checked) => toggle(p.code, checked === true)}
                          />
                          <Label
                            htmlFor={permId}
                            className={readOnly ? 'font-normal text-foreground' : 'cursor-pointer font-normal'}
                          >
                            {p.label}
                          </Label>
                          {p.is_sensitive && <Badge variant="warning">{l('Sensitif', 'Sensitive')}</Badge>}
                        </div>
                        {err && (
                          <p id={`${permId}-err`} role="alert" className="mt-1 pl-6 text-xs font-medium text-destructive">
                            {accessFieldMessage(err, locale)}
                          </p>
                        )}
                      </TableCell>
                      <TableCell className="px-3.5 py-2">
                        {p.has_data_scope && scope !== undefined ? (
                          <Select
                            value={scope}
                            disabled={readOnly || busy}
                            onValueChange={(v) => setScope(p.code, v as DataScope)}
                          >
                            <SelectTrigger
                              size="sm"
                              aria-label={l(`Cakupan data ${p.label}`, `Data scope for ${p.label}`)}
                              className="w-full text-xs"
                            >
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="ALL">{l('Semua di cakupan', 'All in scope')}</SelectItem>
                              <SelectItem value="OWN">{l('Hanya miliknya', 'Own only')}</SelectItem>
                            </SelectContent>
                          </Select>
                        ) : (
                          <span className="text-xs text-muted-foreground">{scope ? l('Semua di cakupan', 'All in scope') : '—'}</span>
                        )}
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            ))}
          </Table>
        </div>
        {fields.permissions && (
          <p id={permErrorId} role="alert" className="text-xs font-medium text-destructive">
            {accessFieldMessage(fields.permissions, locale, 'permissions')}
          </p>
        )}
      </div>

      {error && (
        <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs font-medium text-destructive">
          {error}
        </p>
      )}
      <Separator />
      {readOnly ? (
        <div className="flex justify-end">
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onCancel}>
            {t('common.close')}
          </Button>
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" size="sm" disabled={busy}>
            {role ? t('common.save') : l('Buat role', 'Create role')}
          </Button>
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onCancel}>
            {t('common.cancel')}
          </Button>
          {role && (
            <Button type="button" size="sm" variant="destructive" className="ml-auto" onClick={remove} disabled={busy}>
              <Trash2 aria-hidden="true" /> {t('common.delete')}
            </Button>
          )}
        </div>
      )}
    </form>
  )
}

// ------------------------------------------------------------ assignments

interface OrgData {
  companies: Company[]
  sites: Map<string, Site[]>
  departments: Map<string, Department[]>
}

interface AssignmentData {
  assignments: Assignment[]
  users: User[]
  org: OrgData
}

const NONE = '__none__'
const deptModes: DepartmentMode[] = ['ALL', 'FIXED', 'FOLLOW_EMPLOYEE']

function AssignmentsPanel({
  getToken,
  permissions,
  roles,
  onChanged,
}: {
  getToken: () => string
  onChanged: () => void
  permissions: Permission[]
  roles: Role[]
}) {
  const { locale, t, l } = useT()
  const fetcher = useCallback(
    async (signal: AbortSignal): Promise<AssignmentData> => {
      const [assignments, users, companies] = await Promise.all([
        accessApi.listAssignments(getToken(), signal),
        accessApi.listUsers(getToken(), signal),
        orgApi.listCompanies(getToken(), signal),
      ])
      const perCompany = await Promise.all(
        companies.map((c) =>
          Promise.all([orgApi.listSites(getToken(), c.id, signal), orgApi.listDepartments(getToken(), c.id, signal)]),
        ),
      )
      const sites = new Map(companies.map((c, i) => [c.id, perCompany[i][0]]))
      const departments = new Map(companies.map((c, i) => [c.id, perCompany[i][1]]))
      return { assignments, users, org: { companies, sites, departments } }
    },
    [getToken],
  )
  const { toast } = useToast()
  const [state, reload] = useLoad(fetcher)
  const [error, setError] = useState<string | null>(null)
  const [removing, setRemoving] = useState<string | null>(null)
  const [creatingSeq, setCreatingSeq] = useState<number | null>(null)
  const [creatingBusy, setCreatingBusy] = useState(false)
  const seqRef = useRef(0)
  const label = useMemo(() => labeler(permissions), [permissions])

  const openCreating = () => {
    seqRef.current += 1
    setCreatingSeq(seqRef.current)
  }
  const closeCreating = () => {
    if (creatingBusy) return
    seqRef.current += 1
    setCreatingSeq(null)
  }

  const scopeTypeBadge: Record<ScopeType, { label: string; variant: 'accent' | 'info' | 'success' }> = {
    TENANT: { label: formatStatusLabel('TENANT', locale), variant: 'accent' },
    COMPANY: { label: t('master.company'), variant: 'info' },
    SITE: { label: formatStatusLabel('SITE', locale), variant: 'success' },
  }

  if (state.kind !== 'ok') return <Status state={state} onRetry={reload} />
  const { assignments, users, org } = state.data

  const siteName = (companyId: string | null, siteId: string | null) =>
    org.sites.get(companyId ?? '')?.find((s) => s.id === siteId)?.name ?? l('site tidak dikenal', 'unknown site')
  const scopeLabel = (a: Assignment) => {
    switch (a.scope_type) {
      case 'TENANT':
        return l('Seluruh tenant', 'Entire tenant')
      case 'COMPANY':
        return org.companies.find((c) => c.id === a.scope_id)?.name ?? l('perusahaan tidak dikenal', 'unknown company')
      case 'SITE':
        return siteName(a.company_id, a.scope_id) + (a.include_descendants ? l(' beserta bawahan', ' and sub-sites') : '')
    }
  }
  const deptLabel = (a: Assignment) =>
    a.department_mode === 'FIXED'
      ? (org.departments.get(a.company_id ?? '')?.find((d) => d.id === a.department_id)?.name ??
        l('departemen tidak dikenal', 'unknown department'))
      : t(`master.access.deptMode.${a.department_mode}`)

  const remove = async (a: Assignment) => {
    if (
      removing ||
      !window.confirm(
        l(
          `Cabut role "${a.role_name}" dari ${a.user_name || a.user_email}?`,
          `Revoke role "${a.role_name}" from ${a.user_name || a.user_email}?`,
        ),
      )
    ) {
      return
    }
    setError(null)
    setRemoving(a.id)
    try {
      await accessApi.deleteAssignment(getToken(), a)
      toast({
        title: l('Penugasan dicabut', 'Assignment revoked'),
        description: l(
          `${a.role_name} dari ${a.user_name || a.user_email}`,
          `${a.role_name} from ${a.user_name || a.user_email}`,
        ),
        variant: 'success',
      })
      reload()
      onChanged() // role user counts
    } catch (err) {
      const msg = accessErrorMessage(err, label, locale)
      setError(msg)
      toast({ title: l('Gagal mencabut penugasan', 'Failed to revoke assignment'), description: msg, variant: 'danger' })
    } finally {
      setRemoving(null)
    }
  }

  const columns: Column<Assignment>[] = [
    {
      id: 'user',
      header: l('Pengguna', 'User'),
      cell: (a) => <span className="font-medium text-foreground">{a.user_name || a.user_email}</span>,
    },
    {
      id: 'role',
      header: l('Role', 'Role'),
      cell: (a) => (
        <span className="inline-flex flex-wrap items-center gap-1.5">
          <span>{a.role_name}</span>
          {/* Tells a built-in role from a custom one with a lookalike name. */}
          {a.role_builtin_key && <Badge variant="neutral">{t('master.access.builtin')}</Badge>}
        </span>
      ),
    },
    {
      id: 'scope',
      header: l('Cakupan', 'Scope'),
      cell: (a) => {
        const badge = scopeTypeBadge[a.scope_type]
        return (
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge variant={badge.variant}>{badge.label}</Badge>
            <span>{scopeLabel(a)}</span>
          </div>
        )
      },
    },
    {
      id: 'department',
      header: t('master.department'),
      cell: (a) => (
        <Badge variant={a.department_mode === 'FOLLOW_EMPLOYEE' ? 'info' : a.department_mode === 'FIXED' ? 'outline' : 'neutral'}>
          {deptLabel(a)}
        </Badge>
      ),
    },
    {
      id: 'actions',
      header: '',
      align: 'right',
      cell: (a) => (
        <Button
          size="icon-sm"
          variant="ghost"
          aria-label={l(
            `Cabut ${a.role_name} dari ${a.user_name || a.user_email}`,
            `Revoke ${a.role_name} from ${a.user_name || a.user_email}`,
          )}
          disabled={removing !== null}
          className="text-muted-foreground hover:text-destructive"
          onClick={() => void remove(a)}
        >
          <Trash2 className="size-4" aria-hidden="true" />
        </Button>
      ),
    },
  ]

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader className="border-b">
          <CardTitle>{l('Penugasan', 'Assignments')}</CardTitle>
          <CardDescription>
            {l(
              'Daftar pengguna, role, cakupan organisasi, dan filter departemen aktif.',
              'List of users, roles, organization scopes, and active department filters.',
            )}
          </CardDescription>
          <CardAction>
            <Button size="sm" onClick={openCreating}>
              <Plus aria-hidden="true" /> {l('Tambah penugasan', 'Add assignment')}
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent className="space-y-3">
          {error && (
            <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs font-medium text-destructive">
              {error}
            </p>
          )}
          {assignments.length === 0 ? (
            <p className="text-sm text-muted-foreground">{l('Belum ada penugasan.', 'No assignments yet.')}</p>
          ) : (
            <DataTable
              caption={l('Daftar penugasan', 'Assignment list')}
              columns={columns}
              rows={assignments}
              rowKey={(a) => a.id}
            />
          )}
        </CardContent>
      </Card>

      <Dialog open={creatingSeq !== null} onOpenChange={(open) => { if (!open) closeCreating() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{l('Tambah penugasan', 'Add assignment')}</DialogTitle>
            <DialogDescription>
              {l(
                'Tetapkan role beserta cakupan organisasi dan departemen untuk pengguna.',
                'Assign a role along with organization and department scope for a user.',
              )}
            </DialogDescription>
          </DialogHeader>
          {creatingSeq !== null && (
            <AssignmentForm
              key={creatingSeq}
              getToken={getToken}
              permissions={permissions}
              roles={roles}
              users={users}
              org={org}
              onBusyChange={setCreatingBusy}
              onCancel={closeCreating}
              onCreated={() => {
                if (seqRef.current === creatingSeq) setCreatingSeq(null)
                reload()
                onChanged()
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}

function AssignmentForm({
  getToken,
  permissions,
  roles,
  users,
  org,
  onBusyChange,
  onCancel,
  onCreated,
}: {
  getToken: () => string
  permissions: Permission[]
  roles: Role[]
  users: User[]
  org: OrgData
  onBusyChange?: (busy: boolean) => void
  onCancel: () => void
  onCreated: () => void
}) {
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const [userId, setUserId] = useState('')
  const [roleId, setRoleId] = useState('')
  const [scopeType, setScopeType] = useState<ScopeType>('SITE')
  const [companyId, setCompanyId] = useState(org.companies[0]?.id ?? '')
  const [siteId, setSiteId] = useState('')
  const [withDescendants, setWithDescendants] = useState(false)
  const [deptMode, setDeptMode] = useState<DepartmentMode>('FOLLOW_EMPLOYEE')
  const [deptId, setDeptId] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Partial<Record<string, string>>>({})
  const [focusErrorTick, setFocusErrorTick] = useState(0)
  const [busy, setBusy] = useState(false)
  const id = useId()
  const formRef = useRef<HTMLFormElement>(null)
  const label = useMemo(() => labeler(permissions), [permissions])

  useEffect(() => {
    if (focusErrorTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusErrorTick])

  const clearField = (...keys: string[]) => {
    setFields((prev) => {
      let changed = false
      const next = { ...prev }
      for (const k of keys) {
        if (next[k]) {
          delete next[k]
          changed = true
        }
      }
      return changed ? next : prev
    })
  }

  const sensitive = useMemo(() => {
    const codes = new Set(permissions.filter((p) => p.is_sensitive).map((p) => p.code))
    return roles.find((r) => r.id === roleId)?.permissions.some((p) => codes.has(p.code)) ?? false
  }, [permissions, roles, roleId])

  const sites = org.sites.get(companyId) ?? []
  const departments = org.departments.get(companyId) ?? []

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const local: Partial<Record<string, string>> = {}
    if (!userId) local.user_id = 'required'
    if (!roleId) local.role_id = 'required'
    if (scopeType === 'COMPANY' && !companyId) local.scope_id = 'required'
    if (scopeType === 'SITE' && !siteId) local.scope_id = 'required'
    if (deptMode === 'FIXED' && !deptId) local.department_id = 'required'
    if (Object.keys(local).length > 0) {
      setFields(local)
      setError(t('master.checkFields'))
      setFocusErrorTick((n) => n + 1)
      return
    }
    setBusy(true)
    onBusyChange?.(true)
    setError(null)
    setFields({})
    try {
      await accessApi.createAssignment(getToken(), {
        user_id: userId,
        role_id: roleId,
        scope_type: scopeType,
        scope_id: scopeType === 'TENANT' ? null : scopeType === 'COMPANY' ? companyId || null : siteId || null,
        include_descendants: scopeType === 'SITE' && withDescendants,
        department_mode: deptMode,
        department_id: deptMode === 'FIXED' ? deptId || null : null,
      })
      const assignedRole = roles.find((r) => r.id === roleId)?.name
      const assignedUser = users.find((u) => u.id === userId)
      toast({
        title: l('Penugasan ditambahkan', 'Assignment added'),
        description:
          assignedRole && assignedUser
            ? l(
                `${assignedRole} untuk ${assignedUser.display_name || assignedUser.email}`,
                `${assignedRole} for ${assignedUser.display_name || assignedUser.email}`,
              )
            : undefined,
        variant: 'success',
      })
      onCreated()
    } catch (err) {
      const msg = accessErrorMessage(err, label, locale)
      setError(msg)
      if (err instanceof ApiError) {
        setFields(err.fields)
        if (Object.keys(err.fields).length > 0) setFocusErrorTick((n) => n + 1)
      }
      toast({ title: l('Gagal menambahkan penugasan', 'Failed to add assignment'), description: msg, variant: 'danger' })
    } finally {
      setBusy(false)
      onBusyChange?.(false)
    }
  }

  const fieldError = (name: string) =>
    fields[name] ? (
      <p id={`${id}-${name}-err`} role="alert" className="text-xs font-medium text-destructive">
        {accessFieldMessage(fields[name], locale)}
      </p>
    ) : null
  const described = (name: string) => (fields[name] ? `${id}-${name}-err` : undefined)

  return (
    <form ref={formRef} onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
      <div className="space-y-1.5">
            <Label htmlFor={`${id}-user`}>
              {l('Pengguna', 'User')}
              <FieldRequirement required />
            </Label>
            <Select
              value={userId || NONE}
              onValueChange={(v) => {
                setUserId(v === NONE ? '' : v)
                clearField('user_id')
              }}
            >
              <SelectTrigger
                id={`${id}-user`}
                className="w-full"
                aria-required="true"
                aria-invalid={fields.user_id ? true : undefined}
                aria-describedby={described('user_id')}
              >
                <SelectValue placeholder={l('Pilih pengguna…', 'Select user…')} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE}>{l('Pilih pengguna…', 'Select user…')}</SelectItem>
                {users.map((u) => (
                  <SelectItem key={u.id} value={u.id}>
                    {(u.display_name || u.email) + (u.status === 'active' ? '' : ` (${l('nonaktif', 'inactive')})`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {fieldError('user_id')}
          </div>
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-role`}>
              {l('Role', 'Role')}
              <FieldRequirement required />
            </Label>
            <Select
              value={roleId || NONE}
              onValueChange={(v) => {
                setRoleId(v === NONE ? '' : v)
                clearField('role_id')
              }}
            >
              <SelectTrigger
                id={`${id}-role`}
                className="w-full"
                aria-required="true"
                aria-invalid={fields.role_id ? true : undefined}
                aria-describedby={described('role_id')}
              >
                <SelectValue placeholder={l('Pilih role…', 'Select role…')} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE}>{l('Pilih role…', 'Select role…')}</SelectItem>
                {roles.map((r) => (
                  <SelectItem key={r.id} value={r.id}>
                    {r.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {fieldError('role_id')}
            {sensitive && (
              <p className="text-xs text-muted-foreground">
                {l(
                  'Role ini berisi hak sensitif: hanya untuk seluruh tenant, semua departemen.',
                  'This role contains sensitive permissions: only allowed for the entire tenant and all departments.',
                )}
              </p>
            )}
          </div>
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-scope`}>
              {l('Cakupan', 'Scope')}
              <FieldRequirement required />
            </Label>
            <Select
              value={scopeType}
              onValueChange={(v) => {
                const next = v as ScopeType
                setScopeType(next)
                // A fixed department needs a company or site scope.
                if (next === 'TENANT' && deptMode === 'FIXED') setDeptMode('ALL')
                clearField('scope_type', 'scope_id', 'department_id')
              }}
            >
              <SelectTrigger
                id={`${id}-scope`}
                className="w-full"
                aria-required="true"
                aria-invalid={fields.scope_type ? true : undefined}
                aria-describedby={described('scope_type')}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="TENANT">{l('Seluruh tenant', 'Entire tenant')}</SelectItem>
                <SelectItem value="COMPANY">{l('Satu perusahaan', 'Single company')}</SelectItem>
                <SelectItem value="SITE">{l('Satu site', 'Single site')}</SelectItem>
              </SelectContent>
            </Select>
            {fieldError('scope_type')}
          </div>

          {scopeType !== 'TENANT' && (
            <div className="space-y-1.5">
              <Label htmlFor={`${id}-company`}>
                {t('master.company')}
                <FieldRequirement required />
              </Label>
              <Select
                value={companyId || NONE}
                onValueChange={(v) => {
                  setCompanyId(v === NONE ? '' : v)
                  setSiteId('')
                  setDeptId('')
                  clearField('scope_id', 'department_id')
                }}
              >
                <SelectTrigger
                  id={`${id}-company`}
                  className="w-full"
                  aria-required="true"
                  aria-invalid={scopeType === 'COMPANY' && fields.scope_id ? true : undefined}
                  aria-describedby={scopeType === 'COMPANY' ? described('scope_id') : undefined}
                >
                  <SelectValue placeholder={t('master.select')} />
                </SelectTrigger>
                <SelectContent>
                  {org.companies.length === 0 && <SelectItem value={NONE}>{t('master.select')}</SelectItem>}
                  {org.companies.map((c) => (
                    <SelectItem key={c.id} value={c.id}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {scopeType === 'COMPANY' && fieldError('scope_id')}
            </div>
          )}
          {scopeType === 'SITE' && (
            <div className="space-y-2">
              <div className="space-y-1.5">
                <Label htmlFor={`${id}-site`}>
                  {t('master.site')}
                  <FieldRequirement required />
                </Label>
                <Select
                  value={siteId || NONE}
                  onValueChange={(v) => {
                    setSiteId(v === NONE ? '' : v)
                    clearField('scope_id')
                  }}
                >
                  <SelectTrigger
                    id={`${id}-site`}
                    className="w-full"
                    aria-required="true"
                    aria-invalid={fields.scope_id ? true : undefined}
                    aria-describedby={described('scope_id')}
                  >
                    <SelectValue placeholder={l('Pilih site…', 'Select site…')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>{l('Pilih site…', 'Select site…')}</SelectItem>
                    {sites.map((s) => (
                      <SelectItem key={s.id} value={s.id}>
                        {s.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {fieldError('scope_id')}
              </div>
              <div className="flex items-center gap-2">
                <Checkbox
                  id={`${id}-descendants`}
                  checked={withDescendants}
                  onCheckedChange={(checked) => setWithDescendants(checked === true)}
                />
                <Label htmlFor={`${id}-descendants`} className="cursor-pointer text-xs font-normal">
                  {l('Beserta semua site bawahannya', 'Include all sub-sites')}
                </Label>
              </div>
            </div>
          )}

          <div className="space-y-1.5">
            <Label htmlFor={`${id}-dept-mode`}>
              {t('master.department')}
              <FieldRequirement required />
            </Label>
            <Select
              value={deptMode}
              onValueChange={(v) => {
                setDeptMode(v as DepartmentMode)
                clearField('department_mode', 'department_id')
              }}
            >
              <SelectTrigger
                id={`${id}-dept-mode`}
                className="w-full"
                aria-required="true"
                aria-invalid={fields.department_mode ? true : undefined}
                aria-describedby={described('department_mode')}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {deptModes
                  .filter((m) => m !== 'FIXED' || scopeType !== 'TENANT')
                  .map((m) => (
                    <SelectItem key={m} value={m}>
                      {t(`master.access.deptMode.${m}`)}
                    </SelectItem>
                  ))}
              </SelectContent>
            </Select>
            {fieldError('department_mode')}
          </div>
          {deptMode === 'FIXED' && (
            <div className="space-y-1.5">
              <Label htmlFor={`${id}-dept`}>
                {l('Pilih departemen', 'Select department')}
                <FieldRequirement required />
              </Label>
              <Select
                value={deptId || NONE}
                onValueChange={(v) => {
                  setDeptId(v === NONE ? '' : v)
                  clearField('department_id')
                }}
              >
                <SelectTrigger
                  id={`${id}-dept`}
                  className="w-full"
                  aria-required="true"
                  aria-invalid={fields.department_id ? true : undefined}
                  aria-describedby={described('department_id')}
                >
                  <SelectValue placeholder={l('Pilih departemen…', 'Select department…')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE}>{l('Pilih departemen…', 'Select department…')}</SelectItem>
                  {departments.map((d) => (
                    <SelectItem key={d.id} value={d.id}>
                      {d.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {fieldError('department_id')}
            </div>
          )}

          <div className="space-y-3">
            {error && (
              <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs font-medium text-destructive">
                {error}
              </p>
            )}
            <Separator />
            <div className="flex flex-wrap items-center gap-2">
              <Button type="submit" size="sm" disabled={busy}>
                <Plus aria-hidden="true" /> {l('Tambah penugasan', 'Add assignment')}
              </Button>
              <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onCancel}>
                {t('common.cancel')}
              </Button>
            </div>
          </div>
        </form>
  )
}
