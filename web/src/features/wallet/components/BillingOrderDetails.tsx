import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { Label } from '@/components/ui/label'
import { toIntlLocale } from '@/i18n/languages'
import { formatCurrencyFromUSD } from '@/lib/currency'
import { formatNumber } from '@/lib/format'

import type { TopupRecord } from '../types'

export function BillingOrderTitle(props: { record: TopupRecord }) {
  const { t } = useTranslation()
  const record = props.record
  const title =
    record.order_title?.trim() ||
    (record.order_type === 'subscription'
      ? t('Subscription')
      : t('Quota Top-up'))
  const quantity = record.subscription_quantity ?? 1
  return (
    <div className='flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm font-medium'>
      <span className='line-clamp-2 min-w-0 wrap-break-word' title={title}>
        {title}
      </span>
      {quantity > 1 && (
        <StatusBadge
          variant='info'
          className='shrink-0 bg-sky-50 text-xs text-sky-800 tabular-nums dark:bg-sky-950 dark:text-sky-200'
          label={t('{{quantity}} copies', { quantity: formatNumber(quantity) })}
          copyable={false}
        />
      )}
    </div>
  )
}

export function BillingOrderQuota(props: {
  record: TopupRecord
  label: string
  bonusUSD?: number
}) {
  const { t, i18n } = useTranslation()
  const record = props.record
  const quantity = record.subscription_quantity ?? 1
  const unit = record.subscription_unit_amount
  const isCrypto = record.payment_provider === 'chain_usdt'
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const options = {
    digitsLarge: isCrypto ? 6 : 2,
    digitsSmall: isCrypto ? 6 : 2,
    minimumNonZero: isCrypto ? 0.000001 : undefined,
    abbreviate: false,
    locale,
  }
  let quota = formatCurrencyFromUSD(record.amount, options)
  if (unit === 0) {
    quota = t('Unlimited')
  } else if (
    record.order_type === 'subscription' &&
    unit == null &&
    record.amount === 0
  ) {
    quota = t('Unavailable')
  }
  return (
    <div className='space-y-1'>
      <Label className='text-muted-foreground text-xs'>
        {quantity > 1 ? t('Total Quota') : props.label}
      </Label>
      <div className='text-sm font-semibold tabular-nums'>
        {quota}
        {quantity > 1 && unit != null && unit > 0 && (
          <p className='text-muted-foreground text-xs font-normal'>
            {formatCurrencyFromUSD(unit, options)} ×{' '}
            {formatNumber(quantity, locale)}
          </p>
        )}
        {!!props.bonusUSD && (
          <p className='text-success text-xs'>
            {t('Recharge bonus')} +
            {formatCurrencyFromUSD(props.bonusUSD, {
              digitsLarge: 2,
              digitsSmall: 2,
              locale,
              abbreviate: false,
            })}
          </p>
        )}
      </div>
    </div>
  )
}
