/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useSortable } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import {
  ArrowDown,
  ArrowUp,
  CalendarClock,
  GripVertical,
  Layers,
  Play,
  Snowflake,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { SubscriptionAllowedGroups } from '@/features/subscriptions/components/subscription-allowed-groups'
import {
  getWalletSubscriptionStatus,
  subscriptionUsagePercent,
} from '@/features/subscriptions/lib/availability'
import type { UserSubscriptionRecord } from '@/features/subscriptions/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber, formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'

export type FreezeMode = 'free' | 'card' | 'unavailable'

export function SubscriptionRow({
  record,
  planTitle,
  draggable,
  nowSec,
  freezeMode,
  freezePending,
  onFreeze,
  order,
  onMove,
  moveUpDisabled,
  moveDownDisabled,
}: {
  record: UserSubscriptionRecord
  planTitle: string
  draggable: boolean
  order?: number
  onMove?: (offset: number) => void
  moveUpDisabled?: boolean
  moveDownDisabled?: boolean
  nowSec: number
  freezeMode: FreezeMode
  freezePending: boolean
  onFreeze: (id: number, frozen: boolean) => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const subscription = record.subscription
  const id = subscription.id
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id, disabled: !draggable || freezePending })
  const status = getWalletSubscriptionStatus(subscription, nowSec)
  const isActive = status === 'active'
  const isFrozen = status === 'frozen'
  let statusVariant: 'success' | 'info' | 'neutral' = 'neutral'
  let statusLabel = t('Expired')
  let endLabel = t('Expired at')
  if (isFrozen) {
    statusVariant = 'info'
    statusLabel = t('Frozen')
    endLabel = t('Frozen since')
  } else if (isActive) {
    statusVariant = 'success'
    statusLabel = t('Active')
    endLabel = t('Until')
  } else if (status === 'exhausted') {
    statusLabel = t('Exhausted')
    endLabel = t('Until')
  } else if (status === 'cancelled') {
    statusLabel = t('Cancelled')
    endLabel = t('Cancelled at')
  }
  const totalAmount = Number(subscription.amount_total || 0)
  const usedAmount = Number(subscription.amount_used || 0)
  const remainingAmount =
    totalAmount > 0 ? Math.max(0, totalAmount - usedAmount) : 0
  const usagePercent = subscriptionUsagePercent(subscription)
  const remainingDays = Math.max(
    0,
    Math.ceil(
      ((subscription.end_time || 0) -
        (isFrozen ? subscription.frozen_at || nowSec : nowSec)) /
        86400
    )
  )

  let actionLabel = t('Freeze subscription')
  if (isFrozen) actionLabel = t('Resume subscription')
  else if (freezeMode === 'free') actionLabel = t('Freeze for free')
  else if (freezeMode === 'card') actionLabel = t('Freeze with 1 card')

  const title = planTitle || t('Subscription')
  const date = isFrozen ? subscription.frozen_at : subscription.end_time
  return (
    <div
      ref={setNodeRef}
      role='listitem'
      style={{ transform: CSS.Transform.toString(transform), transition }}
      className={cn(
        'bg-card relative min-w-0 rounded-xl border p-4 shadow-xs sm:p-5',
        isFrozen && 'border-blue-200 dark:border-blue-900',
        isDragging && 'ring-primary/40 z-10 shadow-lg ring-1'
      )}
    >
      <div className='flex min-w-0 items-start gap-2'>
        {draggable && order !== undefined && (
          <Badge
            variant='secondary'
            className='size-6 rounded-md p-0 tabular-nums'
          >
            {formatNumber(order, locale)}
          </Badge>
        )}
        <h4 className='min-w-0 flex-1 text-base leading-snug font-semibold break-words'>
          {title}
        </h4>
        <StatusBadge
          label={statusLabel}
          variant={statusVariant}
          copyable={false}
          showDot={isActive}
          icon={isFrozen ? Snowflake : undefined}
          className={cn(
            'h-6 shrink-0 gap-1.5 px-2.5 text-xs',
            isActive &&
              'bg-emerald-50 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-200',
            isFrozen &&
              'bg-blue-50 text-blue-800 dark:bg-blue-950 dark:text-blue-200'
          )}
        />
      </div>
      <SubscriptionAllowedGroups
        groups={record.allowed_groups ?? record.plan?.allowed_groups}
        className='text-muted-foreground mt-2'
      />
      {totalAmount > 0 ? (
        <div data-slot='subscription-usage' className='mt-4 min-w-0 space-y-2'>
          <div className='flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 tabular-nums'>
            <span className='flex min-w-0 flex-wrap items-baseline gap-x-2 text-sm'>
              {t('Remaining')}
              <strong className='text-xl font-semibold break-words'>
                {formatQuota(remainingAmount)}
              </strong>
            </span>
            <span className='text-muted-foreground text-xs break-words'>
              {t('Used {{used}} of {{total}} ({{percent}}%)', {
                used: formatQuota(usedAmount),
                total: formatQuota(totalAmount),
                percent: formatNumber(usagePercent, locale),
              })}
            </span>
          </div>
          <Progress
            value={usagePercent}
            aria-label={t('Used Quota')}
            className={cn(
              'gap-0 [&_[data-slot=progress-track]]:h-2',
              isFrozen && '[&_[data-slot=progress-indicator]]:bg-blue-400',
              isActive &&
                usagePercent >= 90 &&
                '[&_[data-slot=progress-indicator]]:bg-amber-500'
            )}
          />
        </div>
      ) : (
        <div className='mt-4 flex items-center gap-1.5 text-sm font-semibold'>
          <Layers className='size-4' aria-hidden='true' />
          {t('Unlimited')}
        </div>
      )}
      <div
        data-slot='subscription-row-actions'
        className='mt-4 flex min-w-0 flex-wrap items-center justify-between gap-3'
      >
        <div
          className={cn(
            'text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 text-xs tabular-nums',
            draggable && 'w-full border-b pb-3'
          )}
        >
          <span className='inline-flex items-center gap-1.5'>
            <CalendarClock className='size-3.5' aria-hidden='true' />
            {endLabel}{' '}
            {date ? new Date(date * 1000).toLocaleDateString(locale) : '—'}
          </span>
          {(isActive || isFrozen) && (
            <span className='text-foreground font-medium'>
              {t('{{count}} days remaining', { count: remainingDays })}
            </span>
          )}
        </div>
        {draggable && (
          <div
            data-slot='subscription-order-controls'
            className='flex shrink-0 items-center gap-1'
          >
            <Button
              type='button'
              variant='ghost'
              size='icon'
              className='size-10'
              aria-label={t('Move {{title}} up', {
                title,
              })}
              disabled={moveUpDisabled}
              onClick={() => onMove?.(-1)}
            >
              <ArrowUp className='size-4' aria-hidden='true' />
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='icon'
              className='text-muted-foreground size-10 cursor-grab touch-none active:cursor-grabbing'
              aria-label={t('Drag to reorder')}
              disabled={freezePending}
              {...attributes}
              {...listeners}
            >
              <GripVertical className='size-4' aria-hidden='true' />
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='icon'
              className='size-10'
              aria-label={t('Move {{title}} down', {
                title,
              })}
              disabled={moveDownDisabled}
              onClick={() => onMove?.(1)}
            >
              <ArrowDown className='size-4' aria-hidden='true' />
            </Button>
          </div>
        )}

        {isActive || isFrozen ? (
          <div
            className={cn(
              'ml-auto flex min-w-0 justify-end',
              !draggable && 'w-full sm:w-auto'
            )}
          >
            <Button
              type='button'
              size='sm'
              className='h-auto min-h-10 w-full max-w-full min-w-0 shrink gap-2 rounded-lg bg-blue-600 px-4 py-2 text-sm font-semibold whitespace-normal text-white hover:bg-blue-700'
              disabled={
                freezePending || (!isFrozen && freezeMode === 'unavailable')
              }
              aria-label={
                isFrozen
                  ? t('Resume {{plan}}', {
                      plan: title,
                    })
                  : t('Freeze {{plan}}', {
                      plan: title,
                    })
              }
              aria-description={actionLabel}
              aria-busy={freezePending}
              onClick={() => onFreeze(id, !isFrozen)}
            >
              {isFrozen ? (
                <Play className='size-3.5' aria-hidden='true' />
              ) : (
                <Snowflake className='size-3.5' aria-hidden='true' />
              )}
              <span className='min-w-0 break-words'>{actionLabel}</span>
            </Button>
          </div>
        ) : null}
      </div>
    </div>
  )
}
