import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Building2, Pencil, Plus } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { LoadStatus } from '@/components/load'
import { buildTree, pathLabel, subtreeIds } from '@/components/tree/tree'
import { TreeSelect } from '@/components/tree/TreeSelect'
import { TreeView } from '@/components/tree/TreeView'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { RowActionsMenu } from '@/components/ui/dropdown-menu'
import { formatStatusLabel, statusBadgeVariant } from '@/components/ui/status'
import { TabButton, TabList, TabPanel, Tabs } from '@/components/ui/tabs'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT } from '@/i18n'

import { errorMessage, orgApi, type Company, type Department, type Site, type SiteInput } from './api'
import { Field, RecordForm } from './RecordForm'

const emptyInput = { code: '', name: '', is_active: true }
const parentOfSite = (s: Site) => s.parent_site_id

/** Master data → Organisasi: companies, the site tree, departments. */
export function OrganizationPage({ token }: { token: string }) {
  // The access token is renewed every few minutes. Calls read the latest
  // one through getToken, which never changes identity, so a renewal does
  // not refetch everything or reset open forms.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const { locale, t, l } = useT()
  const { toast } = useToast()
  const fetchCompanies = useCallback((signal: AbortSignal) => orgApi.listCompanies(getToken(), signal), [getToken])
  const [companies, reloadCompanies] = useLoad(fetchCompanies)
  // undefined: nothing picked yet, show the first company. null: none
  // (right after a delete, until the list reloads).
  const [selectedId, setSelectedId] = useState<string | null | undefined>(undefined)
  const [mode, setMode] = useState<'view' | 'new' | 'edit'>('view')
  const [newBusy, setNewBusy] = useState(false)
  const seqRef = useRef(0)

  const openNew = () => {
    seqRef.current += 1
    setMode('new')
  }
  const closeNew = () => {
    if (newBusy) return
    seqRef.current += 1
    setMode('view')
  }

  const list = companies.kind === 'ok' ? companies.data : []
  const company = selectedId === undefined ? (list[0] ?? null) : (list.find((c) => c.id === selectedId) ?? null)

  return (
    <div className="grid gap-5 lg:grid-cols-[18.5rem_1fr]">
      <Card className="self-start">
        <CardHeader className="border-b">
          <CardTitle>{t('master.company')}</CardTitle>
          <CardDescription>{l('Pilih entitas untuk mengelola site dan departemen.', 'Select an entity to manage its sites and departments.')}</CardDescription>
          <CardAction>
            <Button size="sm" variant="outline" onClick={openNew}>
              <Plus aria-hidden="true" /> {t('common.add')}
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent className="space-y-3">
          <LoadStatus state={companies} onRetry={reloadCompanies} />
          {companies.kind === 'ok' && list.length === 0 && (
            <p className="text-sm text-muted-foreground">{t('master.noCompanies')}</p>
          )}
          <nav aria-label={l('Daftar perusahaan', 'Company list')}>
            <ul className="space-y-1">
              {list.map((c) => (
                <li key={c.id}>
                  <button
                    type="button"
                    aria-current={company?.id === c.id ? 'true' : undefined}
                    className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-md border border-transparent px-2.5 py-2 text-left text-sm transition-colors hover:bg-muted aria-[current=true]:border-[var(--accent-border)] aria-[current=true]:bg-accent aria-[current=true]:font-semibold aria-[current=true]:text-[#153E70]"
                    onClick={() => {
                      seqRef.current += 1
                      setSelectedId(c.id)
                      setMode('view')
                    }}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <Building2 className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                      <span className="truncate">{c.name}</span>
                    </span>
                    {!c.is_active && (
                      <Badge variant={statusBadgeVariant('NONAKTIF')}>
                        {formatStatusLabel('NONAKTIF', locale)}
                      </Badge>
                    )}
                  </button>
                </li>
              ))}
            </ul>
          </nav>
        </CardContent>
      </Card>

      <Dialog open={mode === 'new'} onOpenChange={(open) => { if (!open) closeNew() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{l('Perusahaan baru', 'New company')}</DialogTitle>
            <DialogDescription>{l('Tambahkan entitas perusahaan baru ke struktur organisasi.', 'Add a new company entity to the organization structure.')}</DialogDescription>
          </DialogHeader>
          {mode === 'new' && (
            <RecordForm
              title={l('Perusahaan baru', 'New company')}
              hideTitle
              initial={emptyInput}
              submitLabel={t('common.save')}
              onCancel={closeNew}
              onSubmit={async (input) => {
                const seq = seqRef.current
                setNewBusy(true)
                try {
                  const created = await orgApi.createCompany(getToken(), input)
                  if (seqRef.current === seq) {
                    setSelectedId(created.id)
                    setMode('view')
                  }
                  reloadCompanies()
                  toast({ title: l('Perusahaan ditambahkan', 'Company added'), description: created.name, variant: 'success' })
                } catch (err) {
                  toast({ title: l('Gagal menambahkan perusahaan', 'Failed to add company'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setNewBusy(false)
                }
              }}
            />
          )}
        </DialogContent>
      </Dialog>

      {company && (
        <CompanyDetail
          key={company.id}
          getToken={getToken}
          company={company}
          editing={mode === 'edit'}
          onEdit={(on) => setMode(on ? 'edit' : 'view')}
          onChanged={reloadCompanies}
          onDeleted={() => {
            setSelectedId(list.find((c) => c.id !== company.id)?.id ?? null)
            setMode('view')
            reloadCompanies()
          }}
        />
      )}
    </div>
  )
}

function CompanyDetail({
  getToken,
  company,
  editing,
  onEdit,
  onChanged,
  onDeleted,
}: {
  getToken: () => string
  company: Company
  editing: boolean
  onEdit: (on: boolean) => void
  onChanged: () => void
  onDeleted: () => void
}) {
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const [tab, setTab] = useState<'sites' | 'departments'>('sites')
  const [busy, setBusy] = useState(false)
  const seqRef = useRef(0)
  const statusCode = company.is_active ? 'AKTIF' : 'NONAKTIF'

  const closeEdit = () => {
    if (busy) return
    seqRef.current += 1
    onEdit(false)
  }

  return (
    <Card>
      <CardHeader className="border-b">
        <div className="flex flex-wrap items-center gap-2">
          <CardTitle>{company.name}</CardTitle>
          <Badge variant={statusBadgeVariant(statusCode)} dot={company.is_active}>
            {formatStatusLabel(statusCode, locale)}
          </Badge>
        </div>
        <CardDescription>
          {t('master.code')} <span className="font-mono text-foreground">{company.code}</span>
        </CardDescription>
        <CardAction>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              seqRef.current += 1
              onEdit(true)
            }}
          >
            <Pencil className="size-3.5" aria-hidden="true" /> {l('Ubah perusahaan', 'Edit company')}
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="space-y-4">
        <Dialog open={editing} onOpenChange={(open) => { if (!open) closeEdit() }}>
          <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
            <DialogHeader>
              <DialogTitle>{l('Ubah perusahaan', 'Edit company')}</DialogTitle>
              <DialogDescription>
                {l(`Perbarui kode, nama, atau status untuk ${company.name}.`, `Update code, name, or status for ${company.name}.`)}
              </DialogDescription>
            </DialogHeader>
            {editing && (
              <RecordForm
                title={l('Ubah perusahaan', 'Edit company')}
                hideTitle
                initial={{ code: company.code, name: company.name, is_active: company.is_active }}
                submitLabel={t('common.save')}
                onCancel={closeEdit}
                onSubmit={async (input) => {
                  const seq = seqRef.current
                  setBusy(true)
                  try {
                    await orgApi.updateCompany(getToken(), company, input)
                    if (seqRef.current === seq) onEdit(false)
                    onChanged()
                    toast({
                      title: company.is_active && !input.is_active
                        ? l('Perusahaan dinonaktifkan', 'Company deactivated')
                        : l('Perusahaan diperbarui', 'Company updated'),
                      description: input.name,
                      variant: 'success',
                    })
                  } catch (err) {
                    toast({ title: l('Gagal memperbarui perusahaan', 'Failed to update company'), description: errorMessage(err, locale), variant: 'danger' })
                    throw err
                  } finally {
                    setBusy(false)
                  }
                }}
                deleteLabel={l('Hapus perusahaan', 'Delete company')}
                onDelete={async () => {
                  const seq = seqRef.current
                  setBusy(true)
                  try {
                    await orgApi.deleteCompany(getToken(), company)
                    if (seqRef.current === seq) onDeleted()
                    toast({ title: l('Perusahaan dihapus', 'Company deleted'), description: company.name, variant: 'success' })
                  } catch (err) {
                    toast({ title: l('Gagal menghapus perusahaan', 'Failed to delete company'), description: errorMessage(err, locale), variant: 'danger' })
                    throw err
                  } finally {
                    setBusy(false)
                  }
                }}
              />
            )}
          </DialogContent>
        </Dialog>

        <Tabs value={tab} onValueChange={(v) => setTab(v as 'sites' | 'departments')}>
          <TabList aria-label={l('Data organisasi', 'Organization data')}>
            <TabButton value="sites">{t('master.site')}</TabButton>
            <TabButton value="departments">{t('master.department')}</TabButton>
          </TabList>
          <TabPanel value="sites">
            <SitesPanel getToken={getToken} company={company} />
          </TabPanel>
          <TabPanel value="departments">
            <DepartmentsPanel getToken={getToken} company={company} />
          </TabPanel>
        </Tabs>
      </CardContent>
    </Card>
  )
}

function SitesPanel({ getToken, company }: { getToken: () => string; company: Company }) {
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const fetchSites = useCallback((signal: AbortSignal) => orgApi.listSites(getToken(), company.id, signal), [getToken, company.id])
  const [sites, reload] = useLoad(fetchSites)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [modal, setModal] = useState<'new' | 'edit' | null>(null)
  const [busy, setBusy] = useState(false)
  const seqRef = useRef(0)

  const openModal = (next: 'new' | 'edit') => {
    seqRef.current += 1
    setModal(next)
  }
  const closeModal = () => {
    if (busy) return
    seqRef.current += 1
    setModal(null)
  }

  const list = useMemo(() => (sites.kind === 'ok' ? sites.data : []), [sites])
  const roots = useMemo(() => buildTree(list, parentOfSite), [list])
  const selected = list.find((s) => s.id === selectedId) ?? null
  const createTitle = selected
    ? l(`Site baru di bawah ${selected.name}`, `New site under ${selected.name}`)
    : l('Site baru', 'New site')

  return (
    <div className="space-y-4">
      <section aria-label={l('Pohon site', 'Site tree')} className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-foreground">{l('Pohon site', 'Site tree')}</h3>
          <div className="flex flex-wrap items-center gap-2">
            {selected && (
              <Button size="sm" variant="outline" onClick={() => openModal('edit')}>
                <Pencil className="size-3.5" aria-hidden="true" /> {l('Ubah site', 'Edit site')}
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={() => openModal('new')}>
              <Plus aria-hidden="true" /> {l('Tambah site', 'Add site')}
            </Button>
          </div>
        </div>
        <LoadStatus state={sites} onRetry={reload} />
        {sites.kind === 'ok' && list.length === 0 && (
          <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
            {l('Belum ada site. Tambahkan kantor pusat lebih dulu.', 'No sites yet. Add the head office first.')}
          </p>
        )}
        {selected && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted/30 px-3.5 py-2.5 text-sm">
            <div className="min-w-0 space-y-0.5">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium text-foreground">{selected.name}</span>
                <span className="font-mono text-xs text-muted-foreground">{selected.code}</span>
                <Badge
                  variant={statusBadgeVariant(selected.is_active ? 'AKTIF' : 'NONAKTIF')}
                  dot={selected.is_active}
                >
                  {formatStatusLabel(selected.is_active ? 'AKTIF' : 'NONAKTIF', locale)}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                {selected.parent_site_id
                  ? `${t('master.parent')}: ${pathLabel(list, parentOfSite, selected.parent_site_id)}`
                  : l('Site utama (tanpa induk)', 'Root site (no parent)')}
              </p>
            </div>
          </div>
        )}
        {roots.length > 0 && (
          <div className="rounded-lg border border-border bg-background p-2">
            <TreeView
              roots={roots}
              selectedId={selectedId}
              label={l(`Site ${company.name}`, `Sites of ${company.name}`)}
              onSelect={(id) => {
                seqRef.current += 1
                setSelectedId(id)
              }}
            />
          </div>
        )}
      </section>

      <Dialog open={modal !== null} onOpenChange={(open) => { if (!open) closeModal() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{modal === 'new' ? createTitle : l('Ubah site', 'Edit site')}</DialogTitle>
            <DialogDescription>
              {modal === 'new'
                ? selected
                  ? l(`Tambahkan site anak di bawah ${selected.name}.`, `Add a child site under ${selected.name}.`)
                  : l(`Tambahkan site baru pada ${company.name}.`, `Add a new site under ${company.name}.`)
                : selected
                  ? l(`Perbarui detail atau site induk untuk ${selected.name}.`, `Update details or parent site for ${selected.name}.`)
                  : l('Perbarui detail site.', 'Update site details.')}
            </DialogDescription>
          </DialogHeader>
          {modal === 'new' ? (
            <SiteForm
              key={`new-${selectedId ?? ''}`}
              title={createTitle}
              hideTitle
              sites={list}
              initial={{ ...emptyInput, parent_site_id: selected?.id ?? null }}
              onCancel={closeModal}
              onSubmit={async (input) => {
                const seq = seqRef.current
                setBusy(true)
                try {
                  const created = await orgApi.createSite(getToken(), company.id, input)
                  if (seqRef.current === seq) {
                    setModal(null)
                    setSelectedId(created.id)
                  }
                  reload()
                  toast({ title: l('Site ditambahkan', 'Site added'), description: created.name, variant: 'success' })
                } catch (err) {
                  toast({ title: l('Gagal menambahkan site', 'Failed to add site'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setBusy(false)
                }
              }}
            />
          ) : modal === 'edit' && selected ? (
            <SiteForm
              key={`${selected.id}-${selected.version}`}
              title={l('Ubah site', 'Edit site')}
              hideTitle
              sites={list}
              editing={selected}
              initial={{
                code: selected.code,
                name: selected.name,
                is_active: selected.is_active,
                parent_site_id: selected.parent_site_id,
              }}
              onCancel={closeModal}
              onSubmit={async (input) => {
                const seq = seqRef.current
                setBusy(true)
                try {
                  await orgApi.updateSite(getToken(), selected, input)
                  if (seqRef.current === seq) setModal(null)
                  reload()
                  toast({
                    title: selected.is_active && !input.is_active
                      ? l('Site dinonaktifkan', 'Site deactivated')
                      : l('Site diperbarui', 'Site updated'),
                    description: input.name,
                    variant: 'success',
                  })
                } catch (err) {
                  toast({ title: l('Gagal memperbarui site', 'Failed to update site'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setBusy(false)
                }
              }}
              onDelete={async () => {
                const seq = seqRef.current
                setBusy(true)
                try {
                  await orgApi.deleteSite(getToken(), selected)
                  if (seqRef.current === seq) {
                    setModal(null)
                    setSelectedId(null)
                  }
                  reload()
                  toast({ title: l('Site dihapus', 'Site deleted'), description: selected.name, variant: 'success' })
                } catch (err) {
                  toast({ title: l('Gagal menghapus site', 'Failed to delete site'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setBusy(false)
                }
              }}
            />
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  )
}

function SiteForm({
  title,
  hideTitle = false,
  sites,
  editing,
  initial,
  onSubmit,
  onCancel,
  onDelete,
}: {
  title: string
  hideTitle?: boolean
  sites: Site[]
  editing?: Site
  initial: SiteInput
  onSubmit: (input: SiteInput) => Promise<void>
  onCancel?: () => void
  onDelete?: () => Promise<void>
}) {
  const { t, l } = useT()
  // A site cannot move under itself or its own descendants; the server
  // refuses that too, this only keeps them out of the list.
  const blocked = useMemo(
    () => (editing ? subtreeIds(sites, parentOfSite, editing.id) : new Set<string>()),
    [sites, editing],
  )

  return (
    <RecordForm<SiteInput>
      title={title}
      hideTitle={hideTitle}
      initial={initial}
      submitLabel={t('common.save')}
      onSubmit={onSubmit}
      onCancel={onCancel}
      onDelete={onDelete}
      deleteLabel={l('Hapus site', 'Delete site')}
      extra={(value, set, errors) => (
        <Field
          label={t('master.parent')}
          required={false}
          error={errors.parent_site_id}
          hint={value.parent_site_id ? pathLabel(sites, parentOfSite, value.parent_site_id) : l('Site utama (tanpa induk)', 'Root site (no parent)')}
        >
          {(p) => (
            <TreeSelect
              {...p}
              items={sites}
              parentOf={parentOfSite}
              value={value.parent_site_id}
              onChange={(parent_site_id) => set({ ...value, parent_site_id })}
              emptyLabel={l('— Tanpa induk (site utama) —', '— No parent (root site) —')}
              exclude={blocked}
            />
          )}
        </Field>
      )}
    />
  )
}

function DepartmentsPanel({ getToken, company }: { getToken: () => string; company: Company }) {
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const fetchDepartments = useCallback(
    (signal: AbortSignal) => orgApi.listDepartments(getToken(), company.id, signal),
    [getToken, company.id],
  )
  const [departments, reload] = useLoad(fetchDepartments)
  const [editing, setEditing] = useState<Department | 'new' | null>(null)
  const [busy, setBusy] = useState(false)
  const seqRef = useRef(0)
  const list = departments.kind === 'ok' ? departments.data : []

  const openEditing = (next: Department | 'new') => {
    seqRef.current += 1
    setEditing(next)
  }
  const closeEditing = () => {
    if (busy) return
    seqRef.current += 1
    setEditing(null)
  }

  const columns: Column<Department>[] = [
    {
      id: 'code',
      header: t('master.code'),
      cell: (d) => <span className="font-mono text-xs font-medium text-muted-foreground">{d.code}</span>,
    },
    {
      id: 'name',
      header: t('master.name'),
      cell: (d) => d.name,
    },
    {
      id: 'status',
      header: t('master.status'),
      cell: (d) => {
        const code = d.is_active ? 'AKTIF' : 'NONAKTIF'
        return (
          <Badge variant={statusBadgeVariant(code)} dot={d.is_active}>
            {formatStatusLabel(code, locale)}
          </Badge>
        )
      },
    },
    {
      id: 'actions',
      header: '',
      align: 'right',
      cell: (d) => (
        <RowActionsMenu
          ariaLabel={t('master.rowActions', { name: d.name })}
          items={[
            {
              id: 'edit',
              label: t('common.edit'),
              icon: <Pencil className="size-3.5" aria-hidden="true" />,
              onSelect: () => openEditing(d),
            },
          ]}
        />
      ),
    },
  ]

  return (
    <div className="space-y-3">
      <section aria-label={l('Daftar departemen', 'Department list')} className="space-y-3">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-foreground">{t('master.department')}</h3>
          <Button size="sm" variant="outline" onClick={() => openEditing('new')}>
            <Plus aria-hidden="true" /> {l('Tambah departemen', 'Add department')}
          </Button>
        </div>
        <LoadStatus state={departments} onRetry={reload} />
        {departments.kind === 'ok' && list.length === 0 && (
          <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
            {l('Belum ada departemen.', 'No departments yet.')}
          </p>
        )}
        {list.length > 0 && (
          <DataTable
            caption={l(`Daftar departemen ${company.name}`, `Departments of ${company.name}`)}
            columns={columns}
            rows={list}
            rowKey={(d) => d.id}
            loading={departments.kind === 'loading'}
          />
        )}
      </section>

      <Dialog open={editing !== null} onOpenChange={(open) => { if (!open) closeEditing() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{editing === 'new' ? l('Departemen baru', 'New department') : l('Ubah departemen', 'Edit department')}</DialogTitle>
            <DialogDescription>
              {editing === 'new'
                ? l(`Tambahkan departemen baru pada ${company.name}.`, `Add a new department under ${company.name}.`)
                : editing
                  ? l(`Perbarui kode, nama, atau status untuk ${editing.name}.`, `Update code, name, or status for ${editing.name}.`)
                  : l('Perbarui detail departemen.', 'Update department details.')}
            </DialogDescription>
          </DialogHeader>
          {editing === 'new' ? (
            <RecordForm
              title={l('Departemen baru', 'New department')}
              hideTitle
              initial={emptyInput}
              submitLabel={t('common.save')}
              onCancel={closeEditing}
              onSubmit={async (input) => {
                const seq = seqRef.current
                setBusy(true)
                try {
                  await orgApi.createDepartment(getToken(), company.id, input)
                  if (seqRef.current === seq) setEditing(null)
                  reload()
                  toast({ title: l('Departemen ditambahkan', 'Department added'), description: input.name, variant: 'success' })
                } catch (err) {
                  toast({ title: l('Gagal menambahkan departemen', 'Failed to add department'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setBusy(false)
                }
              }}
            />
          ) : editing ? (
            <RecordForm
              key={`${editing.id}-${editing.version}`}
              title={l('Ubah departemen', 'Edit department')}
              hideTitle
              initial={{ code: editing.code, name: editing.name, is_active: editing.is_active }}
              submitLabel={t('common.save')}
              onCancel={closeEditing}
              onSubmit={async (input) => {
                const seq = seqRef.current
                setBusy(true)
                try {
                  await orgApi.updateDepartment(getToken(), editing, input)
                  if (seqRef.current === seq) setEditing(null)
                  reload()
                  toast({
                    title: editing.is_active && !input.is_active
                      ? l('Departemen dinonaktifkan', 'Department deactivated')
                      : l('Departemen diperbarui', 'Department updated'),
                    description: input.name,
                    variant: 'success',
                  })
                } catch (err) {
                  toast({ title: l('Gagal memperbarui departemen', 'Failed to update department'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setBusy(false)
                }
              }}
              deleteLabel={l('Hapus departemen', 'Delete department')}
              onDelete={async () => {
                const seq = seqRef.current
                setBusy(true)
                try {
                  await orgApi.deleteDepartment(getToken(), editing)
                  if (seqRef.current === seq) setEditing(null)
                  reload()
                  toast({ title: l('Departemen dihapus', 'Department deleted'), description: editing.name, variant: 'success' })
                } catch (err) {
                  toast({ title: l('Gagal menghapus departemen', 'Failed to delete department'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setBusy(false)
                }
              }}
            />
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  )
}
