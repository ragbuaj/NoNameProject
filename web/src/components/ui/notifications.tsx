import * as React from 'react'
import { Bell, CheckCheck } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'

export interface NotificationItem {
  id: string
  title: string
  description?: string
  timestamp: string
  read: boolean
}

export interface NotificationBellProps {
  items: readonly NotificationItem[]
  onSelect?: (item: NotificationItem) => void
  onMarkRead?: (id: string) => void
  onMarkAllRead?: () => void
  className?: string
  ariaLabel?: string
}

export function NotificationBell({
  items,
  onSelect,
  onMarkRead,
  onMarkAllRead,
  className,
  ariaLabel,
}: NotificationBellProps) {
  const { t } = useT()
  const resolvedAriaLabel = ariaLabel ?? t('common.notifications')
  const [open, setOpen] = React.useState(false)
  const [tab, setTab] = React.useState<'all' | 'unread'>('all')

  const unreadItems = React.useMemo(
    () => items.filter((item) => !item.read),
    [items]
  )
  const unreadCount = unreadItems.length

  const renderList = (list: readonly NotificationItem[], emptyLabel: string) =>
    list.length === 0 ? (
      <div className="px-4 py-8 text-center text-xs text-muted-foreground">
        {emptyLabel}
      </div>
    ) : (
      <ul className="m-0 max-h-[300px] list-none overflow-y-auto p-0">
        {list.map((item) => (
          <li
            key={item.id}
            className="border-b border-[var(--border-subtle)] last:border-b-0"
          >
            <button
              type="button"
              onClick={() => {
                if (!item.read) onMarkRead?.(item.id)
                onSelect?.(item)
                setOpen(false)
              }}
              className={cn(
                'flex w-full cursor-pointer items-start gap-2.5 px-3.5 py-2.5 text-left text-[13px] transition-colors hover:bg-muted',
                !item.read && 'bg-[#F6F9FD]'
              )}
            >
              <span
                aria-hidden="true"
                className={cn(
                  'mt-1.5 size-2 shrink-0 rounded-full',
                  !item.read ? 'bg-primary' : 'bg-transparent'
                )}
              />
              <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                <span className="font-medium text-foreground">
                  {item.title}
                </span>
                {item.description && (
                  <span className="line-clamp-2 text-xs text-muted-foreground">
                    {item.description}
                  </span>
                )}
                <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
                  {item.timestamp}
                </span>
              </span>
            </button>
          </li>
        ))}
      </ul>
    )

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          size="icon"
          aria-label={
            unreadCount > 0
              ? t('notifications.unreadAria', { label: resolvedAriaLabel, count: unreadCount })
              : resolvedAriaLabel
          }
          className={cn(
            'relative text-muted-foreground hover:text-foreground',
            open && 'border-[var(--accent-border)] bg-accent text-primary',
            className
          )}
        >
          <Bell className="size-4" aria-hidden="true" />
          {unreadCount > 0 && (
            <span
              aria-hidden="true"
              className="absolute -top-1.5 -right-1.5 inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-[var(--status-danger-fg)] px-1 font-mono text-[11px] font-semibold leading-none text-white tabular-nums"
            >
              {unreadCount > 99 ? '99+' : unreadCount}
            </span>
          )}
        </Button>
      </PopoverTrigger>

      <PopoverContent
        align="end"
        aria-label={t('notifications.listAria')}
        className="w-[368px] max-w-[calc(100vw-24px)] overflow-hidden p-0"
      >
        <div className="flex items-center justify-between gap-2 border-b border-[var(--border-subtle)] px-3.5 py-2.5">
          <span className="text-[13px] font-semibold text-foreground">
            {t('common.notifications')}
          </span>
          {onMarkAllRead && unreadCount > 0 && (
            <Button
              type="button"
              variant="ghost"
              size="xs"
              onClick={onMarkAllRead}
              className="h-auto px-1.5 py-0.5 text-xs font-medium text-primary hover:bg-accent hover:text-primary"
            >
              <CheckCheck className="size-3.5" aria-hidden="true" />
              {t('notifications.markAllRead')}
            </Button>
          )}
        </div>

        <Tabs
          value={tab}
          onValueChange={(next) => setTab(next === 'unread' ? 'unread' : 'all')}
          className="gap-0"
        >
          <div className="border-b border-[var(--border-subtle)] bg-muted px-3.5 py-2">
            <TabsList aria-label={t('notifications.filterAria')} className="h-auto min-h-8 bg-transparent p-0">
              <TabsTrigger value="all" className="px-2.5 py-1 text-xs">
                {t('notifications.all', { count: items.length })}
              </TabsTrigger>
              <TabsTrigger value="unread" className="px-2.5 py-1 text-xs">
                {t('notifications.unread', { count: unreadCount })}
              </TabsTrigger>
            </TabsList>
          </div>

          <TabsContent value="all" className="pt-0">
            {renderList(items, t('notifications.emptyAll'))}
          </TabsContent>
          <TabsContent value="unread" className="pt-0">
            {renderList(unreadItems, t('notifications.emptyUnread'))}
          </TabsContent>
        </Tabs>
      </PopoverContent>
    </Popover>
  )
}
