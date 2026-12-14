import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertCircle,
  Camera,
  CameraOff,
  CheckCircle2,
  ClipboardList,
  Clock,
  CloudOff,
  CloudUpload,
  ScanLine,
  Wifi,
  WifiOff,
} from 'lucide-react'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { locationApi } from '@/locations/api'
import { Link } from '@/shell/router'
import { useRouter } from '@/shell/routerContext'
import { configApi } from '@/tenantconfig/api'

import {
  formatScanMethod,
  stocktakeApi,
  type BatchCountResultItem,
  type ScanMethod,
  type Stocktake,
} from './api'
import {
  cacheRunningSessions,
  cacheSiteReferenceData,
  enqueueCount,
  listQueuedCounts,
  loadCachedRunningSessions,
  loadCachedSiteReferenceData,
  syncStocktakeQueue,
  type QueuedCount,
} from './offlineQueue'

const NONE_VALUE = '__none__'

interface BarcodeDetectorInstance {
  detect(source: HTMLVideoElement): Promise<Array<{ rawValue?: string }>>
}

interface BarcodeDetectorConstructor {
  new (options?: { formats?: string[] }): BarcodeDetectorInstance
}

interface RecentScanEntry {
  key: string
  scanned_code: string
  asset_code: string
  asset_name: string
  registered: boolean
  outcome: 'ACCEPTED' | 'DUPLICATE'
  scan_method: ScanMethod
  scanned_at: string
}

