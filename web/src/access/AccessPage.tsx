import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import { Copy, Plus, Trash2 } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ApiError, orgApi, type Company, type Department, type Site } from '@/org/api'
import { inputClass } from '@/org/form'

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

type Load<T> = { kind: 'loading' } | { kind: 'ok'; data: T } | { kind: 'error'; message: string }

/** Loads with fetcher whenever it or the reload counter changes. */
function useLoad<T>(fetcher: (signal: AbortSignal) => Promise<T>, toMessage: (err: unknown) => string) {
  const [attempt, setAttempt] = useState(0)
  const [state, setState] = useState<Load<T>>({ kind: 'loading' })
  useEffect(() => {
    const ctrl = new AbortController()
    fetcher(ctrl.signal)
      .then((data) => setState({ kind: 'ok', data }))
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setState({ kind: 'error', message: toMessage(err) })
      })
    return () => ctrl.abort()
  }, [fetcher, attempt, toMessage])
  const reload = useCallback(() => setAttempt((n) => n + 1), [])
  return [state, reload] as const
}

function Status({ state, onRetry }: { state: Load<unknown>; onRetry: () => void }) {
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

type Tab = 'roles' | 'assignments'

/** Role & hak akses: roles with their permission matrix, and who holds which role where. */
export function AccessPage({ token }: { token: string }) {
  // The access token is renewed every few minutes. Calls read the latest
  // one through getToken, which never changes identity, so a renewal does
  // not refetch everything or reset open forms.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])
  const [tab, setTab] = useState<Tab>('roles')
  const baseId = useId()
  const fetchBasics = useCallback(
    (signal: AbortSignal) =>
      Promise.all([accessApi.listPermissions(getToken(), signal), accessApi.listRoles(getToken(), signal)]).then(
        ([permissions, roles]) => ({ permissions, roles }),
      ),
    [getToken],
  )
  const [basics, reload] = useLoad(fetchBasics, accessErrorMessage)

  if (basics.kind !== 'ok') return <Status state={basics} onRetry={reload} />
  const { permissions, roles } = basics.data
  const tabs: { id: Tab; label: string }[] = [
    { id: 'roles', label: 'Role' },
    { id: 'assignments', label: 'Penugasan' },
  ]

  return (
    <div className="space-y-4">
      <div role="tablist" aria-label="Role & hak akses" className="flex gap-1 border-b">
        {tabs.map((t) => (
          <button
            key={t.id}
            id={`${baseId}-tab-${t.id}`}
            role="tab"
            type="button"
            aria-selected={tab === t.id}
            aria-controls={`${baseId}-panel-${t.id}`}
            tabIndex={tab === t.id ? 0 : -1}
            onClick={() => setTab(t.id)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
                const next = tab === 'roles' ? 'assignments' : 'roles'
                setTab(next)
                document.getElementById(`${baseId}-tab-${next}`)?.focus()
              }
            }}
            className="-mb-px border-b-2 border-transparent px-3 py-2 text-sm aria-selected:border-primary aria-selected:font-medium"
          >
            {t.label}
          </button>
        ))}
      </div>
      {/* Both panels stay mounted, so switching tabs keeps a half-edited role. */}
      <div
        role="tabpanel"
        id={`${baseId}-panel-roles`}
        aria-labelledby={`${baseId}-tab-roles`}
        hidden={tab !== 'roles'}
      >
        <RolesPanel getToken={getToken} permissions={permissions} roles={roles} onChanged={reload} />
      </div>
      <div
        role="tabpanel"
        id={`${baseId}-panel-assignments`}
        aria-labelledby={`${baseId}-tab-assignments`}
        hidden={tab !== 'assignments'}
      >
        <AssignmentsPanel getToken={getToken} permissions={permissions} roles={roles} onChanged={reload} />
      </div>
    </div>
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
  const [selectedId, setSelectedId] = useState<string | null>(roles[0]?.id ?? null)
  // The role a save just returned, shown until the reloaded list has it, so
  // the editor does not flash an empty form in between.
  const [justSaved, setJustSaved] = useState<Role | null>(null)
  const selected =
    roles.find((r) => r.id === selectedId) ?? (justSaved && justSaved.id === selectedId ? justSaved : null)
  const [creating, setCreating] = useState(false)

  const pick = (id: string) => {
    setCreating(false)
    setSelectedId(id)
  }

  return (
    <div className="grid gap-4 lg:grid-cols-[18rem_1fr]">
      <Card>
        <CardHeader className="flex flex-row items-center justify-between gap-2">
          <CardTitle className="text-base">Role</CardTitle>
          <Button size="sm" variant="outline" onClick={() => setCreating(true)}>
            <Plus aria-hidden /> Role baru
          </Button>
        </CardHeader>
        <CardContent>
          <ul className="space-y-1">
            {roles.map((r) => (
              <li key={r.id}>
                <button
                  type="button"
                  onClick={() => pick(r.id)}
                  aria-current={!creating && r.id === selectedId ? 'true' : undefined}
                  className="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted aria-[current=true]:bg-accent"
                >
                  <span className="truncate">{r.name}</span>
                  <span className="flex shrink-0 items-center gap-1">
                    {r.builtin_key && <Badge variant="secondary">Bawaan</Badge>}
                    <span className="text-xs text-muted-foreground" title="Jumlah pengguna">
                      {r.assigned_users}
                    </span>
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </CardContent>
      </Card>
      <RoleEditor
        // Remount on another role or a newer version, so a draft is never
        // sent with a version it was not based on (that would overwrite
        // someone else's change instead of failing with version_conflict).
        key={creating ? 'new' : selected ? `${selected.id}-${selected.version}` : 'none'}
        getToken={getToken}
        permissions={permissions}
        role={creating ? null : selected}
        onSaved={(saved) => {
          setCreating(false)
          setJustSaved(saved)
          setSelectedId(saved.id)
          onChanged()
        }}
        onDeleted={(deletedId) => {
          setSelectedId(roles.find((r) => r.id !== deletedId)?.id ?? null)
          onChanged()
        }}
      />
    </div>
  )
}

function RoleEditor({
  getToken,
  permissions,
  role,
  onSaved,
  onDeleted,
}: {
  getToken: () => string
  permissions: Permission[]
  role: Role | null
  onSaved: (role: Role) => void
  onDeleted: (id: string) => void
}) {
  const [draft, setDraft] = useState<Draft>(() => draftOf(role))
  const [copyName, setCopyName] = useState(role ? `${role.name} (salinan)` : '')
  const [error, setError] = useState<string | null>(null)
  const [fields, setFields] = useState<Partial<Record<string, string>>>({})
  const [busy, setBusy] = useState(false)
  const readOnly = role?.builtin_key != null
  const label = useMemo(() => labeler(permissions), [permissions])
  const nameId = useId()
  const descId = useId()
  const copyId = useId()

  const groups = useMemo(() => {
    const out = new Map<string, Permission[]>()
    for (const p of permissions) out.set(p.group, [...(out.get(p.group) ?? []), p])
    return [...out.entries()]
  }, [permissions])

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setError(null)
    setFields({})
    try {
      await action()
    } catch (err) {
      setError(accessErrorMessage(err, label))
      if (err instanceof ApiError) setFields(err.fields)
    } finally {
      setBusy(false)
    }
  }

  const input = () => ({
    name: draft.name,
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
    void run(async () => {
      const saved = role
        ? await accessApi.updateRole(getToken(), role, input())
        : await accessApi.createRole(getToken(), input())
      onSaved(saved)
    })
  }

  const remove = () => {
    if (!role || !window.confirm(`Hapus role "${role.name}"?`)) return
    void run(async () => {
      await accessApi.deleteRole(getToken(), role)
      onDeleted(role.id)
    })
  }

  const duplicate = () => {
    if (!role) return
    void run(async () => {
      const copy = await accessApi.duplicateRole(getToken(), role, copyName)
      onSaved(copy)
    })
  }

  const toggle = (code: string, on: boolean) =>
    setDraft((d) => {
      const perms = new Map(d.perms)
      if (on) perms.set(code, 'ALL')
      else perms.delete(code)
      return { ...d, perms }
    })
  const setScope = (code: string, scope: DataScope) =>
    setDraft((d) => ({ ...d, perms: new Map(d.perms).set(code, scope) }))

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">{role ? role.name : 'Role baru'}</CardTitle>
        {role && role.assigned_users > 0 && (
          <p className="text-sm text-muted-foreground">
            Dipakai {role.assigned_users} pengguna. Perubahan langsung berlaku untuk mereka (paling lambat ±1 menit).
          </p>
        )}
      </CardHeader>
      <CardContent>
        <form onSubmit={save} className="space-y-4">
          {readOnly ? (
            <div className="space-y-2 rounded-md border bg-muted/40 p-3 text-sm">
              <p>Role bawaan terkunci. Duplikat untuk membuat versi yang bisa diubah.</p>
              <div className="flex flex-wrap items-end gap-2">
                <div className="space-y-1">
                  <label htmlFor={copyId} className="text-xs text-muted-foreground">
                    Nama salinan
                  </label>
                  <input
                    id={copyId}
                    className={inputClass}
                    value={copyName}
                    onChange={(e) => setCopyName(e.target.value)}
                  />
                </div>
                <Button type="button" variant="outline" onClick={duplicate} disabled={busy || copyName.trim() === ''}>
                  <Copy aria-hidden /> Duplikat
                </Button>
              </div>
              {fields.name && <p className="text-xs text-destructive">{accessFieldMessage(fields.name)}</p>}
            </div>
          ) : (
            <div className="grid gap-3 md:grid-cols-2">
              <div className="space-y-1">
                <label htmlFor={nameId} className="text-sm font-medium">
                  Nama
                </label>
                <input
                  id={nameId}
                  className={inputClass}
                  value={draft.name}
                  maxLength={100}
                  aria-invalid={fields.name ? true : undefined}
                  aria-describedby={fields.name ? `${nameId}-err` : undefined}
                  onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                />
                {fields.name && (
                  <p id={`${nameId}-err`} className="text-xs text-destructive">
                    {accessFieldMessage(fields.name)}
                  </p>
                )}
              </div>
              <div className="space-y-1">
                <label htmlFor={descId} className="text-sm font-medium">
                  Keterangan
                </label>
                <input
                  id={descId}
                  className={inputClass}
                  value={draft.description}
                  maxLength={500}
                  onChange={(e) => setDraft({ ...draft, description: e.target.value })}
                />
              </div>
            </div>
          )}

          <table className="w-full text-sm">
            <caption className="sr-only">Hak akses role</caption>
            <thead>
              <tr className="border-b text-left text-xs text-muted-foreground">
                <th scope="col" className="py-2 font-medium">
                  Hak akses
                </th>
                <th scope="col" className="w-48 py-2 font-medium">
                  Cakupan data
                </th>
              </tr>
            </thead>
            {groups.map(([group, perms]) => (
              <tbody key={group}>
                <tr>
                  <th
                    scope="rowgroup"
                    colSpan={2}
                    className="pt-3 pb-1 text-left text-xs font-semibold uppercase text-muted-foreground"
                  >
                    {group}
                  </th>
                </tr>
                {perms.map((p) => {
                  const scope = draft.perms.get(p.code)
                  const err = fields[`permissions.${p.code}`]
                  return (
                    <tr key={p.code} className="border-b last:border-0">
                      <td className="py-1.5">
                        <label className="flex items-center gap-2">
                          <input
                            type="checkbox"
                            checked={scope !== undefined}
                            disabled={readOnly || busy}
                            onChange={(e) => toggle(p.code, e.target.checked)}
                          />
                          <span>{p.label}</span>
                          {p.is_sensitive && <Badge variant="outline">Sensitif</Badge>}
                        </label>
                        {err && <p className="pl-6 text-xs text-destructive">{accessFieldMessage(err)}</p>}
                      </td>
                      <td className="py-1.5">
                        {p.has_data_scope && scope !== undefined ? (
                          <select
                            aria-label={`Cakupan data ${p.label}`}
                            className={inputClass}
                            value={scope}
                            disabled={readOnly || busy}
                            onChange={(e) => setScope(p.code, e.target.value as DataScope)}
                          >
                            <option value="ALL">Semua di cakupan</option>
                            <option value="OWN">Hanya miliknya</option>
                          </select>
                        ) : (
                          <span className="text-xs text-muted-foreground">{scope ? 'Semua di cakupan' : '—'}</span>
                        )}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            ))}
          </table>

          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          {!readOnly && (
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={busy}>
                {role ? 'Simpan' : 'Buat role'}
              </Button>
              {role && (
                <Button type="button" variant="outline" onClick={remove} disabled={busy}>
                  <Trash2 aria-hidden /> Hapus
                </Button>
              )}
            </div>
          )}
        </form>
      </CardContent>
    </Card>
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

const deptModeLabel: Record<DepartmentMode, string> = {
  ALL: 'Semua departemen',
  FIXED: 'Departemen tertentu',
  FOLLOW_EMPLOYEE: 'Ikuti departemen pegawai',
}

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
  const [state, reload] = useLoad(fetcher, accessErrorMessage)
  const [error, setError] = useState<string | null>(null)
  const [removing, setRemoving] = useState<string | null>(null)
  const label = useMemo(() => labeler(permissions), [permissions])

  if (state.kind !== 'ok') return <Status state={state} onRetry={reload} />
  const { assignments, users, org } = state.data

  const siteName = (companyId: string | null, siteId: string | null) =>
    org.sites.get(companyId ?? '')?.find((s) => s.id === siteId)?.name ?? 'site tidak dikenal'
  const scopeLabel = (a: Assignment) => {
    switch (a.scope_type) {
      case 'TENANT':
        return 'Seluruh tenant'
      case 'COMPANY':
        return org.companies.find((c) => c.id === a.scope_id)?.name ?? 'perusahaan tidak dikenal'
      case 'SITE':
        return siteName(a.company_id, a.scope_id) + (a.include_descendants ? ' beserta bawahan' : '')
    }
  }
  const deptLabel = (a: Assignment) =>
    a.department_mode === 'FIXED'
      ? (org.departments.get(a.company_id ?? '')?.find((d) => d.id === a.department_id)?.name ??
        'departemen tidak dikenal')
      : deptModeLabel[a.department_mode]

  const remove = async (a: Assignment) => {
    if (removing || !window.confirm(`Cabut role "${a.role_name}" dari ${a.user_name || a.user_email}?`)) return
    setError(null)
    setRemoving(a.id)
    try {
      await accessApi.deleteAssignment(getToken(), a)
      reload()
      onChanged() // role user counts
    } catch (err) {
      setError(accessErrorMessage(err, label))
    } finally {
      setRemoving(null)
    }
  }

  return (
    <div className="space-y-4">
      <AssignmentForm
        getToken={getToken}
        permissions={permissions}
        roles={roles}
        users={users}
        org={org}
        onCreated={() => {
          reload()
          onChanged()
        }}
      />
      <Card>
        <CardHeader>
          <CardTitle className="text-base">Penugasan</CardTitle>
        </CardHeader>
        <CardContent className="space-y-2">
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          {assignments.length === 0 ? (
            <p className="text-sm text-muted-foreground">Belum ada penugasan.</p>
          ) : (
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b text-left text-xs text-muted-foreground">
                  <th scope="col" className="py-2 font-medium">
                    Pengguna
                  </th>
                  <th scope="col" className="py-2 font-medium">
                    Role
                  </th>
                  <th scope="col" className="py-2 font-medium">
                    Cakupan
                  </th>
                  <th scope="col" className="py-2 font-medium">
                    Departemen
                  </th>
                  <th scope="col" className="py-2">
                    <span className="sr-only">Aksi</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {assignments.map((a) => (
                  <tr key={a.id} className="border-b last:border-0">
                    <td className="py-2">{a.user_name || a.user_email}</td>
                    <td className="py-2">
                      <span className="flex items-center gap-1">
                        {a.role_name}
                        {/* Tells a built-in role from a custom one with a lookalike name. */}
                        {a.role_builtin_key && <Badge variant="secondary">Bawaan</Badge>}
                      </span>
                    </td>
                    <td className="py-2">{scopeLabel(a)}</td>
                    <td className="py-2">{deptLabel(a)}</td>
                    <td className="py-2 text-right">
                      <Button
                        size="sm"
                        variant="ghost"
                        aria-label={`Cabut ${a.role_name} dari ${a.user_name || a.user_email}`}
                        disabled={removing !== null}
                        onClick={() => void remove(a)}
                      >
                        <Trash2 aria-hidden />
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </CardContent>
      </Card>
    </div>
  )
}

function AssignmentForm({
  getToken,
  permissions,
  roles,
  users,
  org,
  onCreated,
}: {
  getToken: () => string
  permissions: Permission[]
  roles: Role[]
  users: User[]
  org: OrgData
  onCreated: () => void
}) {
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
  const [busy, setBusy] = useState(false)
  const id = useId()
  const label = useMemo(() => labeler(permissions), [permissions])

  const sensitive = useMemo(() => {
    const codes = new Set(permissions.filter((p) => p.is_sensitive).map((p) => p.code))
    return roles.find((r) => r.id === roleId)?.permissions.some((p) => codes.has(p.code)) ?? false
  }, [permissions, roles, roleId])

  const sites = org.sites.get(companyId) ?? []
  const departments = org.departments.get(companyId) ?? []

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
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
      onCreated()
    } catch (err) {
      setError(accessErrorMessage(err, label))
      if (err instanceof ApiError) setFields(err.fields)
    } finally {
      setBusy(false)
    }
  }

  const fieldError = (name: string) =>
    fields[name] ? (
      <p id={`${id}-${name}-err`} className="text-xs text-destructive">
        {accessFieldMessage(fields[name])}
      </p>
    ) : null
  const described = (name: string) => (fields[name] ? `${id}-${name}-err` : undefined)

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">Tambah penugasan</CardTitle>
      </CardHeader>
      <CardContent>
        <form onSubmit={(e) => void submit(e)} className="grid gap-3 md:grid-cols-3">
          <div className="space-y-1">
            <label htmlFor={`${id}-user`} className="text-sm font-medium">
              Pengguna
            </label>
            <select
              id={`${id}-user`}
              className={inputClass}
              value={userId}
              aria-describedby={described('user_id')}
              onChange={(e) => setUserId(e.target.value)}
            >
              <option value="">Pilih pengguna…</option>
              {users.map((u) => (
                <option key={u.id} value={u.id}>
                  {(u.display_name || u.email) + (u.status === 'active' ? '' : ' (nonaktif)')}
                </option>
              ))}
            </select>
            {fieldError('user_id')}
          </div>
          <div className="space-y-1">
            <label htmlFor={`${id}-role`} className="text-sm font-medium">
              Role
            </label>
            <select
              id={`${id}-role`}
              className={inputClass}
              value={roleId}
              aria-describedby={described('role_id')}
              onChange={(e) => setRoleId(e.target.value)}
            >
              <option value="">Pilih role…</option>
              {roles.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.name}
                </option>
              ))}
            </select>
            {fieldError('role_id')}
            {sensitive && (
              <p className="text-xs text-muted-foreground">
                Role ini berisi hak sensitif: hanya untuk seluruh tenant, semua departemen.
              </p>
            )}
          </div>
          <div className="space-y-1">
            <label htmlFor={`${id}-scope`} className="text-sm font-medium">
              Cakupan
            </label>
            <select
              id={`${id}-scope`}
              className={inputClass}
              value={scopeType}
              aria-describedby={described('scope_type')}
              onChange={(e) => {
                const next = e.target.value as ScopeType
                setScopeType(next)
                // A fixed department needs a company or site scope.
                if (next === 'TENANT' && deptMode === 'FIXED') setDeptMode('ALL')
              }}
            >
              <option value="TENANT">Seluruh tenant</option>
              <option value="COMPANY">Satu perusahaan</option>
              <option value="SITE">Satu site</option>
            </select>
            {fieldError('scope_type')}
          </div>

          {scopeType !== 'TENANT' && (
            <div className="space-y-1">
              <label htmlFor={`${id}-company`} className="text-sm font-medium">
                Perusahaan
              </label>
              <select
                id={`${id}-company`}
                className={inputClass}
                value={companyId}
                aria-describedby={scopeType === 'COMPANY' ? described('scope_id') : undefined}
                onChange={(e) => {
                  setCompanyId(e.target.value)
                  setSiteId('')
                  setDeptId('')
                }}
              >
                {org.companies.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
              {scopeType === 'COMPANY' && fieldError('scope_id')}
            </div>
          )}
          {scopeType === 'SITE' && (
            <div className="space-y-1">
              <label htmlFor={`${id}-site`} className="text-sm font-medium">
                Site
              </label>
              <select
                id={`${id}-site`}
                className={inputClass}
                value={siteId}
                aria-describedby={described('scope_id')}
                onChange={(e) => setSiteId(e.target.value)}
              >
                <option value="">Pilih site…</option>
                {sites.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
              {fieldError('scope_id')}
              <label className="flex items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  checked={withDescendants}
                  onChange={(e) => setWithDescendants(e.target.checked)}
                />
                Beserta semua site bawahannya
              </label>
            </div>
          )}

          <div className="space-y-1">
            <label htmlFor={`${id}-dept-mode`} className="text-sm font-medium">
              Departemen
            </label>
            <select
              id={`${id}-dept-mode`}
              className={inputClass}
              value={deptMode}
              aria-describedby={described('department_mode')}
              onChange={(e) => setDeptMode(e.target.value as DepartmentMode)}
            >
              {(Object.keys(deptModeLabel) as DepartmentMode[])
                .filter((m) => m !== 'FIXED' || scopeType !== 'TENANT')
                .map((m) => (
                  <option key={m} value={m}>
                    {deptModeLabel[m]}
                  </option>
                ))}
            </select>
            {fieldError('department_mode')}
          </div>
          {deptMode === 'FIXED' && (
            <div className="space-y-1">
              <label htmlFor={`${id}-dept`} className="text-sm font-medium">
                Pilih departemen
              </label>
              <select
                id={`${id}-dept`}
                className={inputClass}
                value={deptId}
                aria-describedby={described('department_id')}
                onChange={(e) => setDeptId(e.target.value)}
              >
                <option value="">Pilih departemen…</option>
                {departments.map((d) => (
                  <option key={d.id} value={d.id}>
                    {d.name}
                  </option>
                ))}
              </select>
              {fieldError('department_id')}
            </div>
          )}

          <div className="space-y-2 md:col-span-3">
            {error && (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
            <Button type="submit" disabled={busy}>
              <Plus aria-hidden /> Tambah penugasan
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  )
}
