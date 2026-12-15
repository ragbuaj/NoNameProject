import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import { AlertTriangle, Building2, CheckCircle2, MailPlus, RefreshCw, Settings2, ShieldAlert, UserPlus, XCircle } from 'lucide-react'

import { accessApi, type DepartmentMode, type Role, type ScopeType } from '@/access/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { formatStatusLabel } from '@/components/ui/status'
import { Stepper, type StepperStep } from '@/components/ui/stepper'
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useToast } from '@/components/ui/toast'
import { useT, type Locale } from '@/i18n'
import { ApiError, orgApi, type Company, type Department, type Site } from '@/org/api'
import { allows, usePermissions } from '@/shell/permState'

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
const STEP1_FIELD_KEYS = new Set([
  'company_code',
  'company_name',
  'site_code',
  'site_name',
  'department_code',
  'department_name',
])

function isAbortError(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
}

function clearField(prev: Record<string, string>, key: string): Record<string, string> {
  if (!(key in prev)) return prev
  const next = { ...prev }
  delete next[key]
  return next
}

function previewAssetCode(pattern: string, width: number, siteCode: string): string {
  const safeSite = siteCode.trim() || 'HQ'
  const num = '1'.padStart(Math.max(1, Math.min(10, width || 4)), '0')
  return pattern.replaceAll('{SITE}', safeSite).replaceAll('{KATEGORI}', 'IT').replaceAll('{NO}', num)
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

function formatScopeLabel(scopeType: ScopeType, locale: Locale): string {
  switch (scopeType) {
    case 'TENANT':
      return locale === 'en' ? 'Whole Tenant' : 'Seluruh Tenant'
    case 'COMPANY':
      return locale === 'en' ? 'Company' : 'Perusahaan'
    case 'SITE':
      return 'Site'
    default:
      return formatStatusLabel(scopeType, locale)
  }
}

export function OnboardingPage({ token }: { token: string }) {
  const { l, locale, formatDate } = useT()
  const { toast } = useToast()
  const perms = usePermissions()

  const permsLoading = perms.status === 'loading'
  const canManageSettings = allows(perms, ['tenant.settings.manage']) === true
  const canManageUsers = allows(perms, ['user.manage']) === true

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<unknown>(null)
  const [status, setStatus] = useState<OnboardingStatus | null>(null)
  const [invitations, setInvitations] = useState<Invitation[]>([])
  const [roles, setRoles] = useState<Role[]>([])
  const [companies, setCompanies] = useState<Company[]>([])
  const [sites, setSites] = useState<Site[]>([])
  const [departments, setDepartments] = useState<Department[]>([])
  const [scopeLoadError, setScopeLoadError] = useState<unknown>(null)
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
  const [focusTick, setFocusTick] = useState(0)
  const [inviteFocusTick, setInviteFocusTick] = useState(0)

  const fetchAll = useCallback(
    async (signal?: AbortSignal) => {
      const t = getToken()
      const [st, invs, roleList, compList] = await Promise.all([
        canManageSettings ? onboardingApi.getStatus(t, signal) : Promise.resolve<OnboardingStatus | null>(null),
        canManageUsers ? onboardingApi.listInvitations(t, signal) : Promise.resolve<Invitation[]>([]),
        canManageUsers
          ? accessApi.listRoles(t, signal).catch((err: unknown) => {
              if (err instanceof ApiError && err.status === 403) return [] as Role[]
              throw err
            })
          : Promise.resolve<Role[]>([]),
        canManageUsers
          ? orgApi.listCompanies(t, signal).catch((err: unknown) => {
              if (err instanceof ApiError && err.status === 403) return [] as Company[]
              throw err
            })
          : Promise.resolve<Company[]>([]),
      ])
      return { st, invs, roleList, compList }
    },
    [canManageSettings, canManageUsers, getToken],
  )

  useEffect(() => {
    if (permsLoading || (!canManageSettings && !canManageUsers)) return
    const ctrl = new AbortController()
    fetchAll(ctrl.signal)
      .then(({ st, invs, roleList, compList }) => {
        if (ctrl.signal.aborted) return
        setStatus(st)
        setInvitations(invs)
        setRoles(roleList)
        setCompanies(compList)
        if (st) {
          setFormatPattern(st.asset_code_format.format)
          setNoWidth(String(st.asset_code_format.no_width))
        }
        if (!canManageSettings || st?.completed) {
          setStep(2)
        }
        setLoadError(null)
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (isAbortError(err) || ctrl.signal.aborted) return
        setLoadError(err)
        setLoading(false)
      })
    return () => ctrl.abort()
  }, [canManageSettings, canManageUsers, fetchAll, permsLoading, reloadTick])

  const triggerReload = useCallback(() => {
    setLoading(true)
    setLoadError(null)
    setReloadTick((n) => n + 1)
  }, [])

  const refreshStatus = useCallback(() => {
    if (!canManageSettings) return
    void onboardingApi
      .getStatus(getToken())
      .then(setStatus)
      .catch(() => {
        // Non-blocking background sync after invite or revoke succeeded.
      })
  }, [canManageSettings, getToken])

  // Load sites and departments whenever the invite dialog is open and a company is selected.
  useEffect(() => {
    if (!inviteOpen || !invCompanyId || !canManageUsers) return
    const ctrl = new AbortController()
    const t = getToken()
    Promise.all([
      orgApi.listSites(t, invCompanyId, ctrl.signal),
      orgApi.listDepartments(t, invCompanyId, ctrl.signal),
    ])
      .then(([s, d]) => {
        if (ctrl.signal.aborted) return
        setSites(s)
        setDepartments(d)
        setScopeLoadError(null)
      })
      .catch((err: unknown) => {
        if (isAbortError(err) || ctrl.signal.aborted) return
        setSites([])
        setDepartments([])
        setScopeLoadError(err)
      })
    return () => ctrl.abort()
  }, [canManageUsers, getToken, invCompanyId, inviteOpen])

  // Focus first invalid control in Step 1 / Step 2 after validation or step switch.
  useEffect(() => {
    if (focusTick === 0) return
    const form = step === 0 ? step1FormRef.current : step === 1 ? step2FormRef.current : null
    form?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusTick, step])

  // Focus first invalid control in Invite dialog after validation or server field errors.
  useEffect(() => {
    if (inviteFocusTick === 0 || !inviteOpen) return
    inviteFormRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [inviteFocusTick, inviteOpen])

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

  const validateStep1 = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    if (!companyCode.trim()) errs.company_code = 'required'
    else if (!CODE_PATTERN.test(companyCode.trim())) errs.company_code = 'invalid_format'
    if (!companyName.trim()) errs.company_name = 'required'

    if (!siteCode.trim()) errs.site_code = 'required'
    else if (!CODE_PATTERN.test(siteCode.trim())) errs.site_code = 'invalid_format'
    if (!siteName.trim()) errs.site_name = 'required'

    const hasDept = Boolean(deptCode.trim() || deptName.trim())
    if (hasDept) {
      if (!deptCode.trim()) errs.department_code = 'required'
      else if (!CODE_PATTERN.test(deptCode.trim())) errs.department_code = 'invalid_format'
      if (!deptName.trim()) errs.department_name = 'required'
    }
    return errs
  }

  const handleStepChange = (nextStep: number) => {
    if (!status?.completed && nextStep > step) {
      if (step === 0) {
        const errs = validateStep1()
        setStep1Errors(errs)
        if (Object.keys(errs).length > 0) {
          setFocusTick((n) => n + 1)
          return
        }
      }
      if (nextStep > 1) return
    }
    setStep(nextStep)
  }

  const handleStep1Next = (e: FormEvent) => {
    e.preventDefault()
    if (status?.completed) {
      setStep(1)
      return
    }
    const errs = validateStep1()
    setStep1Errors(errs)
    if (Object.keys(errs).length > 0) {
      setFocusTick((n) => n + 1)
      return
    }
    setStep(1)
  }

  const validateStep2 = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    const pat = formatPattern.trim()
    if (!pat) errs.asset_code_format = 'required'
    else if (!pat.includes('{NO}')) errs.asset_code_format = 'number_required'
    const widthNum = Number(noWidth)
    if (!Number.isInteger(widthNum) || widthNum < 1 || widthNum > 10) {
      errs.asset_code_no_width = 'out_of_range'
    }
    return errs
  }

  const handleSetupSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (status?.completed) return
    const s1 = validateStep1()
    if (Object.keys(s1).length > 0) {
      setStep1Errors(s1)
      setStep(0)
      setFocusTick((n) => n + 1)
      return
    }
    const s2 = validateStep2()
    setStep2Errors(s2)
    if (Object.keys(s2).length > 0) {
      setFocusTick((n) => n + 1)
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
        const mappedS1: Record<string, string> = {}
        const mappedS2: Record<string, string> = {}
        for (const [k, v] of Object.entries(err.fields)) {
          if (!v) continue
          if (STEP1_FIELD_KEYS.has(k)) mappedS1[k] = v
          else mappedS2[k] = v
        }
        setStep1Errors(mappedS1)
        setStep2Errors(mappedS2)
        if (Object.keys(mappedS1).length > 0) {
          setStep(0)
        }
        if (Object.keys(mappedS1).length > 0 || Object.keys(mappedS2).length > 0) {
          setFocusTick((n) => n + 1)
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
    setScopeLoadError(null)
  }

  const openInviteDialog = () => {
    resetInviteForm()
    setInviteOpen(true)
  }

  const handleInviteSubmit = async (e: FormEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    if (!invEmail.trim()) errs.email = 'required'
    else if (!EMAIL_PATTERN.test(invEmail.trim())) errs.email = 'invalid_email'
    if (!invRoleId) errs.role_id = 'required'
    if (invScopeType === 'COMPANY' && !invCompanyId) errs.scope_id = 'required'
    if (invScopeType === 'SITE' && !invSiteId) errs.scope_id = 'required'
    if (invScopeType !== 'TENANT' && invDeptMode === 'FIXED' && !invDeptId) errs.department_id = 'required'

    setInviteErrors(errs)
    if (Object.keys(errs).length > 0) {
      setInviteFocusTick((n) => n + 1)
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
      refreshStatus()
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
          if (v) mapped[k] = v
        }
        setInviteErrors(mapped)
        if (Object.keys(mapped).length > 0) {
          setInviteFocusTick((n) => n + 1)
        }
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
      refreshStatus()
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

  if (permsLoading) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {l('Memuat status onboarding…', 'Loading onboarding status…')}
      </p>
    )
  }

  if (!canManageSettings && !canManageUsers) {
    return (
      <Card>
        <CardContent className="py-5">
          <p role="alert" className="text-sm text-destructive">
            {l(
              'Anda tidak memiliki izin untuk mengakses halaman onboarding.',
              'You do not have permission to access the onboarding page.',
            )}
          </p>
        </CardContent>
      </Card>
    )
  }

  if (loading) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {l('Memuat status onboarding…', 'Loading onboarding status…')}
      </p>
    )
  }

  if (loadError !== null || (canManageSettings && !status)) {
    return (
      <Card>
        <CardContent className="space-y-3 py-5">
          <p role="alert" className="text-sm text-destructive">
            {loadError !== null
              ? onboardingErrorMessage(loadError, locale)
              : l('Status onboarding tidak tersedia.', 'Onboarding status unavailable.')}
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

  const conditionGood = formatStatusLabel('BAIK', locale)
  const conditionMinor = formatStatusLabel('RUSAK_RINGAN', locale)
  const conditionMajor = formatStatusLabel('RUSAK_BERAT', locale)

  const activeStep = canManageSettings ? step : 2

  return (
    <div className="space-y-5">
      {canManageSettings && status && (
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
            <Stepper
              steps={steps}
              currentStep={activeStep}
              onStepChange={handleStepChange}
              restrictForward={!status.completed}
            />
          </CardContent>
        </Card>
      )}

      {activeStep === 0 && status && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Building2 className="size-4 text-primary" aria-hidden="true" />
              {l('Langkah 1: Perusahaan & Site Pertama', 'Step 1: First Company & Site')}
            </CardTitle>
            <CardDescription>
              {status.completed
                ? l(
                    'Struktur awal perusahaan dan site untuk tenant ini sudah selesai disiapkan.',
                    'The initial company and site structure for this tenant is already configured.',
                  )
                : l(
                    'Buat entitas perusahaan dan kantor/site akar pertama. Semua data akan disimpan secara atomik pada langkah berikutnya.',
                    'Create your first legal entity and root office/site. All records will be committed atomically in the next step.',
                  )}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {status.completed ? (
              <div className="space-y-4">
                <div className="grid gap-3 rounded-lg border border-border bg-muted/40 p-4 text-sm sm:grid-cols-3">
                  <div>
                    <p className="text-xs text-muted-foreground">{l('Perusahaan', 'Companies')}</p>
                    <p className="text-lg font-semibold text-foreground">{status.company_count}</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">{l('Site', 'Sites')}</p>
                    <p className="text-lg font-semibold text-foreground">{status.site_count}</p>
                  </div>
                  <div>
                    <p className="text-xs text-muted-foreground">{l('Departemen', 'Departments')}</p>
                    <p className="text-lg font-semibold text-foreground">{status.department_count}</p>
                  </div>
                </div>
                <div className="flex justify-end gap-2">
                  <Button type="button" variant="outline" onClick={() => setStep(1)}>
                    {l('Lihat Format Kode', 'View Code Format')}
                  </Button>
                  <Button type="button" onClick={() => setStep(2)}>
                    {l('Ke Undang Pengguna', 'Go to Invite Users')}
                  </Button>
                </div>
              </div>
            ) : (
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
                        setStep1Errors((p) => clearField(p, 'company_code'))
                      }}
                      placeholder="PTMJ"
                      aria-required="true"
                      aria-invalid={Boolean(step1Errors.company_code)}
                      aria-describedby={step1Errors.company_code ? `${idPrefix}-company_code-err` : undefined}
                    />
                    {step1Errors.company_code && (
                      <p id={`${idPrefix}-company_code-err`} role="alert" className="text-xs text-destructive">
                        {onboardingFieldMessage(step1Errors.company_code, locale)}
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
                        setStep1Errors((p) => clearField(p, 'company_name'))
                      }}
                      placeholder={l('PT Maju Jaya', 'Acme Corp')}
                      aria-required="true"
                      aria-invalid={Boolean(step1Errors.company_name)}
                      aria-describedby={step1Errors.company_name ? `${idPrefix}-company_name-err` : undefined}
                    />
                    {step1Errors.company_name && (
                      <p id={`${idPrefix}-company_name-err`} role="alert" className="text-xs text-destructive">
                        {onboardingFieldMessage(step1Errors.company_name, locale)}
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
                        setStep1Errors((p) => clearField(p, 'site_code'))
                      }}
                      placeholder="HQ"
                      aria-required="true"
                      aria-invalid={Boolean(step1Errors.site_code)}
                      aria-describedby={step1Errors.site_code ? `${idPrefix}-site_code-err` : undefined}
                    />
                    {step1Errors.site_code && (
                      <p id={`${idPrefix}-site_code-err`} role="alert" className="text-xs text-destructive">
                        {onboardingFieldMessage(step1Errors.site_code, locale)}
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
                        setStep1Errors((p) => clearField(p, 'site_name'))
                      }}
                      placeholder={l('Kantor Pusat Jakarta', 'Headquarters')}
                      aria-required="true"
                      aria-invalid={Boolean(step1Errors.site_name)}
                      aria-describedby={step1Errors.site_name ? `${idPrefix}-site_name-err` : undefined}
                    />
                    {step1Errors.site_name && (
                      <p id={`${idPrefix}-site_name-err`} role="alert" className="text-xs text-destructive">
                        {onboardingFieldMessage(step1Errors.site_name, locale)}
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
                        setStep1Errors((p) => clearField(p, 'department_code'))
                      }}
                      placeholder="OPS"
                      aria-invalid={Boolean(step1Errors.department_code)}
                      aria-describedby={step1Errors.department_code ? `${idPrefix}-department_code-err` : undefined}
                    />
                    {step1Errors.department_code && (
                      <p id={`${idPrefix}-department_code-err`} role="alert" className="text-xs text-destructive">
                        {onboardingFieldMessage(step1Errors.department_code, locale)}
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
                        setStep1Errors((p) => clearField(p, 'department_name'))
                      }}
                      placeholder={l('Operasional & Teknik', 'Operations & Engineering')}
                      aria-invalid={Boolean(step1Errors.department_name)}
                      aria-describedby={step1Errors.department_name ? `${idPrefix}-department_name-err` : undefined}
                    />
                    {step1Errors.department_name && (
                      <p id={`${idPrefix}-department_name-err`} role="alert" className="text-xs text-destructive">
                        {onboardingFieldMessage(step1Errors.department_name, locale)}
                      </p>
                    )}
                  </div>
                </div>

                <div className="flex justify-end gap-2">
                  <Button type="submit">{l('Lanjut ke Format Kode', 'Continue to Code Format')}</Button>
                </div>
              </form>
            )}
          </CardContent>
        </Card>
      )}

      {activeStep === 1 && status && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Settings2 className="size-4 text-primary" aria-hidden="true" />
              {l('Langkah 2: Format Kode Aset & Katalog Default', 'Step 2: Asset Code Format & Default Catalog')}
            </CardTitle>
            <CardDescription>
              {status.completed
                ? l(
                    'Format kode aset dan katalog default untuk tenant ini sudah aktif.',
                    'Asset code format and default catalogs for this tenant are already active.',
                  )
                : l(
                    `Tentukan format penomoran aset. Role bawaan (7 role), kondisi aset standar (${conditionGood}, ${conditionMinor}, ${conditionMajor}), dan katalog kode kerusakan awal akan disiapkan otomatis.`,
                    `Configure asset code numbering. Built-in roles (7 roles), standard asset conditions (${conditionGood}, ${conditionMinor}, ${conditionMajor}), and starter failure codes are seeded automatically.`,
                  )}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {status.completed ? (
              <div className="space-y-4">
                <div className="rounded-lg border border-border bg-muted/40 p-4 text-sm">
                  <div className="grid gap-3 sm:grid-cols-3">
                    <div>
                      <p className="text-xs text-muted-foreground">{l('Pola Format', 'Format Pattern')}</p>
                      <code className="font-mono text-xs font-semibold text-foreground">
                        {status.asset_code_format.format}
                      </code>
                    </div>
                    <div>
                      <p className="text-xs text-muted-foreground">{l('Lebar Nomor Urut', 'Running Number Width')}</p>
                      <p className="font-semibold text-foreground">{status.asset_code_format.no_width}</p>
                    </div>
                    <div>
                      <p className="text-xs text-muted-foreground">{l('Contoh Kode', 'Example Code')}</p>
                      <code className="rounded bg-card px-2 py-0.5 font-mono text-xs font-semibold text-primary">
                        {status.asset_code_format.example}
                      </code>
                    </div>
                  </div>
                  <div className="mt-3 flex flex-wrap gap-2">
                    <Badge variant="success">{conditionGood}</Badge>
                    <Badge variant="warning">{conditionMinor}</Badge>
                    <Badge variant="danger">{conditionMajor}</Badge>
                    <Badge variant="neutral">{l('7 Role Bawaan', '7 Built-in Roles')}</Badge>
                    <Badge variant="neutral">
                      {status.failure_code_count} {l('Kode Kerusakan', 'Failure Codes')}
                    </Badge>
                  </div>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <Button type="button" variant="outline" onClick={() => setStep(0)}>
                    {l('Kembali', 'Back')}
                  </Button>
                  <Button type="button" onClick={() => setStep(2)}>
                    {l('Ke Undang Pengguna', 'Go to Invite Users')}
                  </Button>
                </div>
              </div>
            ) : (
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
                        setStep2Errors((p) => clearField(p, 'asset_code_format'))
                      }}
                      placeholder="{SITE}-{KATEGORI}-{NO}"
                      aria-required="true"
                      aria-invalid={Boolean(step2Errors.asset_code_format)}
                      aria-describedby={step2Errors.asset_code_format ? `${idPrefix}-asset_code_format-err` : undefined}
                    />
                    {step2Errors.asset_code_format && (
                      <p id={`${idPrefix}-asset_code_format-err`} role="alert" className="text-xs text-destructive">
                        {onboardingFieldMessage(step2Errors.asset_code_format, locale)}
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
                        setStep2Errors((p) => clearField(p, 'asset_code_no_width'))
                      }}
                      aria-required="true"
                      aria-invalid={Boolean(step2Errors.asset_code_no_width)}
                      aria-describedby={
                        step2Errors.asset_code_no_width ? `${idPrefix}-asset_code_no_width-err` : undefined
                      }
                    />
                    {step2Errors.asset_code_no_width && (
                      <p id={`${idPrefix}-asset_code_no_width-err`} role="alert" className="text-xs text-destructive">
                        {onboardingFieldMessage(step2Errors.asset_code_no_width, locale)}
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
                    <Badge variant="success">{conditionGood}</Badge>
                    <Badge variant="warning">{conditionMinor}</Badge>
                    <Badge variant="danger">{conditionMajor}</Badge>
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
            )}
          </CardContent>
        </Card>
      )}

      {activeStep === 2 && (
        <div className="space-y-4">
          {status && !status.keycloak_admin_configured && (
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
              {canManageUsers && (
                <CardAction>
                  <Button size="sm" onClick={openInviteDialog}>
                    <MailPlus className="size-4" aria-hidden="true" />
                    {l('Undang Pengguna', 'Invite User')}
                  </Button>
                </CardAction>
              )}
            </CardHeader>
            <CardContent>
              {!canManageUsers ? (
                <p className="py-6 text-center text-sm text-muted-foreground">
                  {l(
                    'Anda memerlukan izin manajemen pengguna (user.manage) untuk melihat dan mengirim undangan.',
                    'You need user management permission (user.manage) to view and send invitations.',
                  )}
                </p>
              ) : invitations.length === 0 ? (
                <p className="py-6 text-center text-sm text-muted-foreground">
                  {l('Belum ada undangan pengguna.', 'No user invitations yet.')}
                </p>
              ) : (
                <Table>
                  <TableCaption className="sr-only">
                    {l('Daftar undangan pengguna tenant', 'Tenant user invitations list')}
                  </TableCaption>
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
                        <TableCell className="text-xs text-muted-foreground">
                          {formatScopeLabel(inv.scope_type, locale)}
                        </TableCell>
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
                              aria-label={l(`Cabut undangan ${inv.email}`, `Revoke invitation for ${inv.email}`)}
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
      <Dialog
        open={inviteOpen}
        onOpenChange={(open) => {
          if (!open && submittingInvite) return
          setInviteOpen(open)
        }}
      >
        <DialogContent
          className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl"
          onEscapeKeyDown={(e) => {
            if (submittingInvite) e.preventDefault()
          }}
          onInteractOutside={(e) => {
            if (submittingInvite) e.preventDefault()
          }}
        >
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
                  setInviteErrors((p) => clearField(p, 'email'))
                }}
                placeholder="nama@perusahaan.co.id"
                aria-required="true"
                aria-invalid={Boolean(inviteErrors.email)}
                aria-describedby={inviteErrors.email ? `${idPrefix}-email-err` : undefined}
              />
              {inviteErrors.email && (
                <p id={`${idPrefix}-email-err`} role="alert" className="text-xs text-destructive">
                  {onboardingFieldMessage(inviteErrors.email, locale)}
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
                onChange={(e) => {
                  setInvName(e.target.value)
                  setInviteErrors((p) => clearField(p, 'display_name'))
                }}
                placeholder={l('Andi Pratama', 'Jane Doe')}
                aria-invalid={Boolean(inviteErrors.display_name)}
                aria-describedby={inviteErrors.display_name ? `${idPrefix}-display_name-err` : undefined}
              />
              {inviteErrors.display_name && (
                <p id={`${idPrefix}-display_name-err`} role="alert" className="text-xs text-destructive">
                  {onboardingFieldMessage(inviteErrors.display_name, locale)}
                </p>
              )}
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
                  setInviteErrors((p) => clearField(p, 'role_id'))
                }}
              >
                <SelectTrigger
                  id={`${idPrefix}-inv-role`}
                  className="w-full"
                  aria-required="true"
                  aria-invalid={Boolean(inviteErrors.role_id)}
                  aria-describedby={inviteErrors.role_id ? `${idPrefix}-role_id-err` : undefined}
                >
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
                <p id={`${idPrefix}-role_id-err`} role="alert" className="text-xs text-destructive">
                  {onboardingFieldMessage(inviteErrors.role_id, locale)}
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
                    setInviteErrors((p) => {
                      const cleared = clearField(clearField(p, 'scope_id'), 'scope_type')
                      return next === 'TENANT' ? clearField(cleared, 'department_id') : cleared
                    })
                    if (next === 'TENANT') setInvDeptMode('ALL')
                  }}
                >
                  <SelectTrigger
                    id={`${idPrefix}-inv-scope`}
                    className="w-full"
                    aria-required="true"
                    aria-invalid={Boolean(inviteErrors.scope_type)}
                    aria-describedby={inviteErrors.scope_type ? `${idPrefix}-scope_type-err` : undefined}
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="TENANT">{l('Seluruh Tenant', 'Whole Tenant')}</SelectItem>
                    <SelectItem value="COMPANY">{l('Perusahaan', 'Company')}</SelectItem>
                    <SelectItem value="SITE">Site</SelectItem>
                  </SelectContent>
                </Select>
                {inviteErrors.scope_type && (
                  <p id={`${idPrefix}-scope_type-err`} role="alert" className="text-xs text-destructive">
                    {onboardingFieldMessage(inviteErrors.scope_type, locale)}
                  </p>
                )}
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
                      setSites([])
                      setDepartments([])
                      setScopeLoadError(null)
                      setInviteErrors((p) => clearField(p, 'scope_id'))
                    }}
                  >
                    <SelectTrigger
                      id={`${idPrefix}-inv-company`}
                      className="w-full"
                      aria-required="true"
                      aria-invalid={Boolean(invScopeType === 'COMPANY' && inviteErrors.scope_id)}
                      aria-describedby={
                        invScopeType === 'COMPANY' && inviteErrors.scope_id ? `${idPrefix}-scope_id-err` : undefined
                      }
                    >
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

            {scopeLoadError !== null && (
              <p role="alert" className="text-xs text-destructive">
                {onboardingErrorMessage(scopeLoadError, locale)}
              </p>
            )}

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
                      setInviteErrors((p) => clearField(p, 'scope_id'))
                    }}
                  >
                    <SelectTrigger
                      id={`${idPrefix}-inv-site`}
                      className="w-full"
                      aria-required="true"
                      aria-invalid={Boolean(inviteErrors.scope_id)}
                      aria-describedby={inviteErrors.scope_id ? `${idPrefix}-scope_id-err` : undefined}
                    >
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
                <div className="flex items-center gap-2">
                  <Checkbox
                    id={`${idPrefix}-inv-desc`}
                    checked={invIncludeDesc}
                    onCheckedChange={(c) => setInvIncludeDesc(c === true)}
                  />
                  <Label htmlFor={`${idPrefix}-inv-desc`} className="font-normal">
                    {l('Beserta semua site bawahan', 'Include descendant sites')}
                  </Label>
                </div>
              </div>
            )}

            {inviteErrors.scope_id && (
              <p id={`${idPrefix}-scope_id-err`} role="alert" className="text-xs text-destructive">
                {onboardingFieldMessage(inviteErrors.scope_id, locale)}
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
                      setInviteErrors((p) => clearField(p, 'department_id'))
                    }}
                  >
                    <SelectTrigger id={`${idPrefix}-inv-dept-mode`} className="w-full">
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
                        setInviteErrors((p) => clearField(p, 'department_id'))
                      }}
                    >
                      <SelectTrigger
                        id={`${idPrefix}-inv-dept`}
                        className="w-full"
                        aria-required="true"
                        aria-invalid={Boolean(inviteErrors.department_id)}
                        aria-describedby={inviteErrors.department_id ? `${idPrefix}-department_id-err` : undefined}
                      >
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
                      <p id={`${idPrefix}-department_id-err`} role="alert" className="text-xs text-destructive">
                        {onboardingFieldMessage(inviteErrors.department_id, locale)}
                      </p>
                    )}
                  </div>
                )}
              </div>
            )}

            <DialogFooter className="pt-2">
              <Button
                type="button"
                variant="outline"
                disabled={submittingInvite}
                onClick={() => setInviteOpen(false)}
              >
                {l('Batal', 'Cancel')}
              </Button>
              <Button type="submit" disabled={submittingInvite}>
                {submittingInvite ? l('Mengirim…', 'Sending…') : l('Kirim Undangan', 'Send Invitation')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Revoke Confirmation Dialog */}
      <Dialog
        open={Boolean(revokeTarget)}
        onOpenChange={(open) => {
          if (!open && revoking) return
          if (!open) setRevokeTarget(null)
        }}
      >
        <DialogContent
          className="sm:max-w-md"
          onEscapeKeyDown={(e) => {
            if (revoking) e.preventDefault()
          }}
          onInteractOutside={(e) => {
            if (revoking) e.preventDefault()
          }}
        >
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
          <DialogFooter className="pt-2">
            <Button variant="outline" disabled={revoking} onClick={() => setRevokeTarget(null)}>
              {l('Batal', 'Cancel')}
            </Button>
            <Button variant="destructive" disabled={revoking} onClick={handleConfirmRevoke}>
              {revoking ? l('Mencabut…', 'Revoking…') : l('Ya, Cabut', 'Yes, Revoke')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
