import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'
import { formatCnyCurrencyAmount } from '@/lib/currency'

import { getPromotionQuote } from '../lib/promotion'
import { getPlanSalesState, isValidSubscriptionQuantity } from '../lib/sales'
import type { PlanRecord } from '../types'
import { usePromotionClock } from './use-promotion-clock'

export function useSubscriptionCheckout(
  record: PlanRecord | null,
  open: boolean
) {
  const { i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const now = usePromotionClock(!!record?.plan.discount_ends_at)
  const plan = record ? getPromotionQuote(record, now).plan : undefined
  const sales = getPlanSalesState(record)
  const [input, setInput] = useState('1')
  useEffect(() => {
    setInput('1')
  }, [open, plan?.id])

  // Older catalogs only support single-copy checkout.
  const max = record?.max_order_quantity ?? 1
  const single = max <= 1
  const value = single ? '1' : input
  const valid = isValidSubscriptionQuantity(value, max)
  const quantity = valid ? Number(value) : 0
  const unitCny = plan?.price_cny ?? 0
  const totalCny = (Math.round(unitCny * 100) * quantity) / 100
  const formatPrice = (cny: number, units: number) => {
    if (unitCny <= 0) {
      return `$${((plan?.price_amount ?? 0) * units).toFixed(2)}`
    }
    return formatCnyCurrencyAmount(cny, {
      digitsLarge: 2,
      digitsSmall: 2,
      abbreviate: false,
      locale,
    })
  }
  return {
    plan,
    sales,
    single,
    value,
    setInput,
    max,
    quantity,
    valid,
    unitCny,
    totalCny,
    unitLabel: formatPrice(unitCny, 1),
    totalLabel: valid ? formatPrice(totalCny, quantity) : '—',
    request: { plan_id: plan?.id ?? 0, ...(quantity > 1 ? { quantity } : {}) },
  }
}
