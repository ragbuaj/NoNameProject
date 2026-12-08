import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"
import { Slot } from "radix-ui"

const buttonVariants = cva(
  "inline-flex shrink-0 items-center justify-center gap-2 rounded-[11px] text-[13px] font-semibold whitespace-nowrap transition-colors outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary disabled:pointer-events-none disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  {
    variants: {
      variant: {
        default:
          "bg-primary font-bold text-primary-foreground shadow-[0_2px_6px_rgba(14,23,42,0.08)] hover:bg-primary-hover disabled:bg-soft-surface disabled:text-ink-muted disabled:opacity-100 disabled:shadow-none",
        destructive:
          "bg-destructive font-bold text-white hover:bg-destructive/90 focus-visible:ring-destructive/20 dark:bg-destructive/60 dark:focus-visible:ring-destructive/40",
        dangerOutline:
          "border border-danger-outline bg-surface font-bold text-destructive hover:bg-tone-danger-bg focus-visible:ring-destructive/20",
        outline:
          "border border-border bg-surface text-ink hover:bg-canvas dark:border-input dark:bg-input/30 dark:hover:bg-input/50",
        secondary:
          "border border-border bg-surface text-ink hover:bg-canvas",
        soft:
          "bg-cobalt-tint font-bold text-primary hover:bg-cobalt-tint/80",
        ghost:
          "text-ink-secondary hover:bg-canvas hover:text-ink dark:hover:bg-accent/50",
        link: "text-primary underline-offset-4 hover:underline",
      },
      size: {
        default: "h-[42px] px-[18px] py-2 has-[>svg]:px-4",
        xs: "h-7 gap-1 rounded-[9px] px-2 text-xs has-[>svg]:px-1.5 [&_svg:not([class*='size-'])]:size-3",
        sm: "h-9 gap-1.5 rounded-[10px] px-3 text-[13px] has-[>svg]:px-2.5",
        lg: "h-11 rounded-[11px] px-6 text-sm has-[>svg]:px-4",
        icon: "size-11 rounded-[14px]",
        "icon-xs": "size-7 rounded-[9px] [&_svg:not([class*='size-'])]:size-3",
        "icon-sm": "size-8 rounded-[10px]",
        "icon-lg": "size-11 rounded-[14px]",
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  }
)

function Button({
  className,
  variant = "default",
  size = "default",
  asChild = false,
  ...props
}: React.ComponentProps<"button"> &
  VariantProps<typeof buttonVariants> & {
    asChild?: boolean
  }) {
  const Comp = asChild ? Slot.Root : "button"

  return (
    <Comp
      data-slot="button"
      data-variant={variant}
      data-size={size}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  )
}

export { Button, buttonVariants }
