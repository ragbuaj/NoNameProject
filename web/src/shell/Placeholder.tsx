import { Construction } from 'lucide-react'

import { Card, CardContent } from '@/components/ui/card'

/** Stands in for a module that is not built yet. It promises nothing about what the module will do. */
export function Placeholder({ name }: { name: string }) {
  return (
    <Card className="mx-auto max-w-md">
      <CardContent className="flex flex-col items-center gap-3 py-8 text-center">
        <Construction className="size-8 text-muted-foreground" aria-hidden="true" />
        <p className="font-medium">{name} belum tersedia</p>
        <p className="text-sm text-muted-foreground">Modul ini belum dibangun. Menu ini sudah ada supaya kerangka aplikasi lengkap; isinya menyusul bersama modulnya.</p>
      </CardContent>
    </Card>
  )
}
