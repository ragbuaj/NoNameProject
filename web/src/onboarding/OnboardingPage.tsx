import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import { AlertTriangle, Building2, CheckCircle2, MailPlus, RefreshCw, Settings2, ShieldAlert, UserPlus, XCircle } from 'lucide-react'

import { accessApi, type DepartmentMode, type Role, type ScopeType } from '@/access/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Stepper, type StepperStep } from '@/components/ui/stepper'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { ApiError, orgApi, type Company, type Department, type Site } from '@/org/api'

import {
  onboardingApi,
  onboardingErrorMessage,
  onboardingFieldMessage,
  type Invitation,
  type InvitationStatus,
  type OnboardingStatus,
} from './api'

const CODE_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$/
const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

function previewAssetCode(pattern: string, width: number, siteCode: string): string {
  const safeSite = siteCode.trim() || 'HQ'
  const num = '1'.padStart(Math.max(1, Math.min(10, width || 4)), '0')
  return pattern.replaceAll('{SITE}', safeSite).replaceAll('{KATEGORI}', 'IT').replace('{NO}', num)
}

function invitationBadgeVariant(status: InvitationStatus): 'warning' | 'success' | 'danger' | 'neutral' {
  switch (status) {
    case 'pending':
      return 'warning'
    case 'accepted':
      return 'success'
    case 'revoked':
      return 'danger'
    default:
      return 'neutral'
  }
}

