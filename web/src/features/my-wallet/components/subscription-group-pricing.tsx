import { useTranslation } from 'react-i18next'

import { DEFAULT_SUBSCRIPTION_GROUP } from '@/features/subscriptions/constants'
import type { SubscriptionPlan } from '@/features/subscriptions/types'
import { toIntlLocale } from '@/i18n/languages'
import { cn } from '@/lib/utils'

export function SubscriptionGroupPricing(props: {
  plan?: SubscriptionPlan
  className?: string
}) {
  const { t, i18n } = useTranslation()
  const groups = props.plan?.allowed_groups ?? [DEFAULT_SUBSCRIPTION_GROUP]
  const rules = props.plan?.group_billing_rules
  const hasWalletPricing = groups.some((group) => rules?.[group] === 'wallet')

  if (!hasWalletPricing) {
    return (
      <p
        className={cn(
          'text-muted-foreground text-xs break-words',
          props.className
        )}
      >
        {t('Subscription groups: {{groups}}', { groups: groups.join('、') })}
      </p>
    )
  }

  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const ratio = new Intl.NumberFormat(locale, {
    maximumFractionDigits: 6,
  }).format(props.plan?.billing_ratio ?? 1)

  return (
    <div className={cn('text-muted-foreground text-xs', props.className)}>
      <dl className='space-y-1.5' aria-label={t('Subscription group pricing')}>
        {groups.map((group) => (
          <div
            key={group}
            className='flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5'
          >
            <dt className='min-w-0 break-words'>{group}</dt>
            <dd className='shrink-0 font-medium'>
              {rules?.[group] === 'wallet'
                ? t('Same price as wallet')
                : t('Plan quota ×{{ratio}}', { ratio })}
            </dd>
          </div>
        ))}
      </dl>
      <p className='mt-1.5 text-[11px] leading-relaxed'>
        {t(
          'Wallet-priced groups use your special price when available and convert the charge to subscription quota.'
        )}
      </p>
    </div>
  )
}
