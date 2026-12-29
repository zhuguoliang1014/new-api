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
  Pause,
  Play,
  Snowflake,
} from 'lucide-react'
import { useId, useLayoutEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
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

interface SubscriptionRowProps {
  record: UserSubscriptionRecord
  order?: number
  onMove: (offset: number) => void
  moveDownDisabled: boolean
  nowSec: number
  freezeMode: FreezeMode
  freezeCards: number
  busy: boolean
  confirming: boolean
  onConfirmChange: (id: number | null) => void
  onFreeze: (input: {
    id: number
    frozen: boolean
    useFreezeCard?: boolean
  }) => void
}

export function SubscriptionRow(props: SubscriptionRowProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { record, nowSec, order, busy, freezeMode } = props
  const planTitle = record.plan_title || record.plan?.title || t('Subscription')
  const subscription = record.subscription
  const {
    id,
    end_time: endTime,
    amount_used: used,
    amount_total: total,
  } = subscription
  const {
    attributes,
    listeners,
    setNodeRef,
    setActivatorNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id, disabled: !order || busy || props.confirming })
  const actionRef = useRef<HTMLButtonElement>(null)
  const confirmationId = useId()
  const confirmationRef = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    if (!props.confirming) return
    // The last row can sit directly above the fixed billing controls.
    const panel = confirmationRef.current
    panel?.focus({ preventScroll: true })
    panel?.scrollIntoView?.({ block: 'nearest' })
  }, [props.confirming])
  const status = getWalletSubscriptionStatus(subscription, nowSec)
  if (status !== 'active' && status !== 'frozen') return null
  const frozen = status === 'frozen'
  const date = frozen ? subscription.frozen_at : endTime
  const remainingDays = Math.max(
    0,
    Math.ceil(
      (endTime - ((frozen && subscription.frozen_at) || nowSec)) / 86400
    )
  )
  const nextReset = subscription.next_reset_time ?? 0
  const usagePercent = subscriptionUsagePercent(subscription)
  const requiresCard = !frozen && freezeMode === 'card'
  const confirming = requiresCard && props.confirming
  let actionLabel = t('Freeze subscription')
  if (frozen) actionLabel = t('Resume subscription')
  else if (freezeMode === 'free') actionLabel = t('Freeze for free')
  else if (requiresCard) actionLabel = t('Freeze with 1 card')

  const cancel = () => {
    props.onConfirmChange(null)
    actionRef.current?.focus()
  }

  return (
    <div
      role='listitem'
      ref={setNodeRef}
      style={{ transform: CSS.Transform.toString(transform), transition }}
      className={cn(
        'bg-card text-card-foreground relative flex min-w-0 flex-col gap-3 rounded-xl border px-4 pt-4 pb-2.5 sm:px-5',
        isDragging && 'ring-primary/30 z-10 shadow-lg ring-2',
        confirming && 'border-primary/40'
      )}
    >
      <div className='flex flex-wrap items-start justify-between gap-x-3 gap-y-2'>
        <div className='flex min-w-0 flex-1 basis-36 flex-col gap-1.5'>
          <div className='flex min-w-0 items-start gap-2'>
            {order && (
              <Badge
                variant='secondary'
                className='bg-primary/10 text-secondary-foreground h-6 min-w-6 rounded-md px-1.5 font-semibold tabular-nums'
              >
                {formatNumber(order, locale)}
              </Badge>
            )}
            {frozen && (
              <Pause
                className='text-muted-foreground mt-1 size-4 shrink-0'
                aria-hidden='true'
              />
            )}
            <h3 className='min-w-0 text-base leading-6 font-semibold [overflow-wrap:anywhere] break-words'>
              {planTitle}
            </h3>
          </div>
          <div className='text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs leading-5 tabular-nums'>
            {date ? (
              <span className='inline-flex items-center gap-1.5'>
                <CalendarClock aria-hidden='true' className='size-3.5' />
                {frozen ? t('Frozen since') : t('Expires at')}{' '}
                {new Date(date * 1000).toLocaleDateString(locale)}
              </span>
            ) : null}
            <span
              className={cn(
                !frozen &&
                  remainingDays <= 3 &&
                  'text-foreground bg-warning/15 rounded px-1.5 font-medium'
              )}
            >
              {t('{{count}} days remaining', { count: remainingDays })}
            </span>
          </div>
        </div>
        <div className='ml-auto flex max-w-full flex-col items-end gap-0.5 text-right'>
          {total > 0 && (
            <span className='text-muted-foreground text-xs'>
              {t('Quota left')}
            </span>
          )}
          <strong className='max-w-full text-xl leading-7 font-semibold tracking-tight [overflow-wrap:anywhere] tabular-nums sm:text-2xl'>
            {total > 0
              ? formatQuota(Math.max(0, total - used))
              : t('Unlimited')}
          </strong>
        </div>
      </div>
      {total > 0 && (
        <div
          data-slot='subscription-usage'
          className='flex min-w-0 flex-col gap-1.5'
        >
          <Progress
            value={usagePercent}
            aria-label={t('Used Quota')}
            className={cn(
              'gap-0 [&_[data-slot=progress-track]]:h-1.5',
              frozen &&
                '[&_[data-slot=progress-indicator]]:bg-muted-foreground/60',
              !frozen &&
                usagePercent >= 90 &&
                '[&_[data-slot=progress-indicator]]:bg-warning'
            )}
          />
          <div className='text-muted-foreground flex flex-wrap justify-between gap-x-3 gap-y-1 text-xs leading-5 tabular-nums'>
            <span>
              {t('Used {{used}} of {{total}} ({{percent}}%)', {
                used: formatQuota(used),
                total: formatQuota(total),
                percent: formatNumber(usagePercent, locale),
              })}
            </span>
            {!frozen && nextReset > nowSec && nextReset < endTime && (
              <span>
                {t('Next reset')}{' '}
                {new Date(nextReset * 1000).toLocaleString(locale, {
                  month: 'short',
                  day: 'numeric',
                  hour: '2-digit',
                  minute: '2-digit',
                })}
              </span>
            )}
          </div>
        </div>
      )}
      <SubscriptionAllowedGroups
        groups={record.allowed_groups ?? record.plan?.allowed_groups}
        className='text-muted-foreground'
      />
      <div
        data-slot='subscription-row-actions'
        className='border-border/60 flex min-w-0 flex-wrap items-center justify-between gap-2 border-t pt-2'
      >
        {order && (
          <div
            data-slot='subscription-order-controls'
            className='text-muted-foreground -ml-2 flex shrink-0 items-center'
          >
            <Button
              variant='ghost'
              size='icon-lg'
              aria-label={t('Move {{title}} up', { title: planTitle })}
              disabled={busy || order === 1 || confirming}
              onClick={() => props.onMove(-1)}
            >
              <ArrowUp aria-hidden='true' />
            </Button>
            <Button
              {...attributes}
              {...listeners}
              ref={setActivatorNodeRef}
              variant='ghost'
              size='icon-lg'
              className='cursor-grab touch-none active:cursor-grabbing'
              aria-label={t('Drag to reorder')}
              disabled={busy || confirming}
            >
              <GripVertical aria-hidden='true' />
            </Button>
            <Button
              variant='ghost'
              size='icon-lg'
              aria-label={t('Move {{title}} down', { title: planTitle })}
              disabled={busy || props.moveDownDisabled || confirming}
              onClick={() => props.onMove(1)}
            >
              <ArrowDown aria-hidden='true' />
            </Button>
          </div>
        )}
        <Button
          ref={actionRef}
          variant={frozen ? 'default' : 'outline'}
          size='sm'
          className={cn(
            'ml-auto h-auto min-h-9 max-w-full min-w-0 shrink gap-1.5 rounded-lg px-3 py-2 whitespace-normal',
            frozen && 'bg-foreground text-background hover:bg-foreground/90'
          )}
          aria-label={
            frozen
              ? t('Resume {{plan}}', { plan: planTitle })
              : t('Freeze {{plan}}', { plan: planTitle })
          }
          aria-description={actionLabel}
          aria-expanded={requiresCard ? confirming : undefined}
          aria-controls={confirming ? confirmationId : undefined}
          disabled={busy || (!frozen && freezeMode === 'unavailable')}
          onClick={() => {
            if (requiresCard) props.onConfirmChange(confirming ? null : id)
            else props.onFreeze({ id, frozen: !frozen })
          }}
        >
          {frozen ? (
            <Play aria-hidden='true' data-icon='inline-start' />
          ) : (
            <Snowflake aria-hidden='true' data-icon='inline-start' />
          )}
          {actionLabel}
        </Button>
      </div>
      {confirming && (
        <Alert
          ref={confirmationRef}
          role='group'
          tabIndex={-1}
          aria-describedby={`${confirmationId}-description`}
          id={confirmationId}
          aria-labelledby={`${confirmationId}-title`}
          className='bg-muted/60 flex scroll-mb-4 flex-col gap-2 border-0 p-3 outline-none'
          onKeyDown={(event) => {
            if (event.key === 'Escape' && !busy) {
              event.stopPropagation()
              cancel()
            }
          }}
        >
          <AlertTitle id={`${confirmationId}-title`}>
            {t('Use a freeze card?')}
          </AlertTitle>
          <AlertDescription
            id={`${confirmationId}-description`}
            className='text-xs leading-5'
          >
            {t(
              'Freezing this subscription will use 1 freeze card. You have {{count}} remaining. The card will not be returned when you resume.',
              { count: formatNumber(props.freezeCards, locale) }
            )}
          </AlertDescription>
          <div className='flex flex-wrap justify-end gap-2'>
            <Button variant='ghost' disabled={busy} onClick={cancel}>
              {t('Cancel')}
            </Button>
            <Button
              className='bg-foreground text-background hover:bg-foreground/90'
              disabled={busy}
              onClick={() =>
                props.onFreeze({ id, frozen: true, useFreezeCard: true })
              }
            >
              {t('Use 1 card and freeze')}
            </Button>
          </div>
        </Alert>
      )}
    </div>
  )
}