export function OnboardingPage({ token }: { token: string }) {
  const { l, locale, formatDate } = useT()
  const { toast } = useToast()

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [status, setStatus] = useState<OnboardingStatus | null>(null)
  const [invitations, setInvitations] = useState<Invitation[]>([])
  const [roles, setRoles] = useState<Role[]>([])
  const [companies, setCompanies] = useState<Company[]>([])
  const [sites, setSites] = useState<Site[]>([])
  const [departments, setDepartments] = useState<Department[]>([])
  const [step, setStep] = useState(0)

  // Step 1 form state (Company + Root Site + optional Department)
  const [companyCode, setCompanyCode] = useState('')
  const [companyName, setCompanyName] = useState('')
  const [siteCode, setSiteCode] = useState('HQ')
  const [siteName, setSiteName] = useState('')
  const [deptCode, setDeptCode] = useState('')
  const [deptName, setDeptName] = useState('')
  const [step1Errors, setStep1Errors] = useState<Record<string, string>>({})

  // Step 2 form state (Asset Code Format)
  const [formatPattern, setFormatPattern] = useState('{SITE}-{KATEGORI}-{NO}')
  const [noWidth, setNoWidth] = useState('4')
  const [step2Errors, setStep2Errors] = useState<Record<string, string>>({})
  const [submittingSetup, setSubmittingSetup] = useState(false)

  // Step 3 state (User Invitations)
  const [inviteOpen, setInviteOpen] = useState(false)
  const [invEmail, setInvEmail] = useState('')
  const [invName, setInvName] = useState('')
  const [invRoleId, setInvRoleId] = useState('')
  const [invScopeType, setInvScopeType] = useState<ScopeType>('TENANT')
  const [invCompanyId, setInvCompanyId] = useState('')
  const [invSiteId, setInvSiteId] = useState('')
  const [invIncludeDesc, setInvIncludeDesc] = useState(false)
  const [invDeptMode, setInvDeptMode] = useState<DepartmentMode>('ALL')
  const [invDeptId, setInvDeptId] = useState('')
  const [inviteErrors, setInviteErrors] = useState<Record<string, string>>({})
  const [submittingInvite, setSubmittingInvite] = useState(false)
  const [revokeTarget, setRevokeTarget] = useState<Invitation | null>(null)
  const [revoking, setRevoking] = useState(false)

  const idPrefix = useId()
  const step1FormRef = useRef<HTMLFormElement>(null)
  const step2FormRef = useRef<HTMLFormElement>(null)
  const inviteFormRef = useRef<HTMLFormElement>(null)

  const [reloadTick, setReloadTick] = useState(0)

  const fetchAll = useCallback(
    async (signal?: AbortSignal) => {
      const t = getToken()
      const [st, invs, roleList, compList] = await Promise.all([
        onboardingApi.getStatus(t, signal),
        onboardingApi.listInvitations(t, signal).catch(() => [] as Invitation[]),
        accessApi.listRoles(t, signal).catch(() => [] as Role[]),
        orgApi.listCompanies(t, signal).catch(() => [] as Company[]),
      ])
      return { st, invs, roleList, compList }
    },
    [getToken],
  )

  useEffect(() => {
    const ctrl = new AbortController()
    fetchAll(ctrl.signal)
      .then(({ st, invs, roleList, compList }) => {
        setStatus(st)
        setInvitations(invs)
        setRoles(roleList)
        setCompanies(compList)
        setFormatPattern(st.asset_code_format.format)
        setNoWidth(String(st.asset_code_format.no_width))
        if (st.completed) {
          setStep(2)
        }
        setLoadError(null)
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setLoadError(onboardingErrorMessage(err, locale))
        setLoading(false)
      })
    return () => ctrl.abort()
  }, [fetchAll, locale, reloadTick])

  const triggerReload = useCallback(() => {
    setLoading(true)
    setLoadError(null)
    setReloadTick((n) => n + 1)
  }, [])

  // Load sites and departments whenever the selected company in the invite dialog changes.
  useEffect(() => {
    if (!invCompanyId) return
    const ctrl = new AbortController()
    const t = getToken()
    Promise.all([
      orgApi.listSites(t, invCompanyId, ctrl.signal).catch(() => [] as Site[]),
      orgApi.listDepartments(t, invCompanyId, ctrl.signal).catch(() => [] as Department[]),
    ]).then(([s, d]) => {
      setSites(s)
      setDepartments(d)
    })
    return () => ctrl.abort()
  }, [getToken, invCompanyId])

  const steps: readonly StepperStep[] = useMemo(
    () => [
      {
        id: 'org',
        label: l('Perusahaan & Site', 'Company & Site'),
        description: l('Struktur awal tenant', 'Initial tenant structure'),
      },
      {
        id: 'config',
        label: l('Format Kode & Kondisi', 'Code Format & Conditions'),
        description: l('Katalog konfigurasi default', 'Default configuration catalog'),
      },
      {
        id: 'invite',
        label: l('Undang Pengguna', 'Invite Users'),
        description: l('Akun Keycloak & role awal', 'Keycloak account & initial role'),
      },
    ],
    [l],
  )

  const focusFirstInvalid = (form: HTMLFormElement | null, keys: string[]) => {
    if (!form || keys.length === 0) return
    const first = form.querySelector<HTMLElement>(`[name="${keys[0]}"]`)
    first?.focus()
  }

  const validateStep1 = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    if (!companyCode.trim()) errs.company_code = onboardingFieldMessage('required', locale)
    else if (!CODE_PATTERN.test(companyCode.trim())) errs.company_code = onboardingFieldMessage('invalid_format', locale)
    if (!companyName.trim()) errs.company_name = onboardingFieldMessage('required', locale)

    if (!siteCode.trim()) errs.site_code = onboardingFieldMessage('required', locale)
    else if (!CODE_PATTERN.test(siteCode.trim())) errs.site_code = onboardingFieldMessage('invalid_format', locale)
    if (!siteName.trim()) errs.site_name = onboardingFieldMessage('required', locale)

    const hasDept = Boolean(deptCode.trim() || deptName.trim())
    if (hasDept) {
      if (!deptCode.trim()) errs.department_code = onboardingFieldMessage('required', locale)
      else if (!CODE_PATTERN.test(deptCode.trim())) errs.department_code = onboardingFieldMessage('invalid_format', locale)
      if (!deptName.trim()) errs.department_name = onboardingFieldMessage('required', locale)
    }
    return errs
  }

  const handleStep1Next = (e: FormEvent) => {
    e.preventDefault()
    const errs = validateStep1()
    setStep1Errors(errs)
    if (Object.keys(errs).length > 0) {
      focusFirstInvalid(step1FormRef.current, Object.keys(errs))
      return
    }
    setStep(1)
  }

  const validateStep2 = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    const pat = formatPattern.trim()
    if (!pat) errs.asset_code_format = onboardingFieldMessage('required', locale)
    else if (!pat.includes('{NO}')) errs.asset_code_format = onboardingFieldMessage('number_required', locale)
    const widthNum = Number(noWidth)
    if (!Number.isInteger(widthNum) || widthNum < 1 || widthNum > 10) {
      errs.asset_code_no_width = onboardingFieldMessage('out_of_range', locale)
    }
    return errs
  }

  const handleSetupSubmit = async (e: FormEvent) => {
    e.preventDefault()
    const s1 = validateStep1()
    if (Object.keys(s1).length > 0) {
      setStep1Errors(s1)
      setStep(0)
      return
    }
    const s2 = validateStep2()
    setStep2Errors(s2)
    if (Object.keys(s2).length > 0) {
      focusFirstInvalid(step2FormRef.current, Object.keys(s2))
      return
    }

    setSubmittingSetup(true)
    try {
      await onboardingApi.completeSetup(getToken(), {
        company_code: companyCode.trim(),
        company_name: companyName.trim(),
        site_code: siteCode.trim(),
        site_name: siteName.trim(),
        department_code: deptCode.trim() || undefined,
        department_name: deptName.trim() || undefined,
        asset_code_format: {
          format: formatPattern.trim(),
          no_width: Number(noWidth),
        },
      })
      toast({
        variant: 'success',
        title: l('Onboarding tenant berhasil', 'Tenant onboarding completed'),
        description: l(
          'Perusahaan, site pertama, dan katalog default berhasil dibuat dalam satu transaksi.',
          'Company, first site, and default catalog were created atomically.',
        ),
      })
      triggerReload()
      setStep(2)
    } catch (err) {
      if (err instanceof ApiError && err.fields) {
        const mapped: Record<string, string> = {}
        for (const [k, v] of Object.entries(err.fields)) {
          if (v) mapped[k] = onboardingFieldMessage(v, locale)
        }
        setStep2Errors(mapped)
        if (mapped.company_code || mapped.company_name || mapped.site_code || mapped.site_name) {
          setStep1Errors(mapped)
          setStep(0)
        }
      }
      toast({
        variant: 'danger',
        title: l('Gagal menyimpan onboarding', 'Failed to save onboarding'),
        description: onboardingErrorMessage(err, locale),
      })
    } finally {
      setSubmittingSetup(false)
    }
  }

  const resetInviteForm = () => {
    setInvEmail('')
    setInvName('')
    setInvRoleId(roles[0]?.id ?? '')
    setInvScopeType('TENANT')
    setInvCompanyId(companies[0]?.id ?? '')
    if (!companies[0]?.id) {
      setSites([])
      setDepartments([])
    }
    setInvSiteId('')
    setInvIncludeDesc(false)
    setInvDeptMode('ALL')
    setInvDeptId('')
    setInviteErrors({})
  }

  const openInviteDialog = () => {
    resetInviteForm()
    setInviteOpen(true)
  }

  const handleInviteSubmit = async (e: FormEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    if (!invEmail.trim()) errs.email = onboardingFieldMessage('required', locale)
    else if (!EMAIL_PATTERN.test(invEmail.trim())) errs.email = onboardingFieldMessage('invalid_email', locale)
    if (!invRoleId) errs.role_id = onboardingFieldMessage('required', locale)
    if (invScopeType === 'COMPANY' && !invCompanyId) errs.scope_id = onboardingFieldMessage('required', locale)
    if (invScopeType === 'SITE' && !invSiteId) errs.scope_id = onboardingFieldMessage('required', locale)
    if (invDeptMode === 'FIXED' && !invDeptId) errs.department_id = onboardingFieldMessage('required', locale)

    setInviteErrors(errs)
    if (Object.keys(errs).length > 0) {
      focusFirstInvalid(inviteFormRef.current, Object.keys(errs))
      return
    }

    setSubmittingInvite(true)
    try {
      const scopeId = invScopeType === 'COMPANY' ? invCompanyId : invScopeType === 'SITE' ? invSiteId : null
      const created = await onboardingApi.inviteUser(getToken(), {
        email: invEmail.trim(),
        display_name: invName.trim(),
        role_id: invRoleId,
        scope_type: invScopeType,
        scope_id: scopeId,
        include_descendants: invScopeType === 'SITE' ? invIncludeDesc : false,
        department_mode: invScopeType === 'TENANT' ? 'ALL' : invDeptMode,
        department_id: invScopeType !== 'TENANT' && invDeptMode === 'FIXED' ? invDeptId : null,
      })
      setInvitations((prev) => [created, ...prev])
      setInviteOpen(false)
      toast({
        variant: 'success',
        title: l('Undangan terkirim', 'Invitation sent'),
        description: l(
          `Akun Keycloak untuk ${created.email} dibuat dengan role ${created.role_name}.`,
          `Keycloak account for ${created.email} created with role ${created.role_name}.`,
        ),
      })
    } catch (err) {
      if (err instanceof ApiError && err.fields) {
        const mapped: Record<string, string> = {}
        for (const [k, v] of Object.entries(err.fields)) {
          if (v) mapped[k] = onboardingFieldMessage(v, locale)
        }
        setInviteErrors(mapped)
      }
      toast({
        variant: 'danger',
        title: l('Gagal mengundang pengguna', 'Failed to invite user'),
        description: onboardingErrorMessage(err, locale),
      })
    } finally {
      setSubmittingInvite(false)
    }
  }

  const handleConfirmRevoke = async () => {
    if (!revokeTarget) return
    setRevoking(true)
    try {
      const updated = await onboardingApi.revokeInvitation(getToken(), revokeTarget.id)
      setInvitations((prev) => prev.map((item) => (item.id === updated.id ? updated : item)))
      setRevokeTarget(null)
      toast({
        variant: 'success',
        title: l('Undangan dicabut', 'Invitation revoked'),
        description: l(
          `Undangan untuk ${updated.email} telah dicabut.`,
          `Invitation for ${updated.email} has been revoked.`,
        ),
      })
    } catch (err) {
      toast({
        variant: 'danger',
        title: l('Gagal mencabut undangan', 'Failed to revoke invitation'),
        description: onboardingErrorMessage(err, locale),
      })
    } finally {
      setRevoking(false)
    }
  }

  if (loading) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {l('Memuat status onboarding…', 'Loading onboarding status…')}
      </p>
    )
  }

  if (loadError || !status) {
    return (
      <Card>
        <CardContent className="space-y-3 py-5">
          <p role="alert" className="text-sm text-destructive">
            {loadError ?? l('Status onboarding tidak tersedia.', 'Onboarding status unavailable.')}
          </p>
          <Button size="sm" variant="outline" onClick={triggerReload}>
            <RefreshCw className="size-4" aria-hidden="true" />
            {l('Coba lagi', 'Retry')}
          </Button>
        </CardContent>
      </Card>
    )
  }

  const invitationStatusLabel = (st: InvitationStatus) => {
    switch (st) {
      case 'pending':
        return l('Menunggu', 'Pending')
      case 'accepted':
        return l('Diterima', 'Accepted')
      case 'revoked':
        return l('Dicabut', 'Revoked')
      case 'expired':
        return l('Kedaluwarsa', 'Expired')
    }
  }

  return (
    <div className="space-y-5">
      <Card>
        <CardHeader className="border-b border-[var(--border-subtle)] pb-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle>{status.tenant_name}</CardTitle>
              <CardDescription>
                {l('Slug tenant', 'Tenant slug')}: <code className="font-mono text-xs">{status.tenant_slug}</code> ·{' '}
                {status.company_count} {l('perusahaan', 'companies')} · {status.site_count} site · {status.user_count}{' '}
                {l('pengguna aktif', 'active users')}
              </CardDescription>
            </div>
            <Badge variant={status.completed ? 'success' : 'warning'} dot>
              {status.completed ? l('Fondasi siap', 'Foundation ready') : l('Perlu setup awal', 'Initial setup needed')}
            </Badge>
          </div>
        </CardHeader>
        <CardContent className="pt-4">
          <Stepper steps={steps} currentStep={step} onStepChange={setStep} />
        </CardContent>
      </Card>

      {step === 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Building2 className="size-4 text-primary" aria-hidden="true" />
              {l('Langkah 1: Perusahaan & Site Pertama', 'Step 1: First Company & Site')}
            </CardTitle>
            <CardDescription>
              {l(
                'Buat entitas perusahaan dan kantor/site akar pertama. Semua data akan disimpan secara atomik pada langkah berikutnya.',
                'Create your first legal entity and root office/site. All records will be committed atomically in the next step.',
              )}
            </CardDescription>
          </CardHeader>
          <CardContent>
            <form ref={step1FormRef} noValidate onSubmit={handleStep1Next} className="space-y-5">
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-comp-code`}>
                    {l('Kode Perusahaan', 'Company Code')}
                    <FieldRequirement required />
                  </Label>
                  <Input
                    id={`${idPrefix}-comp-code`}
                    name="company_code"
                    value={companyCode}
                    onChange={(e) => {
                      setCompanyCode(e.target.value)
                      setStep1Errors((p) => ({ ...p, company_code: '' }))
                    }}
                    placeholder="PTMJ"
                    aria-invalid={Boolean(step1Errors.company_code)}
                  />
                  {step1Errors.company_code && (
                    <p role="alert" className="text-xs text-destructive">
                      {step1Errors.company_code}
                    </p>
                  )}
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-comp-name`}>
                    {l('Nama Perusahaan', 'Company Name')}
                    <FieldRequirement required />
                  </Label>
                  <Input
                    id={`${idPrefix}-comp-name`}
                    name="company_name"
                    value={companyName}
                    onChange={(e) => {
                      setCompanyName(e.target.value)
                      setStep1Errors((p) => ({ ...p, company_name: '' }))
                    }}
                    placeholder={l('PT Maju Jaya', 'Acme Corp')}
                    aria-invalid={Boolean(step1Errors.company_name)}
                  />
                  {step1Errors.company_name && (
                    <p role="alert" className="text-xs text-destructive">
                      {step1Errors.company_name}
                    </p>
                  )}
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-site-code`}>
                    {l('Kode Site Pertama', 'First Site Code')}
                    <FieldRequirement required />
                  </Label>
                  <Input
                    id={`${idPrefix}-site-code`}
                    name="site_code"
                    value={siteCode}
                    onChange={(e) => {
                      setSiteCode(e.target.value)
                      setStep1Errors((p) => ({ ...p, site_code: '' }))
                    }}
                    placeholder="HQ"
                    aria-invalid={Boolean(step1Errors.site_code)}
                  />
                  {step1Errors.site_code && (
                    <p role="alert" className="text-xs text-destructive">
                      {step1Errors.site_code}
                    </p>
                  )}
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-site-name`}>
                    {l('Nama Site Pertama', 'First Site Name')}
                    <FieldRequirement required />
                  </Label>
                  <Input
                    id={`${idPrefix}-site-name`}
                    name="site_name"
                    value={siteName}
                    onChange={(e) => {
                      setSiteName(e.target.value)
                      setStep1Errors((p) => ({ ...p, site_name: '' }))
                    }}
                    placeholder={l('Kantor Pusat Jakarta', 'Headquarters')}
                    aria-invalid={Boolean(step1Errors.site_name)}
                  />
                  {step1Errors.site_name && (
                    <p role="alert" className="text-xs text-destructive">
                      {step1Errors.site_name}
                    </p>
                  )}
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-dept-code`}>
                    {l('Kode Departemen Awal', 'Initial Department Code')}
                    <FieldRequirement />
                  </Label>
                  <Input
                    id={`${idPrefix}-dept-code`}
                    name="department_code"
                    value={deptCode}
                    onChange={(e) => {
                      setDeptCode(e.target.value)
                      setStep1Errors((p) => ({ ...p, department_code: '' }))
                    }}
                    placeholder="OPS"
                    aria-invalid={Boolean(step1Errors.department_code)}
                  />
                  {step1Errors.department_code && (
                    <p role="alert" className="text-xs text-destructive">
                      {step1Errors.department_code}
                    </p>
                  )}
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-dept-name`}>
                    {l('Nama Departemen Awal', 'Initial Department Name')}
                    <FieldRequirement />
                  </Label>
                  <Input
                    id={`${idPrefix}-dept-name`}
                    name="department_name"
                    value={deptName}
                    onChange={(e) => {
                      setDeptName(e.target.value)
                      setStep1Errors((p) => ({ ...p, department_name: '' }))
                    }}
                    placeholder={l('Operasional & Teknik', 'Operations & Engineering')}
                    aria-invalid={Boolean(step1Errors.department_name)}
                  />
                  {step1Errors.department_name && (
                    <p role="alert" className="text-xs text-destructive">
                      {step1Errors.department_name}
                    </p>
                  )}
                </div>
              </div>

              <div className="flex justify-end gap-2">
                <Button type="submit">{l('Lanjut ke Format Kode', 'Continue to Code Format')}</Button>
              </div>
            </form>
          </CardContent>
        </Card>
      )}

      {step === 1 && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Settings2 className="size-4 text-primary" aria-hidden="true" />
              {l('Langkah 2: Format Kode Aset & Katalog Default', 'Step 2: Asset Code Format & Default Catalog')}
            </CardTitle>
            <CardDescription>
              {l(
                'Tentukan format penomoran aset. Role bawaan (7 role), kondisi aset standar (BAIK, RUSAK_RINGAN, RUSAK_BERAT), dan katalog kode kerusakan awal akan disiapkan otomatis.',
                'Configure asset code numbering. Built-in roles (7 roles), standard asset conditions (BAIK, RUSAK_RINGAN, RUSAK_BERAT), and starter failure codes are seeded automatically.',
              )}
            </CardDescription>
          </CardHeader>
          <CardContent>
            <form ref={step2FormRef} noValidate onSubmit={handleSetupSubmit} className="space-y-5">
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-fmt-pattern`}>
                    {l('Pola Format Kode Aset', 'Asset Code Pattern')}
                    <FieldRequirement required />
                  </Label>
                  <Input
                    id={`${idPrefix}-fmt-pattern`}
                    name="asset_code_format"
                    value={formatPattern}
                    onChange={(e) => {
                      setFormatPattern(e.target.value)
                      setStep2Errors((p) => ({ ...p, asset_code_format: '' }))
                    }}
                    placeholder="{SITE}-{KATEGORI}-{NO}"
                    aria-invalid={Boolean(step2Errors.asset_code_format)}
                  />
                  {step2Errors.asset_code_format && (
                    <p role="alert" className="text-xs text-destructive">
                      {step2Errors.asset_code_format}
                    </p>
                  )}
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-fmt-width`}>
                    {l('Lebar Digit Nomor Urut', 'Running Number Width')}
                    <FieldRequirement required />
                  </Label>
                  <Input
                    id={`${idPrefix}-fmt-width`}
                    name="asset_code_no_width"
                    type="number"
                    min={1}
                    max={10}
                    value={noWidth}
                    onChange={(e) => {
                      setNoWidth(e.target.value)
                      setStep2Errors((p) => ({ ...p, asset_code_no_width: '' }))
                    }}
                    aria-invalid={Boolean(step2Errors.asset_code_no_width)}
                  />
                  {step2Errors.asset_code_no_width && (
                    <p role="alert" className="text-xs text-destructive">
                      {step2Errors.asset_code_no_width}
                    </p>
                  )}
                </div>
              </div>

              <div className="rounded-lg border border-border bg-muted/40 p-4 text-sm">
                <p className="font-medium text-foreground">
                  {l('Pratinjau kode aset pertama:', 'First asset code preview:')}{' '}
                  <code className="rounded bg-card px-2 py-0.5 font-mono text-xs font-semibold text-primary">
                    {previewAssetCode(formatPattern, Number(noWidth), siteCode)}
                  </code>
                </p>
                <div className="mt-3 flex flex-wrap gap-2">
                  <Badge variant="success">BAIK</Badge>
                  <Badge variant="warning">RUSAK_RINGAN</Badge>
                  <Badge variant="danger">RUSAK_BERAT</Badge>
                  <Badge variant="neutral">{l('7 Role Bawaan', '7 Built-in Roles')}</Badge>
                  <Badge variant="neutral">{l('Katalog Kode Kerusakan Awal', 'Starter Failure Codes')}</Badge>
                </div>
              </div>

              <div className="flex items-center justify-between gap-2">
                <Button type="button" variant="outline" onClick={() => setStep(0)}>
                  {l('Kembali', 'Back')}
                </Button>
                <Button type="submit" disabled={submittingSetup}>
                  <CheckCircle2 className="size-4" aria-hidden="true" />
                  {submittingSetup
                    ? l('Menyimpan…', 'Saving…')
                    : l('Simpan & Aktifkan Fondasi', 'Save & Activate Foundation')}
                </Button>
              </div>
            </form>
          </CardContent>
        </Card>
      )}

      {step === 2 && (
        <div className="space-y-4">
          {!status.keycloak_admin_configured && (
            <Card className="border-[var(--status-warning-border)]">
              <CardContent className="flex items-start gap-3 py-4 text-sm">
                <AlertTriangle className="mt-0.5 size-4 shrink-0 text-[var(--status-warning-fg)]" aria-hidden="true" />
                <div className="space-y-1">
                  <p className="font-semibold text-foreground">
                    {l('Keycloak Admin API belum dikonfigurasi', 'Keycloak Admin API is not configured')}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {l(
                      'Set KEYCLOAK_ADMIN_CLIENT_ID dan KEYCLOAK_ADMIN_CLIENT_SECRET di backend agar undangan pengguna otomatis membuat akun di Keycloak.',
                      'Set KEYCLOAK_ADMIN_CLIENT_ID and KEYCLOAK_ADMIN_CLIENT_SECRET on the backend so invitations automatically provision Keycloak accounts.',
                    )}
                  </p>
                </div>
              </CardContent>
            </Card>
          )}

          <Card>
            <CardHeader>
              <div>
                <CardTitle className="flex items-center gap-2">
                  <UserPlus className="size-4 text-primary" aria-hidden="true" />
                  {l('Langkah 3: Undang Pengguna', 'Step 3: Invite Users')}
                </CardTitle>
                <CardDescription>
                  {l(
                    'Undang anggota tim lewat email. Akun dibuat di Keycloak dengan tenant_id tenant ini dan langsung mendapat role sesuai cakupan.',
                    'Invite team members by email. Accounts are provisioned in Keycloak with this tenant_id and assigned their initial role and scope.',
                  )}
                </CardDescription>
              </div>
              <CardAction>
                <Button size="sm" onClick={openInviteDialog}>
                  <MailPlus className="size-4" aria-hidden="true" />
                  {l('Undang Pengguna', 'Invite User')}
                </Button>
              </CardAction>
            </CardHeader>
            <CardContent>
              {invitations.length === 0 ? (
                <p className="py-6 text-center text-sm text-muted-foreground">
                  {l('Belum ada undangan pengguna.', 'No user invitations yet.')}
                </p>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{l('Email & Nama', 'Email & Name')}</TableHead>
                      <TableHead>{l('Role', 'Role')}</TableHead>
                      <TableHead>{l('Cakupan', 'Scope')}</TableHead>
                      <TableHead>{l('Status', 'Status')}</TableHead>
                      <TableHead>{l('Berlaku hingga', 'Expires')}</TableHead>
                      <TableHead className="text-right">{l('Aksi', 'Action')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {invitations.map((inv) => (
                      <TableRow key={inv.id}>
                        <TableCell>
                          <p className="font-medium text-foreground">{inv.email}</p>
                          {inv.display_name && <p className="text-xs text-muted-foreground">{inv.display_name}</p>}
                        </TableCell>
                        <TableCell>
                          <span className="font-medium">{inv.role_name}</span>
                          {inv.role_builtin_key && (
                            <Badge variant="neutral" className="ml-2">
                              {l('Bawaan', 'Built-in')}
                            </Badge>
                          )}
                        </TableCell>
                        <TableCell className="text-xs text-muted-foreground">{inv.scope_type}</TableCell>
                        <TableCell>
                          <Badge variant={invitationBadgeVariant(inv.status)} dot>
                            {invitationStatusLabel(inv.status)}
                          </Badge>
                        </TableCell>
                        <TableCell className="text-xs text-muted-foreground">{formatDate(inv.expires_at)}</TableCell>
                        <TableCell className="text-right">
                          {inv.status === 'pending' && (
                            <Button
                              size="sm"
                              variant="outline"
                              onClick={() => setRevokeTarget(inv)}
                            >
                              <XCircle className="size-3.5" aria-hidden="true" />
                              {l('Cabut', 'Revoke')}
                            </Button>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>
        </div>
      )}

      {/* Invite User Dialog */}
      <Dialog open={inviteOpen} onOpenChange={setInviteOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{l('Undang Pengguna Baru', 'Invite New User')}</DialogTitle>
            <DialogDescription>
              {l(
                'Akun login akan dibuat di Keycloak dan langsung terhubung ke tenant ini dengan role yang dipilih.',
                'A login account will be created in Keycloak and linked to this tenant with the selected role.',
              )}
            </DialogDescription>
          </DialogHeader>
          <form ref={inviteFormRef} noValidate onSubmit={handleInviteSubmit} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor={`${idPrefix}-inv-email`}>
                Email
                <FieldRequirement required />
              </Label>
              <Input
                id={`${idPrefix}-inv-email`}
                name="email"
                type="email"
                value={invEmail}
                onChange={(e) => {
                  setInvEmail(e.target.value)
                  setInviteErrors((p) => ({ ...p, email: '' }))
                }}
                placeholder="nama@perusahaan.co.id"
                aria-invalid={Boolean(inviteErrors.email)}
              />
              {inviteErrors.email && (
                <p role="alert" className="text-xs text-destructive">
                  {inviteErrors.email}
                </p>
              )}
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={`${idPrefix}-inv-name`}>
                {l('Nama Lengkap', 'Display Name')}
                <FieldRequirement />
              </Label>
              <Input
                id={`${idPrefix}-inv-name`}
                name="display_name"
                value={invName}
                onChange={(e) => setInvName(e.target.value)}
                placeholder={l('Andi Pratama', 'Jane Doe')}
              />
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={`${idPrefix}-inv-role`}>
                Role
                <FieldRequirement required />
              </Label>
              <Select
                value={invRoleId}
                onValueChange={(v) => {
                  setInvRoleId(v)
                  setInviteErrors((p) => ({ ...p, role_id: '' }))
                }}
              >
                <SelectTrigger id={`${idPrefix}-inv-role`} aria-invalid={Boolean(inviteErrors.role_id)}>
                  <SelectValue placeholder={l('Pilih role…', 'Select role…')} />
                </SelectTrigger>
                <SelectContent>
                  {roles.map((r) => (
                    <SelectItem key={r.id} value={r.id}>
                      {r.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {inviteErrors.role_id && (
                <p role="alert" className="text-xs text-destructive">
                  {inviteErrors.role_id}
                </p>
              )}
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor={`${idPrefix}-inv-scope`}>
                  {l('Cakupan Organisasi', 'Organization Scope')}
                  <FieldRequirement required />
                </Label>
                <Select
                  value={invScopeType}
                  onValueChange={(v) => {
                    const next = v as ScopeType
                    setInvScopeType(next)
                    setInviteErrors((p) => ({ ...p, scope_id: '' }))
                    if (next === 'TENANT') setInvDeptMode('ALL')
                  }}
                >
                  <SelectTrigger id={`${idPrefix}-inv-scope`}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="TENANT">{l('Seluruh Tenant', 'Whole Tenant')}</SelectItem>
                    <SelectItem value="COMPANY">{l('Perusahaan', 'Company')}</SelectItem>
                    <SelectItem value="SITE">Site</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              {invScopeType !== 'TENANT' && (
                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-inv-company`}>
                    {l('Perusahaan', 'Company')}
                    <FieldRequirement required />
                  </Label>
                  <Select
                    value={invCompanyId}
                    onValueChange={(v) => {
                      setInvCompanyId(v)
                      setInvSiteId('')
                      setInvDeptId('')
                      setInviteErrors((p) => ({ ...p, scope_id: '' }))
                    }}
                  >
                    <SelectTrigger id={`${idPrefix}-inv-company`}>
                      <SelectValue placeholder={l('Pilih perusahaan…', 'Select company…')} />
                    </SelectTrigger>
                    <SelectContent>
                      {companies.map((c) => (
                        <SelectItem key={c.id} value={c.id}>
                          {c.code} — {c.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              )}
            </div>

            {invScopeType === 'SITE' && (
              <div className="space-y-3">
                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-inv-site`}>
                    Site
                    <FieldRequirement required />
                  </Label>
                  <Select
                    value={invSiteId}
                    onValueChange={(v) => {
                      setInvSiteId(v)
                      setInviteErrors((p) => ({ ...p, scope_id: '' }))
                    }}
                  >
                    <SelectTrigger id={`${idPrefix}-inv-site`} aria-invalid={Boolean(inviteErrors.scope_id)}>
                      <SelectValue placeholder={l('Pilih site…', 'Select site…')} />
                    </SelectTrigger>
                    <SelectContent>
                      {sites.map((s) => (
                        <SelectItem key={s.id} value={s.id}>
                          {s.code} — {s.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <label className="flex items-center gap-2 text-sm">
                  <Checkbox checked={invIncludeDesc} onCheckedChange={(c) => setInvIncludeDesc(c === true)} />
                  <span>{l('Beserta semua site bawahan', 'Include descendant sites')}</span>
                </label>
              </div>
            )}

            {inviteErrors.scope_id && (
              <p role="alert" className="text-xs text-destructive">
                {inviteErrors.scope_id}
              </p>
            )}

            {invScopeType !== 'TENANT' && (
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor={`${idPrefix}-inv-dept-mode`}>{l('Filter Departemen', 'Department Filter')}</Label>
                  <Select
                    value={invDeptMode}
                    onValueChange={(v) => {
                      setInvDeptMode(v as DepartmentMode)
                      setInviteErrors((p) => ({ ...p, department_id: '' }))
                    }}
                  >
                    <SelectTrigger id={`${idPrefix}-inv-dept-mode`}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="ALL">{l('Semua departemen', 'All departments')}</SelectItem>
                      <SelectItem value="FOLLOW_EMPLOYEE">{l('Ikuti departemen pegawai', 'Follow employee')}</SelectItem>
                      <SelectItem value="FIXED">{l('Departemen tertentu', 'Fixed department')}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                {invDeptMode === 'FIXED' && (
                  <div className="space-y-1.5">
                    <Label htmlFor={`${idPrefix}-inv-dept`}>
                      {l('Departemen', 'Department')}
                      <FieldRequirement required />
                    </Label>
                    <Select
                      value={invDeptId}
                      onValueChange={(v) => {
                        setInvDeptId(v)
                        setInviteErrors((p) => ({ ...p, department_id: '' }))
                      }}
                    >
                      <SelectTrigger id={`${idPrefix}-inv-dept`} aria-invalid={Boolean(inviteErrors.department_id)}>
                        <SelectValue placeholder={l('Pilih departemen…', 'Select department…')} />
                      </SelectTrigger>
                      <SelectContent>
                        {departments.map((d) => (
                          <SelectItem key={d.id} value={d.id}>
                            {d.code} — {d.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    {inviteErrors.department_id && (
                      <p role="alert" className="text-xs text-destructive">
                        {inviteErrors.department_id}
                      </p>
                    )}
                  </div>
                )}
              </div>
            )}

            <div className="flex justify-end gap-2 pt-2">
              <Button type="button" variant="outline" onClick={() => setInviteOpen(false)}>
                {l('Batal', 'Cancel')}
              </Button>
              <Button type="submit" disabled={submittingInvite}>
                {submittingInvite ? l('Mengirim…', 'Sending…') : l('Kirim Undangan', 'Send Invitation')}
              </Button>
            </div>
          </form>
        </DialogContent>
      </Dialog>

      {/* Revoke Confirmation Dialog */}
      <Dialog open={Boolean(revokeTarget)} onOpenChange={(open) => !open && setRevokeTarget(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ShieldAlert className="size-4 text-destructive" aria-hidden="true" />
              {l('Cabut Undangan?', 'Revoke Invitation?')}
            </DialogTitle>
            <DialogDescription>
              {revokeTarget &&
                l(
                  `Undangan untuk ${revokeTarget.email} akan dicabut dan akun yang belum pernah login akan dinonaktifkan.`,
                  `The invitation for ${revokeTarget.email} will be revoked and any account that has not signed in will be disabled.`,
                )}
            </DialogDescription>
          </DialogHeader>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={() => setRevokeTarget(null)}>
              {l('Batal', 'Cancel')}
            </Button>
            <Button variant="destructive" disabled={revoking} onClick={handleConfirmRevoke}>
              {revoking ? l('Mencabut…', 'Revoking…') : l('Ya, Cabut', 'Yes, Revoke')}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}
