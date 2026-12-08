import { Droplets, Monitor, Package, Truck, Wrench, Zap } from 'lucide-react'

/** Category icon for asset cards and detail header. */
export function CategoryIcon({ name, isTool, className = 'size-5' }: { name: string; isTool?: boolean; className?: string }) {
  const lower = name.toLowerCase()
  if (isTool || lower.includes('alat') || lower.includes('tool')) return <Wrench className={className} aria-hidden="true" />
  if (lower.includes('genset') || lower.includes('listrik') || lower.includes('panel')) return <Zap className={className} aria-hidden="true" />
  if (lower.includes('pompa') || lower.includes('air') || lower.includes('pipa')) return <Droplets className={className} aria-hidden="true" />
  if (lower.includes('kendaraan') || lower.includes('forklift') || lower.includes('truk') || lower.includes('mobil')) {
    return <Truck className={className} aria-hidden="true" />
  }
  if (lower.includes('elektronik') || lower.includes('komputer') || lower.includes('server') || lower.includes('printer') || lower.includes('it')) {
    return <Monitor className={className} aria-hidden="true" />
  }
  return <Package className={className} aria-hidden="true" />
}
