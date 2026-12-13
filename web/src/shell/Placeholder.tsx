import { Construction } from 'lucide-react'

import { Card, CardContent } from '@/components/ui/card'
import { useT } from '@/i18n'

/** Stands in for a module that is not built yet. It promises nothing about what the module will do. */
export function Placeholder({ name }: { name: string }) {
  const { t } = useT()
  return (
    <Card className="mx-auto max-w-md">
      <CardContent className="flex flex-col items-center gap-2.5 py-8 text-center">
        <span className="inline-flex size-10 items-center justify-center rounded-lg border border-border bg-muted text-muted-foreground">
          <Construction className="size-5" aria-hidden="true" />
        </span>
        <p className="text-base font-semibold text-foreground">{t('placeholder.title', { name })}</p>
        <p className="text-sm text-muted-foreground">{t('placeholder.description')}</p>
      </CardContent>
    </Card>
  )
}
