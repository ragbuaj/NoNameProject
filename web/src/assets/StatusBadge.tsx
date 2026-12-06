import { CheckCircle2, Circle, Info, TriangleAlert, XCircle } from 'lucide-react'

import { Badge } from '@/components/ui/badge'

import { statusLabels } from './api'
import { statusTones, type Tone } from './statusTones'

const icons = { success: CheckCircle2, warning: TriangleAlert, danger: XCircle, info: Info, neutral: Circle } satisfies Record<Tone, unknown>

/** Status as icon + word on a tone background, so colour is never the only signal. */
export function AssetStatusBadge({ status }: { status: string }) {
  const tone = statusTones[status] ?? 'neutral'
  const Icon = icons[tone]
  return (
    <Badge variant={tone}>
      <Icon aria-hidden="true" />
      {statusLabels[status] ?? status}
    </Badge>
  )
}
