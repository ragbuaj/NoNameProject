import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import { Copy, Lock, Plus, Shield, Trash2, UserCheck } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { StatusPill } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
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
      <p role="status" className="text-[13px] text-ink-secondary">
        Memuat…
      </p>
    )
  }
  if (state.kind === 'error') {
    return (
      <div className="space-y-2 rounded-[14px] border border-danger-outline bg-tone-danger-bg p-4">
        <p role="alert" className="text-[13px] font-medium text-tone-danger-fg">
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
      <div role="tablist" aria-label="Role & hak akses" className="flex gap-1 border-b border-border">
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
                e.preventDefault()
                const next = tab === 'roles' ? 'assignments' : 'roles'
                setTab(next)
                document.getElementById(`${baseId}-tab-${next}`)?.focus()
              } else if (e.key === 'Home') {
                e.preventDefault()
                setTab('roles')
                document.getElementById(`${baseId}-tab-roles`)?.focus()
              } else if (e.key === 'End') {
                e.preventDefault()
                setTab('assignments')
                document.getElementById(`${baseId}-tab-assignments`)?.focus()
              }
            }}
            className="-mb-px border-b-2 border-transparent px-4 py-2.5 text-[13px] font-semibold text-ink-secondary outline-none transition-colors hover:text-ink focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-selected:border-primary aria-selected:font-bold aria-selected:text-primary"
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

  const builtinRoles = useMemo(() => roles.filter((r) => r.builtin_key != null), [roles])
  const customRoles = useMemo(() => roles.filter((r) => r.builtin_key == null), [roles])

  const pick = (id: string) => {
    setCreating(false)
    setSelectedId(id)
  }

  const renderRoleButton = (r: Role, isBuiltin: boolean) => (
    <li key={r.id}>
      <button
        type="button"
        onClick={() => pick(r.id)}
        aria-current={!creating && r.id === selectedId ? 'true' : undefined}
        className="flex h-11 w-full items-center gap-2.5 rounded-[10px] px-2.5 text-left text-[13px] font-semibold text-ink outline-none transition-colors hover:bg-canvas focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=true]:bg-cobalt-tint aria-[current=true]:font-bold aria-[current=true]:text-primary"
      >
        {isBuiltin ? (
          <Lock className="size-3.5 shrink-0 text-ink-muted" aria-hidden="true" />
        ) : (
          <Shield className="size-3.5 shrink-0 opacity-80" aria-hidden="true" />
        )}
        <span className="min-w-0 flex-1 truncate">{r.name}</span>
        <span className="shrink-0 font-mono text-[11px] font-semibold opacity-75" title="Jumlah pengguna">
          {r.assigned_users}
        </span>
      </button>
    </li>
  )

  return (
    <div className="grid gap-4 lg:grid-cols-[18.5rem_minmax(0,1fr)]">
      <section className="self-start rounded-[18px] border border-border bg-surface p-4">
        <div className="mb-3 flex items-center justify-between gap-2">
          <h2 className="text-[15px] font-bold text-ink">Daftar Role</h2>
          <Button size="sm" variant="outline" onClick={() => setCreating(true)}>
            <Plus aria-hidden="true" /> Role baru
          </Button>
        </div>

        <div className="space-y-3">
          {builtinRoles.length > 0 && (
            <div className="space-y-1">
              <p className="px-2 py-1 text-[11px] font-bold uppercase tracking-[0.06em] text-ink-muted">Role Bawaan</p>
              <ul className="space-y-0.5">{builtinRoles.map((r) => renderRoleButton(r, true))}</ul>
            </div>
          )}
          <div className="space-y-1">
            <p className="px-2 py-1 text-[11px] font-bold uppercase tracking-[0.06em] text-ink-muted">Role Custom</p>
            {customRoles.length > 0 ? (
              <ul className="space-y-0.5">{customRoles.map((r) => renderRoleButton(r, false))}</ul>
            ) : (
              <p className="px-2 py-1 text-xs text-ink-muted">Belum ada role custom.</p>
            )}
          </div>
        </div>
      </section>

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
    <section className="rounded-[18px] border border-border bg-surface p-5">
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-lg font-bold text-ink">{role ? role.name : 'Role baru'}</h2>
            {role && (
              <StatusPill tone={readOnly ? 'neutral' : 'info'} dot={false}>
                {readOnly ? 'Bawaan' : 'Custom'}
              </StatusPill>
            )}
          </div>
          {role && role.assigned_users > 0 && (
            <p className="text-xs font-medium text-ink-secondary">
              Dipakai {role.assigned_users} pengguna. Perubahan langsung berlaku untuk mereka (paling lambat ±1 menit).
            </p>
          )}
        </div>
      </div>

      <form onSubmit={save} className="space-y-4">
        {readOnly ? (
          <div className="space-y-3 rounded-[14px] border border-border bg-canvas p-4 text-[13px]">
            <p className="font-medium text-ink-secondary">
              Role bawaan terkunci. Duplikat untuk membuat versi custom yang bisa diubah.
            </p>
            <div className="flex flex-wrap items-end gap-2.5">
              <div className="min-w-[14rem] flex-1 space-y-1">
                <label htmlFor={copyId} className="block text-xs font-semibold text-ink-secondary">
                  Nama salinan
                </label>
                <input
                  id={copyId}
                  className={inputClass}
                  value={copyName}
                  aria-invalid={fields.name ? true : undefined}
                  aria-describedby={fields.name ? `${copyId}-err` : undefined}
                  onChange={(e) => setCopyName(e.target.value)}
                />
              </div>
              <Button type="button" variant="outline" onClick={duplicate} disabled={busy || copyName.trim() === ''}>
                <Copy aria-hidden="true" /> Duplikat
              </Button>
            </div>
            {fields.name && (
              <p id={`${copyId}-err`} className="text-xs font-medium text-destructive">
                {accessFieldMessage(fields.name)}
              </p>
            )}
          </div>
        ) : (
          <div className="grid gap-3.5 md:grid-cols-2">
            <div className="space-y-1.5">
              <label htmlFor={nameId} className="block text-[13px] font-semibold text-ink">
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
                <p id={`${nameId}-err`} className="text-xs font-medium text-destructive">
                  {accessFieldMessage(fields.name)}
                </p>
              )}
            </div>
            <div className="space-y-1.5">
              <label htmlFor={descId} className="block text-[13px] font-semibold text-ink">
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

        <div className="overflow-x-auto rounded-[14px] border border-border">
          <table className="w-full text-[13px]">
            <caption className="sr-only">Hak akses role</caption>
            <thead className="border-b border-border bg-canvas text-left text-[11px] font-bold uppercase tracking-[0.04em] text-ink-secondary">
              <tr>
                <th scope="col" className="h-[40px] px-4 font-bold">
                  Hak akses
                </th>
                <th scope="col" className="h-[40px] w-52 px-4 font-bold">
                  Cakupan data
                </th>
              </tr>
            </thead>
            {groups.map(([group, perms]) => (
              <tbody key={group}>
                <tr className="border-t border-border bg-canvas/60">
                  <th
                    scope="rowgroup"
                    colSpan={2}
                    className="px-4 py-2 text-left text-[11px] font-bold uppercase tracking-[0.06em] text-ink-muted"
                  >
                    {group}
                  </th>
                </tr>
                {perms.map((p) => {
                  const scope = draft.perms.get(p.code)
                  const err = fields[`permissions.${p.code}`]
                  return (
                    <tr
                      key={p.code}
                      className={`border-t border-border transition-colors ${p.is_sensitive ? 'bg-tone-warning-bg/35' : 'bg-surface hover:bg-canvas/50'}`}
                    >
                      <td className="px-4 py-2.5">
                        <label className="flex flex-wrap items-center gap-2.5">
                          <input
                            type="checkbox"
                            className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
                            checked={scope !== undefined}
                            disabled={readOnly || busy}
                            onChange={(e) => toggle(p.code, e.target.checked)}
                          />
                          <span className="font-semibold text-ink">{p.label}</span>
                          <span className="font-mono text-[11px] font-medium text-ink-muted">{p.code}</span>
                          {p.is_sensitive && (
                            <StatusPill tone="warning" dot={false}>
                              <Lock className="size-3" aria-hidden="true" />
                              Sensitif · Tenant
                            </StatusPill>
                          )}
                        </label>
                        {err && <p className="mt-1 pl-6 text-xs font-medium text-destructive">{accessFieldMessage(err)}</p>}
                      </td>
                      <td className="px-4 py-2.5">
                        {p.has_data_scope && scope !== undefined ? (
                          <select
                            aria-label={`Cakupan data ${p.label}`}
                            className={`${inputClass} h-9 text-xs`}
                            value={scope}
                            disabled={readOnly || busy}
                            onChange={(e) => setScope(p.code, e.target.value as DataScope)}
                          >
                            <option value="ALL">Semua di cakupan</option>
                            <option value="OWN">Hanya miliknya</option>
                          </select>
                        ) : (
                          <span className="text-xs font-medium text-ink-muted">{scope ? 'Semua di cakupan' : '—'}</span>
                        )}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            ))}
          </table>
        </div>

        {error && (
          <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
            {error}
          </p>
        )}
        {!readOnly && (
          <div className="flex flex-wrap items-center gap-2 pt-1">
            <Button type="submit" disabled={busy}>
              {role ? 'Simpan' : 'Buat role'}
            </Button>
            {role && (
              <Button type="button" variant="dangerOutline" className="ml-auto" onClick={remove} disabled={busy}>
                <Trash2 aria-hidden="true" /> Hapus
              </Button>
            )}
          </div>
        )}
      </form>
    </section>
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

const deptSegments: { mode: DepartmentMode; short: string }[] = [
  { mode: 'ALL', short: 'Semua' },
  { mode: 'FIXED', short: 'Tertentu' },
  { mode: 'FOLLOW_EMPLOYEE', short: 'Ikuti Pegawai' },
]

function initialsOf(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  if (parts.length === 0) return '?'
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase()
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase()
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
  const companyName = (companyId: string | null) =>
    org.companies.find((c) => c.id === companyId)?.name ?? 'perusahaan tidak dikenal'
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

  const columns: Column<Assignment>[] = [
    {
      id: 'user',
      header: 'Pengguna',
      cell: (a) => {
        const display = a.user_name || a.user_email
        return (
          <div className="flex items-center gap-2.5">
            <span
              aria-hidden="true"
              className="flex size-8 shrink-0 items-center justify-center rounded-full bg-soft-surface text-xs font-bold text-ink-secondary"
            >
              {initialsOf(display)}
            </span>
            <div className="min-w-0">
              <p className="truncate font-semibold text-ink">{display}</p>
              {a.user_name && a.user_email && <p className="truncate text-[11px] text-ink-muted">{a.user_email}</p>}
            </div>
          </div>
        )
      },
    },
    {
      id: 'role',
      header: 'Role',
      cell: (a) => (
        <span className="inline-flex flex-wrap items-center gap-1.5 font-semibold text-ink">
          {a.role_name}
          {/* Tells a built-in role from a custom one with a lookalike name. */}
          {a.role_builtin_key && (
            <StatusPill tone="neutral" dot={false}>
              Bawaan
            </StatusPill>
          )}
        </span>
      ),
    },
    {
      id: 'scope',
      header: 'Scope Organisasi',
      cell: (a) => {
        if (a.scope_type === 'TENANT') {
          return (
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-semibold text-ink">Seluruh tenant</span>
              <StatusPill tone="info" dot={false}>
                TENANT
              </StatusPill>
            </div>
          )
        }
        if (a.scope_type === 'COMPANY') {
          return (
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-semibold text-ink">{companyName(a.scope_id)}</span>
              <StatusPill tone="info" dot={false}>
                PERUSAHAAN
              </StatusPill>
            </div>
          )
        }
        const name = siteName(a.company_id, a.scope_id)
        return (
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-semibold text-ink">
              {name}
              {a.include_descendants && <span className="sr-only"> beserta bawahan</span>}
            </span>
            <StatusPill
              tone={a.include_descendants ? 'info' : 'neutral'}
              dot={false}
              aria-hidden={a.include_descendants ? 'true' : undefined}
            >
              {a.include_descendants ? '+ BAWAHAN' : 'SITE INI SAJA'}
            </StatusPill>
          </div>
        )
      },
    },
    {
      id: 'department',
      header: 'Filter Departemen',
      cell: (a) => (
        <div className="flex flex-wrap items-center gap-2.5">
          <div
            aria-hidden="true"
            className="inline-flex rounded-[9px] bg-soft-surface p-0.5 text-[11px] font-semibold text-ink-secondary"
          >
            {deptSegments.map((s) => (
              <span
                key={s.mode}
                className={
                  a.department_mode === s.mode
                    ? 'rounded-[7px] bg-surface px-2 py-0.5 font-bold text-ink shadow-xs'
                    : 'px-2 py-0.5'
                }
              >
                {s.short}
              </span>
            ))}
          </div>
          <span className="text-xs font-medium text-ink-secondary">{deptLabel(a)}</span>
        </div>
      ),
    },
    {
      id: 'actions',
      header: 'Aksi',
      cell: (a) => (
        <div className="text-right">
          <Button
            size="sm"
            variant="ghost"
            aria-label={`Cabut ${a.role_name} dari ${a.user_name || a.user_email}`}
            disabled={removing !== null}
            onClick={() => void remove(a)}
          >
            <Trash2 aria-hidden="true" />
          </Button>
        </div>
      ),
    },
  ]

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
      <section className="rounded-[18px] border border-border bg-surface p-5 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <UserCheck className="size-4 text-primary" aria-hidden="true" />
            <h2 className="text-[15px] font-bold text-ink">Penugasan Role</h2>
            <span className="rounded-full bg-soft-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-ink-secondary">
              {assignments.length}
            </span>
          </div>
        </div>
        {error && (
          <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
            {error}
          </p>
        )}
        {assignments.length === 0 ? (
          <p className="text-[13px] text-ink-secondary">Belum ada penugasan.</p>
        ) : (
          <DataTable caption="Penugasan role" columns={columns} rows={assignments} rowKey={(a) => a.id} />
        )}
      </section>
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
      <p id={`${id}-${name}-err`} className="text-xs font-medium text-destructive">
        {accessFieldMessage(fields[name])}
      </p>
    ) : null
  const described = (name: string) => (fields[name] ? `${id}-${name}-err` : undefined)

  return (
    <section className="rounded-[18px] border border-border bg-surface p-5 space-y-4">
      <h2 className="text-[15px] font-bold text-ink">Tambah penugasan</h2>
      <form onSubmit={(e) => void submit(e)} className="grid gap-4 md:grid-cols-3">
        <div className="space-y-1.5">
          <label htmlFor={`${id}-user`} className="block text-[13px] font-semibold text-ink">
            Pengguna
          </label>
          <select
            id={`${id}-user`}
            className={inputClass}
            value={userId}
            aria-invalid={fields.user_id ? true : undefined}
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
        <div className="space-y-1.5">
          <label htmlFor={`${id}-role`} className="block text-[13px] font-semibold text-ink">
            Role
          </label>
          <select
            id={`${id}-role`}
            className={inputClass}
            value={roleId}
            aria-invalid={fields.role_id ? true : undefined}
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
            <p className="rounded-[10px] border border-tone-warning-border bg-tone-warning-bg px-2.5 py-1.5 text-xs font-medium text-tone-warning-fg">
              Role ini berisi hak sensitif: hanya untuk seluruh tenant, semua departemen.
            </p>
          )}
        </div>
        <div className="space-y-1.5">
          <label htmlFor={`${id}-scope`} className="block text-[13px] font-semibold text-ink">
            Cakupan
          </label>
          <select
            id={`${id}-scope`}
            className={inputClass}
            value={scopeType}
            aria-invalid={fields.scope_type ? true : undefined}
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
          <div className="space-y-1.5">
            <label htmlFor={`${id}-company`} className="block text-[13px] font-semibold text-ink">
              Perusahaan
            </label>
            <select
              id={`${id}-company`}
              className={inputClass}
              value={companyId}
              aria-invalid={scopeType === 'COMPANY' && fields.scope_id ? true : undefined}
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
          <div className="space-y-1.5">
            <label htmlFor={`${id}-site`} className="block text-[13px] font-semibold text-ink">
              Site
            </label>
            <select
              id={`${id}-site`}
              className={inputClass}
              value={siteId}
              aria-invalid={fields.scope_id ? true : undefined}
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
            <label className="mt-1 flex items-center gap-2 text-[13px] font-medium text-ink">
              <input
                type="checkbox"
                className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
                checked={withDescendants}
                onChange={(e) => setWithDescendants(e.target.checked)}
              />
              Beserta semua site bawahannya
            </label>
          </div>
        )}

        <div className="space-y-1.5">
          <label htmlFor={`${id}-dept-mode`} className="block text-[13px] font-semibold text-ink">
            Departemen
          </label>
          <select
            id={`${id}-dept-mode`}
            className={inputClass}
            value={deptMode}
            aria-invalid={fields.department_mode ? true : undefined}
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
          <div className="space-y-1.5">
            <label htmlFor={`${id}-dept`} className="block text-[13px] font-semibold text-ink">
              Pilih departemen
            </label>
            <select
              id={`${id}-dept`}
              className={inputClass}
              value={deptId}
              aria-invalid={fields.department_id ? true : undefined}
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
            <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
              {error}
            </p>
          )}
          <Button type="submit" disabled={busy}>
            <Plus aria-hidden="true" /> Tambah penugasan
          </Button>
        </div>
      </form>
    </section>
  )
}
