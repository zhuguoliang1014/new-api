import { CalendarClock, Layers } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { GroupBadge } from '@/components/group-badge'
import { Separator } from '@/components/ui/separator'
import {
  computeSubscriptionLotteryDraws,
  useLotteryOrderBonus,
} from '@/features/lottery/lib/lottery-bonus'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber, formatQuota } from '@/lib/format'

import type { useSubscriptionCheckout } from '../hooks/use-subscription-checkout'
import { formatDuration, formatResetPeriod } from '../lib'
import { FreezeCardGift } from './freeze-card-gift'
import { LotteryDrawGift } from './lottery-draw-gift'
import { SubscriptionAllowedGroups } from './subscription-allowed-groups'
import { SubscriptionQuantity } from './subscription-quantity'

export function SubscriptionOrderSummary(props: {
  checkout: ReturnType<typeof useSubscriptionCheckout>
  paying: boolean
  selectableGroups?: Record<string, unknown>
  priceDisplayOverride?: string | null
  showLotteryBonus?: boolean
}) {
  const { t, i18n } = useTranslation()
  const lotteryBonus = useLotteryOrderBonus()
  const { plan, quantity, sales, unitLabel, totalLabel } = props.checkout
  if (!plan) return null
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const reset = formatResetPeriod(plan, t)
  const showLotteryBonus =
    (props.showLotteryBonus ?? true) &&
    lotteryBonus.visible &&
    props.checkout.valid &&
    quantity > 0
  const bonusLotteryDraws = showLotteryBonus
    ? computeSubscriptionLotteryDraws(
        plan,
        quantity,
        lotteryBonus.rules,
        props.checkout.totalCny
      )
    : 0
  return (
    <>
      <div className='bg-muted/30 space-y-3 rounded-xl border p-3.5 sm:p-4'>
        <div className='flex flex-wrap items-center justify-between gap-x-4 gap-y-1.5'>
          <h3 className='text-base font-semibold wrap-anywhere'>
            {plan.title}
          </h3>
          <span className='text-muted-foreground flex items-center gap-1.5 text-xs'>
            <CalendarClock aria-hidden='true' className='size-3.5' />
            {formatDuration(plan, t)}
          </span>
        </div>
        <div className='flex flex-wrap items-center justify-between gap-1.5 text-sm'>
          <span className='text-muted-foreground inline-flex items-center gap-1.5'>
            <Layers className='size-3.5' aria-hidden='true' />
            {t('Quota per subscription')}
          </span>
          <span className='font-medium tabular-nums'>
            {plan.total_amount > 0
              ? formatQuota(plan.total_amount)
              : t('Unlimited')}
            {reset !== t('No Reset') && (
              <span className='text-muted-foreground text-xs'> · {reset}</span>
            )}
          </span>
        </div>
        {plan.upgrade_group && (
          <div className='flex items-center justify-between gap-2 text-sm'>
            <span className='text-muted-foreground'>{t('Upgrade Group')}</span>
            <GroupBadge group={plan.upgrade_group} />
          </div>
        )}
        <SubscriptionAllowedGroups
          groups={plan.allowed_groups}
          selectableGroups={props.selectableGroups}
          showInstructions
        />
        <Separator />
        {!props.checkout.single && !sales.unavailable && (
          <SubscriptionQuantity
            label={t('Purchase quantity')}
            value={props.checkout.value}
            max={props.checkout.max}
            onChange={props.checkout.setInput}
            disabled={props.paying}
            hint={t('{{price}} each', { price: unitLabel })}
          />
        )}
        {quantity > 1 && (
          <p className='text-muted-foreground text-xs leading-relaxed'>
            {t(
              'Each subscription starts immediately with its own quota and expiry date.'
            )}
          </p>
        )}
        <div
          aria-live='polite'
          aria-atomic='true'
          className='flex flex-wrap items-baseline justify-between gap-2'
        >
          <span className='text-sm font-medium'>{t('Amount Due')}</span>
          <div className='ml-auto flex flex-wrap items-baseline justify-end gap-x-2 tabular-nums'>
            {quantity > 1 && (
              <span className='text-muted-foreground text-xs'>
                {unitLabel} × {formatNumber(quantity, locale)}
              </span>
            )}
            <span className='text-primary text-xl font-bold tracking-tight'>
              {quantity === 1
                ? (props.priceDisplayOverride ?? totalLabel)
                : totalLabel}
            </span>
          </div>
        </div>
      </div>
      <FreezeCardGift count={(plan.freeze_cards ?? 0) * quantity} />
      <LotteryDrawGift count={bonusLotteryDraws} />
    </>
  )
}