export function StocktakeScanPage({ token }: { token: string }) {
  const { locale, t, formatDate } = useT()
  const { toast } = useToast()
  const { search } = useRouter()

  const querySessionId = useMemo(
    () => new URLSearchParams(search).get('session') ?? '',
    [search],
  )

  const [isOnline, setIsOnline] = useState(() =>
    typeof navigator !== 'undefined' ? navigator.onLine : true,
  )
  const [sessions, setSessions] = useState<Stocktake[]>(() => loadCachedRunningSessions())
  const [sessionsLoadedOnline, setSessionsLoadedOnline] = useState(() =>
    typeof navigator !== 'undefined' ? !navigator.onLine : false,
  )
  const [selectedSessionId, setSelectedSessionId] = useState(() => {
    if (querySessionId) return querySessionId
    const cached = loadCachedRunningSessions()
    return cached.length === 1 ? cached[0].id : ''
  })

  const [siteRefState, setSiteRefState] = useState<{
    forSiteId: string
    locations: Array<{ id: string; code: string; name: string }>
    conditions: Array<{ id: string; code: string; name: string }>
  }>({ forSiteId: '', locations: [], conditions: [] })
  const [observedLocationId, setObservedLocationId] = useState('')
  const [observedConditionId, setObservedConditionId] = useState('')

  const [scannedCode, setScannedCode] = useState('')
  const [scanNotes, setScanNotes] = useState('')
  const [codeError, setCodeError] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [syncing, setSyncing] = useState(false)

  const [queueState, setQueueState] = useState<{
    forSessionId: string
    items: QueuedCount[]
  }>({ forSessionId: '', items: [] })
  const [recentScans, setRecentScans] = useState<RecentScanEntry[]>([])

  // Camera state
  const [cameraActive, setCameraActive] = useState(false)
  const [cameraMessage, setCameraMessage] = useState('')
  const videoRef = useRef<HTMLVideoElement>(null)
  const streamRef = useRef<MediaStream | null>(null)
  const scanTimerRef = useRef<number | null>(null)
  const lastDetectedRef = useRef<{ code: string; at: number }>({ code: '', at: 0 })
  const codeInputRef = useRef<HTMLInputElement>(null)

  const sessionsLoading = isOnline && !sessionsLoadedOnline

  const selectedSession = useMemo(
    () => sessions.find((s) => s.id === selectedSessionId) ?? null,
    [sessions, selectedSessionId],
  )

  const selectedSiteId = selectedSession?.site_id ?? ''

  const cachedSiteRef = useMemo(
    () => (selectedSiteId ? loadCachedSiteReferenceData(selectedSiteId) : null),
    [selectedSiteId],
  )

  const locations = selectedSiteId
    ? siteRefState.forSiteId === selectedSiteId
      ? siteRefState.locations
      : (cachedSiteRef?.locations ?? [])
    : []

  const conditions = selectedSiteId
    ? siteRefState.forSiteId === selectedSiteId
      ? siteRefState.conditions
      : (cachedSiteRef?.conditions ?? [])
    : []

  const queuedItems = useMemo(
    () => (selectedSessionId && queueState.forSessionId === selectedSessionId ? queueState.items : []),
    [selectedSessionId, queueState],
  )

  const refreshQueue = useCallback(async (sessionId: string) => {
    if (!sessionId) {
      setQueueState({ forSessionId: '', items: [] })
      return []
    }
    const list = await listQueuedCounts(sessionId)
    setQueueState({ forSessionId: sessionId, items: list })
    return list
  }, [])

  // Load running sessions (online with localStorage fallback)
  useEffect(() => {
    if (!isOnline) return
    const ctrl = new AbortController()

    const applySessions = (list: Stocktake[]) => {
      setSessions(list)
      setSelectedSessionId((prev) => {
        if (querySessionId && list.some((s) => s.id === querySessionId)) return querySessionId
        if (prev && list.some((s) => s.id === prev)) return prev
        if (list.length === 1) return list[0].id
        return prev || (list[0]?.id ?? '')
      })
    }

    stocktakeApi
      .list(token, { status: 'BERJALAN', limit: 50, offset: 0 }, ctrl.signal)
      .then((res) => {
        if (ctrl.signal.aborted) return
        cacheRunningSessions(res.items)
        applySessions(res.items)
        setSessionsLoadedOnline(true)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) {
          applySessions(loadCachedRunningSessions())
          setSessionsLoadedOnline(true)
        }
      })

    return () => ctrl.abort()
  }, [token, isOnline, querySessionId])

  // Load locations & conditions for selected session site (with offline cache fallback)
  useEffect(() => {
    const siteId = selectedSession?.site_id
    if (!siteId || !isOnline) return
    const ctrl = new AbortController()
    const cached = loadCachedSiteReferenceData(siteId)

    Promise.all([
      locationApi.list(token, siteId, ctrl.signal).catch(() => null),
      configApi.listConditions(token, ctrl.signal).catch(() => null),
    ]).then(([locList, condList]) => {
      if (ctrl.signal.aborted) return
      const nextLocs = locList
        ? locList
            .filter((l) => l.is_active)
            .sort((a, b) => a.name.localeCompare(b.name))
            .map((l) => ({ id: l.id, code: l.code, name: l.name }))
        : (cached?.locations ?? [])
      const nextConds = condList
        ? condList
            .filter((c) => c.is_active)
            .sort((a, b) => a.name.localeCompare(b.name))
            .map((c) => ({ id: c.id, code: c.code, name: c.name }))
        : (cached?.conditions ?? [])

      setSiteRefState({ forSiteId: siteId, locations: nextLocs, conditions: nextConds })
      cacheSiteReferenceData(siteId, {
        locations: nextLocs,
        conditions: nextConds,
        updated_at: new Date().toISOString(),
      })
    })

    return () => ctrl.abort()
  }, [token, selectedSession?.site_id, isOnline])

  // Load local queue whenever selected session changes
  useEffect(() => {
    if (!selectedSessionId) return
    let active = true
    void listQueuedCounts(selectedSessionId).then((list) => {
      if (active) {
        setQueueState({ forSessionId: selectedSessionId, items: list })
      }
    })
    return () => {
      active = false
    }
  }, [selectedSessionId])

  const appendRecentResults = useCallback(
    (results: BatchCountResultItem[], method: ScanMethod, fallbackCode?: string) => {
      if (results.length === 0) return
      const nowIso = new Date().toISOString()
      setRecentScans((prev) => [
        ...results.map((r) => ({
          key: r.idempotency_key,
          scanned_code: r.asset_code || fallbackCode || r.count_id,
          asset_code: r.asset_code,
          asset_name: r.asset_name,
          registered: r.registered,
          outcome: r.outcome,
          scan_method: method,
          scanned_at: nowIso,
        })),
        ...prev,
      ].slice(0, 30))
    },
    [],
  )

  const runSync = useCallback(
    async (
      sessionId: string,
      opts?: { includeFailed?: boolean; silentIfEmpty?: boolean; sourceMethod?: ScanMethod },
    ) => {
      if (!sessionId) return null
      const pending = await listQueuedCounts(sessionId)
      const candidates = opts?.includeFailed
        ? pending
        : pending.filter((i) => i.sync_status === 'PENDING')
      if (candidates.length === 0) {
        if (!opts?.silentIfEmpty) {
          await refreshQueue(sessionId)
        }
        return null
      }

      setSyncing(true)
      try {
        const res = await syncStocktakeQueue(token, sessionId, 50, {
          includeFailed: opts?.includeFailed,
        })
        await refreshQueue(sessionId)
        if (res.synced.length > 0) {
          appendRecentResults(res.synced, opts?.sourceMethod ?? 'MANUAL')
          if (!opts?.silentIfEmpty) {
            toast({
              title: t('stocktakes.scan.toastBatchSyncTitle'),
              description: t('stocktakes.scan.toastBatchSyncDesc', {
                accepted: res.accepted_count,
                duplicate: res.duplicate_count,
              }),
              variant: 'success',
            })
          }
        }
        if (res.failed_count > 0) {
          toast({
            title: t('stocktakes.scan.toastBatchSyncFailTitle'),
            description: t('stocktakes.scan.toastBatchSyncFailDesc', {
              failed: res.failed_count,
            }),
            variant: 'danger',
          })
        }
        return res
      } finally {
        setSyncing(false)
      }
    },
    [token, refreshQueue, appendRecentResults, toast, t],
  )

  // Listen to browser online/offline events and auto-sync queued scans on reconnect
  useEffect(() => {
    const handleOnline = () => {
      setIsOnline(true)
      if (selectedSessionId) {
        void runSync(selectedSessionId, { includeFailed: false })
      }
    }
    const handleOffline = () => {
      setIsOnline(false)
    }
    window.addEventListener('online', handleOnline)
    window.addEventListener('offline', handleOffline)
    return () => {
      window.removeEventListener('online', handleOnline)
      window.removeEventListener('offline', handleOffline)
    }
  }, [selectedSessionId, runSync])

  const recordScan = useCallback(
    async (rawCode: string, method: ScanMethod, notesValue: string) => {
      const code = rawCode.trim()
      if (!selectedSessionId) {
        setCodeError(t('stocktakes.scan.errSessionRequired'))
        return
      }
      if (!code) {
        setCodeError(t('stocktakes.scan.errCodeRequired'))
        codeInputRef.current?.focus()
        return
      }

      setCodeError('')
      setSubmitting(true)
      try {
        const queued = await enqueueCount({
          stocktake_id: selectedSessionId,
          scanned_code: code,
          observed_location_id: observedLocationId || null,
          observed_condition_id: observedConditionId || null,
          scan_method: method,
          notes: notesValue,
        })
        await refreshQueue(selectedSessionId)
        setScannedCode('')
        setScanNotes('')

        const currentlyOnline = typeof navigator !== 'undefined' ? navigator.onLine : isOnline
        if (!currentlyOnline) {
          toast({
            title: t('stocktakes.scan.toastQueuedTitle'),
            description: t('stocktakes.scan.toastQueuedDesc', { code: queued.scanned_code }),
            variant: 'warning',
          })
          return
        }

        const res = await syncStocktakeQueue(token, selectedSessionId, 50, {
          includeFailed: false,
        })
        await refreshQueue(selectedSessionId)

        if (res.network_error) {
          toast({
            title: t('stocktakes.scan.toastQueuedTitle'),
            description: t('stocktakes.scan.toastQueuedDesc', { code: queued.scanned_code }),
            variant: 'warning',
          })
          return
        }

        if (res.synced.length > 0) {
          appendRecentResults(res.synced, method, queued.scanned_code)
          const matched =
            res.synced.find((item) => item.idempotency_key === queued.idempotency_key) ??
            res.synced[0]
          if (matched.registered) {
            toast({
              title: t('stocktakes.scan.toastSyncedRegisteredTitle'),
              description: t('stocktakes.scan.toastSyncedRegisteredDesc', {
                code: matched.asset_code || queued.scanned_code,
                name: matched.asset_name || '—',
              }),
              variant: 'success',
            })
          } else {
            toast({
              title: t('stocktakes.scan.toastSyncedUnregisteredTitle'),
              description: t('stocktakes.scan.toastSyncedUnregisteredDesc', {
                code: matched.asset_code || queued.scanned_code,
              }),
              variant: 'warning',
            })
          }
        } else if (res.failed_count > 0) {
          toast({
            title: t('stocktakes.scan.toastBatchSyncFailTitle'),
            description: t('stocktakes.scan.toastBatchSyncFailDesc', {
              failed: res.failed_count,
            }),
            variant: 'danger',
          })
        }
      } finally {
        setSubmitting(false)
      }
    },
    [
      selectedSessionId,
      observedLocationId,
      observedConditionId,
      isOnline,
      token,
      refreshQueue,
      appendRecentResults,
      toast,
      t,
    ],
  )

  const stopCamera = useCallback(() => {
    if (scanTimerRef.current !== null) {
      window.clearInterval(scanTimerRef.current)
      scanTimerRef.current = null
    }
    if (streamRef.current) {
      for (const track of streamRef.current.getTracks()) {
        track.stop()
      }
      streamRef.current = null
    }
    if (videoRef.current) {
      videoRef.current.srcObject = null
    }
    setCameraActive(false)
  }, [])

  useEffect(() => {
    return () => stopCamera()
  }, [stopCamera])

  const startCamera = async () => {
    setCameraMessage('')
    const DetectorCtor = (
      window as unknown as { BarcodeDetector?: BarcodeDetectorConstructor }
    ).BarcodeDetector
    if (!DetectorCtor || !navigator.mediaDevices?.getUserMedia) {
      setCameraMessage(t('stocktakes.scan.cameraUnsupported'))
      return
    }

    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        video: { facingMode: 'environment' },
      })
      streamRef.current = stream
      setCameraActive(true)

      const detector = new DetectorCtor({ formats: ['qr_code'] })
      scanTimerRef.current = window.setInterval(() => {
        const videoEl = videoRef.current
        if (!videoEl || videoEl.readyState < 2) return
        void detector
          .detect(videoEl)
          .then((codes) => {
            const raw = codes[0]?.rawValue?.trim()
            if (!raw) return
            const now = Date.now()
            if (
              lastDetectedRef.current.code === raw &&
              now - lastDetectedRef.current.at < 2500
            ) {
              return
            }
            lastDetectedRef.current = { code: raw, at: now }
            void recordScan(raw, 'QR', scanNotes)
          })
          .catch(() => {
            // Ignore transient frame decode failures.
          })
      }, 450)
    } catch {
      stopCamera()
      setCameraMessage(t('stocktakes.scan.cameraError'))
    }
  }

  // Attach MediaStream once video element mounts
  useEffect(() => {
    if (cameraActive && videoRef.current && streamRef.current) {
      videoRef.current.srcObject = streamRef.current
      void videoRef.current.play().catch(() => {
        // Autoplay may require gesture; already initiated via button click.
      })
    }
  }, [cameraActive])

  const handleManualSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    void recordScan(scannedCode, 'MANUAL', scanNotes)
  }

  const queueCount = queuedItems.length

  return (
    <div className="mx-auto max-w-2xl space-y-5">
      {/* Header */}
      <div className="space-y-1">
        <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
          {t('stocktakes.scan.title')}
        </h1>
        <p className="text-sm text-muted-foreground">{t('stocktakes.scan.subtitle')}</p>
      </div>

      {/* Online/Offline & Queue Status Bar */}
      <section
        aria-label={t('stocktakes.scan.title')}
        data-testid="scan-status-bar"
        className={cn(
          'flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3.5',
          isOnline
            ? 'border-[var(--status-success-border)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)]'
            : 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]',
        )}
      >
        <div className="flex flex-wrap items-center gap-2">
          <span
            data-testid="scan-connectivity-pill"
            className="inline-flex items-center gap-1.5 text-xs font-semibold"
          >
            {isOnline ? (
              <Wifi className="size-4 shrink-0" aria-hidden="true" />
            ) : (
              <WifiOff className="size-4 shrink-0" aria-hidden="true" />
            )}
            {isOnline ? t('stocktakes.scan.online') : t('stocktakes.scan.offline')}
          </span>
          <Badge
            variant={queueCount > 0 ? 'warning' : 'neutral'}
            data-testid="scan-queue-badge"
          >
            {t('stocktakes.scan.pendingBadge', { count: queueCount })}
          </Badge>
        </div>

        {queueCount > 0 && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!isOnline || syncing || !selectedSessionId}
            onClick={() => void runSync(selectedSessionId, { includeFailed: true })}
            className="min-h-11 bg-card text-foreground sm:min-h-9"
          >
            <CloudUpload className="size-4" aria-hidden="true" />
            {syncing
              ? t('stocktakes.scan.syncing')
              : t('stocktakes.scan.syncBtn', { count: queueCount })}
          </Button>
        )}
      </section>

      {/* Running Session Selector */}
      <section className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]">
        <div className="space-y-1.5">
          <Label htmlFor="scan-session">
            {t('stocktakes.scan.sessionLabel')}
            <FieldRequirement required />
          </Label>
          {!sessionsLoading && sessions.length === 0 ? (
            <div className="space-y-3 rounded-md border border-border bg-muted/30 p-3.5 text-sm text-muted-foreground">
              <p>{t('stocktakes.scan.noRunningSessions')}</p>
              <Button asChild variant="outline" size="sm" className="min-h-11 sm:min-h-9">
                <Link to="/opname" className="no-underline">
                  <ClipboardList className="size-4" aria-hidden="true" />
                  {t('stocktakes.scan.openOpnameLink')}
                </Link>
              </Button>
            </div>
          ) : (
            <Select
              value={selectedSessionId}
              onValueChange={(v) => {
                setSelectedSessionId(v)
                setObservedLocationId('')
                setCodeError('')
              }}
              disabled={sessionsLoading}
            >
              <SelectTrigger id="scan-session" className="min-h-11 w-full sm:min-h-10">
                <SelectValue
                  placeholder={
                    sessionsLoading
                      ? t('stocktakes.scan.sessionLoading')
                      : t('stocktakes.scan.sessionPlaceholder')
                  }
                />
              </SelectTrigger>
              <SelectContent>
                {sessions.map((s) => (
                  <SelectItem key={s.id} value={s.id}>
                    {s.session_no} · {s.title} ({s.site_name})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        </div>

        {/* Sticky Observation Defaults */}
        {selectedSession && (
          <div className="space-y-3 border-t border-[var(--border-subtle)] pt-3">
            <p className="text-xs font-semibold text-foreground">
              {t('stocktakes.scan.defaultsTitle')}
            </p>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="scan-observed-location" className="text-xs">
                  {t('stocktakes.scan.observedLocation')}
                </Label>
                <Select
                  value={observedLocationId || NONE_VALUE}
                  onValueChange={(v) => setObservedLocationId(v === NONE_VALUE ? '' : v)}
                >
                  <SelectTrigger id="scan-observed-location" className="min-h-11 w-full sm:min-h-9">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE_VALUE}>
                      {t('stocktakes.scan.observedLocationNone')}
                    </SelectItem>
                    {locations.map((loc) => (
                      <SelectItem key={loc.id} value={loc.id}>
                        {loc.code} · {loc.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <div className="space-y-1">
                <Label htmlFor="scan-observed-condition" className="text-xs">
                  {t('stocktakes.scan.observedCondition')}
                </Label>
                <Select
                  value={observedConditionId || NONE_VALUE}
                  onValueChange={(v) => setObservedConditionId(v === NONE_VALUE ? '' : v)}
                >
                  <SelectTrigger id="scan-observed-condition" className="min-h-11 w-full sm:min-h-9">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE_VALUE}>
                      {t('stocktakes.scan.observedConditionNone')}
                    </SelectItem>
                    {conditions.map((cond) => (
                      <SelectItem key={cond.id} value={cond.id}>
                        {cond.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
          </div>
        )}
      </section>

      {/* Camera QR Scanner + Manual Entry */}
      <section className="space-y-4 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Button
            type="button"
            variant={cameraActive ? 'outline' : 'secondary'}
            disabled={!selectedSessionId}
            onClick={() => (cameraActive ? stopCamera() : void startCamera())}
            className="min-h-11 w-full sm:w-auto"
          >
            {cameraActive ? (
              <>
                <CameraOff className="size-4" aria-hidden="true" />
                {t('stocktakes.scan.cameraStop')}
              </>
            ) : (
              <>
                <Camera className="size-4" aria-hidden="true" />
                {t('stocktakes.scan.cameraStart')}
              </>
            )}
          </Button>
        </div>

        {cameraMessage && (
          <Alert>
            <AlertCircle className="size-4" aria-hidden="true" />
            <AlertDescription>{cameraMessage}</AlertDescription>
          </Alert>
        )}

        {cameraActive && (
          <div className="space-y-2 overflow-hidden rounded-lg border border-border bg-black">
            <video
              ref={videoRef}
              playsInline
              muted
              className="aspect-video w-full object-cover"
            />
            <p className="px-3 pb-2 text-center text-xs text-white/90">
              {t('stocktakes.scan.cameraActive')}
            </p>
          </div>
        )}

        <form onSubmit={handleManualSubmit} noValidate className="space-y-3">
          <div className="space-y-1.5">
            <Label htmlFor="scan-code-input">
              {t('stocktakes.scan.codeLabel')}
              <FieldRequirement required />
            </Label>
            <Input
              ref={codeInputRef}
              id="scan-code-input"
              value={scannedCode}
              onChange={(e) => {
                setScannedCode(e.target.value)
                if (codeError) setCodeError('')
              }}
              placeholder={t('stocktakes.scan.codePlaceholder')}
              aria-invalid={Boolean(codeError)}
              aria-describedby={codeError ? 'scan-code-err' : undefined}
              className="min-h-11 font-mono text-base sm:text-sm"
            />
            {codeError && (
              <p id="scan-code-err" role="alert" className="text-xs text-destructive">
                {codeError}
              </p>
            )}
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="scan-notes-input">
              {t('stocktakes.scan.notesLabel')}
              <FieldRequirement />
            </Label>
            <Input
              id="scan-notes-input"
              value={scanNotes}
              onChange={(e) => setScanNotes(e.target.value)}
              placeholder={t('stocktakes.scan.notesPlaceholder')}
              className="min-h-11 text-base sm:text-sm"
            />
          </div>

          <Button
            type="submit"
            disabled={submitting || !selectedSessionId}
            className="min-h-12 w-full text-base font-semibold sm:min-h-11 sm:text-sm"
          >
            <ScanLine className="size-4" aria-hidden="true" />
            {submitting ? t('stocktakes.scan.submitting') : t('stocktakes.scan.submitBtn')}
          </Button>
        </form>
      </section>

      {/* Pending Offline Queue */}
      <section className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-sm font-semibold text-foreground">
            {t('stocktakes.scan.queueSectionTitle', { count: queueCount })}
          </h2>
        </div>

        {queuedItems.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('stocktakes.scan.queueEmpty')}</p>
        ) : (
          <ul className="divide-y divide-[var(--border-subtle)]" data-testid="scan-queue-list">
            {queuedItems.map((item) => (
              <li
                key={item.idempotency_key}
                className="flex flex-wrap items-start justify-between gap-2 py-2.5 first:pt-0 last:pb-0"
              >
                <div className="min-w-0 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="break-all font-mono text-xs font-semibold text-foreground tabular-nums">
                      {item.scanned_code}
                    </span>
                    <Badge variant="neutral">{formatScanMethod(item.scan_method, locale)}</Badge>
                    {item.sync_status === 'FAILED' ? (
                      <Badge variant="danger">{t('stocktakes.scan.statusFailed')}</Badge>
                    ) : (
                      <Badge variant="warning" className="gap-1">
                        <Clock className="size-3" aria-hidden="true" />
                        {t('stocktakes.scan.statusPending')}
                      </Badge>
                    )}
                  </div>
                  {item.notes && <p className="text-[11px] text-muted-foreground">{item.notes}</p>}
                  {item.last_error && (
                    <p className="text-[11px] text-destructive">{item.last_error}</p>
                  )}
                </div>
                <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
                  {formatDate(item.scanned_at)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>

      {/* Recent Synced Scans */}
      <section className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]">
        <h2 className="text-sm font-semibold text-foreground">
          {t('stocktakes.scan.recentSectionTitle')}
        </h2>

        {recentScans.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('stocktakes.scan.recentEmpty')}</p>
        ) : (
          <ul className="divide-y divide-[var(--border-subtle)]" data-testid="scan-recent-list">
            {recentScans.map((entry) => (
              <li
                key={entry.key}
                className="flex flex-wrap items-center justify-between gap-2 py-2.5 first:pt-0 last:pb-0"
              >
                <div className="min-w-0 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="break-all font-mono text-xs font-semibold text-foreground tabular-nums">
                      {entry.asset_code || entry.scanned_code}
                    </span>
                    {entry.registered ? (
                      <span className="truncate text-xs text-foreground">· {entry.asset_name}</span>
                    ) : (
                      <Badge variant="warning">
                        <CloudOff className="size-3" aria-hidden="true" />
                        {t('stocktakes.scan.statusUnregistered')}
                      </Badge>
                    )}
                  </div>
                </div>
                <Badge variant="success" className="gap-1">
                  <CheckCircle2 className="size-3" aria-hidden="true" />
                  {t('stocktakes.scan.statusSynced')}
                </Badge>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  )
}
