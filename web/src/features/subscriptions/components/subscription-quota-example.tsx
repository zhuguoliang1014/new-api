import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'
import { formatCurrencyFromUSD } from '@/lib/currency'
import { useSystemConfigStore } from '@/stores/system-config-store'

import type { GroupBillingMode } from '../lib/group-billing'

export function SubscriptionQuotaExample(props: {
  mode: GroupBillingMode
  billingRatio: number
  quotaPerYuan?: number
}) {
  const { t, i18n } = useTranslation()
  useSystemConfigStore((state) => state.config.currency)
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const options = { locale, abbreviate: false, digitsSmall: 6 }

  if (props.mode === 'plan') {
    return t('At a model list price of $1, deduct {{quota}} from the plan.', {
      quota: formatCurrencyFromUSD(props.billingRatio, {
        ...options,
        digitsLarge: 6,
      }),
    })
  }

  if (
    props.quotaPerYuan == null ||
    !Number.isFinite(props.quotaPerYuan) ||
    props.quotaPerYuan <= 0
  ) {
    return null
  }

  return t('A wallet charge worth ¥1 uses about {{quota}} in plan quota.', {
    quota: formatCurrencyFromUSD(props.quotaPerYuan, options),
  })
}
