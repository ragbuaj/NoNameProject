import { Check, Globe } from 'lucide-react'
import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { useToast } from '@/components/ui/toast'
import { translate } from '@/i18n'
import { cn } from '@/lib/utils'

export type Locale = 'id' | 'en'

const STORAGE_KEY = 'nonameproject.locale'

const LOCALE_OPTIONS: { value: Locale; code: string; label: string }[] = [
  { value: 'id', code: 'ID', label: 'Bahasa Indonesia' },
  { value: 'en', code: 'EN', label: 'English' },
]

interface LocaleContextValue {
  locale: Locale
  setLocale: (next: Locale) => void
}

const LocaleContext = createContext<LocaleContextValue | null>(null)

function readInitialLocale(): Locale {
  if (typeof window === 'undefined') return 'id'
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY)
    if (stored === 'en' || stored === 'id') return stored
  } catch {
    // Storage may be unavailable in restricted contexts.
  }
  return 'id'
}

export function LocaleProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(readInitialLocale)

  useEffect(() => {
    document.documentElement.lang = locale
  }, [locale])

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next)
    try {
      window.localStorage.setItem(STORAGE_KEY, next)
    } catch {
      // Ignore storage write failures.
    }
  }, [])

  return <LocaleContext.Provider value={{ locale, setLocale }}>{children}</LocaleContext.Provider>
}

export function useLocale(): LocaleContextValue {
  const ctx = useContext(LocaleContext)
  const [fallbackLocale, setFallbackLocale] = useState<Locale>(readInitialLocale)

  if (ctx) return ctx
  return {
    locale: fallbackLocale,
    setLocale: (next: Locale) => {
      setFallbackLocale(next)
      document.documentElement.lang = next
      try {
        window.localStorage.setItem(STORAGE_KEY, next)
      } catch {
        // Ignore storage write failures.
      }
    },
  }
}

export function LanguageToggle({ className }: { className?: string }) {
  const { locale, setLocale } = useLocale()
  const { toast } = useToast()

  const active = LOCALE_OPTIONS.find((opt) => opt.value === locale) ?? LOCALE_OPTIONS[0]

  const choose = (next: Locale) => {
    if (next === locale) return
    setLocale(next)
    const target = LOCALE_OPTIONS.find((opt) => opt.value === next)
    toast({
      title: translate(next, 'language.switchedTitle'),
      description: target
        ? translate(next, 'language.switchedDescription', { label: target.label })
        : undefined,
      variant: 'success',
    })
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label={translate(locale, 'common.selectLanguage')}
          className={cn(
            'inline-flex h-9 shrink-0 cursor-pointer items-center justify-center gap-1.5 rounded-md border border-border bg-card px-2.5 text-xs font-semibold text-foreground transition-colors outline-none hover:border-[#B8C2CE] hover:bg-secondary focus-visible:ring-[3px] focus-visible:ring-ring/40',
            className,
          )}
        >
          <Globe className="size-4 text-muted-foreground" aria-hidden="true" />
          <span className="font-mono tracking-wide">{active.code}</span>
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-44">
        {LOCALE_OPTIONS.map((opt) => (
          <DropdownMenuItem key={opt.value} onSelect={() => choose(opt.value)} className="justify-between">
            <span className="flex items-center gap-2">
              <span className="font-mono text-[11px] font-semibold text-muted-foreground">{opt.code}</span>
              <span>{opt.label}</span>
            </span>
            {opt.value === locale && <Check className="size-4 text-primary" aria-hidden="true" />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
