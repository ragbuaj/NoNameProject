import type { ReactNode } from 'react'

/** Colours of the KPI cards (tokens kpi-1 .. kpi-4): they tell metrics apart, they never mean a status. */
const tones = {
  1: 'bg-kpi-1 text-kpi-1-foreground',
  2: 'bg-kpi-2 text-kpi-2-foreground',
  3: 'bg-kpi-3 text-kpi-3-foreground',
  4: 'bg-kpi-4 text-kpi-4-foreground',
} as const

export function KpiCard({ tone, label, value, icon }: { tone: keyof typeof tones; label: string; value: ReactNode; icon?: ReactNode }) {
  return (
    <div className={`flex items-start justify-between gap-2 rounded-xl p-4 shadow-xs ${tones[tone]}`}>
      <div>
        <p className="text-sm font-medium">{label}</p>
        <p className="mt-1 text-3xl font-bold">{value}</p>
      </div>
      {icon && <span aria-hidden="true">{icon}</span>}
    </div>
  )
}
