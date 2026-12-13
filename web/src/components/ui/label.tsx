"use client"

import * as React from "react"
import { cn } from "cn"
import { Label as LabelPrimitive } from "radix-ui"

import { useT } from "@/i18n"

function Label({
  className,
  ...props
}: React.ComponentProps<typeof LabelPrimitive.Root>) {
  return (
    <LabelPrimitive.Root
      data-slot="label"
      className={cn(
        "flex items-center gap-1.5 text-sm leading-none font-medium select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:opacity-50 peer-disabled:cursor-not-allowed peer-disabled:opacity-50",
        className
      )}
      {...props}
    />
  )
}

/** Visual required (*) or optional ((opsional)/(optional)) marker inside a Label. */
function FieldRequirement({ required }: { required?: boolean }) {
  const { l } = useT()
  if (required) {
    return (
      <span className="text-destructive" aria-hidden="true">
        *
      </span>
    )
  }
  return (
    <span className="text-xs font-normal text-muted-foreground" aria-hidden="true">
      ({l('opsional', 'optional')})
    </span>
  )
}

export { FieldRequirement, Label }
