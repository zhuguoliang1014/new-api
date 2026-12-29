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
import { useTranslation } from 'react-i18next'

import { Progress } from '@/components/ui/progress'
import { subscriptionUsagePercent } from '@/features/subscriptions/lib/availability'
import type { UserSubscriptionRecord } from '@/features/subscriptions/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber, formatQuota } from '@/lib/format'

export function WalletSubscriptionList(props: {
  records: UserSubscriptionRecord[]
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)

  if (props.records.length === 0) {
    return (
      <p className='text-muted-foreground px-3 pb-4 text-[11px]'>
        {t('No available subscriptions')}
      </p>
    )
  }

  return (
    <ul
      aria-label={t('My Subscriptions')}
      className='max-h-64 divide-y overflow-y-auto px-3'
    >
      {props.records.map((record) => {
        const subscription = record.subscription
        const title =
          record.plan_title || record.plan?.title || t('Subscription')
        const total = Math.max(0, Number(subscription.amount_total) || 0)
        const used = Math.max(0, Number(subscription.amount_used) || 0)
        const remaining = Math.max(0, total - used)
        const percent = subscriptionUsagePercent(subscription)

        return (
          <li
            key={subscription.id}
            className='flex min-w-0 flex-col gap-2 py-2.5 first:pt-0'
          >
            <div className='flex min-w-0 items-start justify-between gap-3'>
              <span className='min-w-0 text-xs font-medium break-words'>
                {title}
              </span>
              <span className='text-muted-foreground shrink-0 pt-0.5 text-[11px] tabular-nums'>
                {total > 0
                  ? `${formatNumber(percent, locale)}%`
                  : t('Unlimited')}
              </span>
            </div>
            {total > 0 && (
              <Progress
                value={percent}
                aria-label={title}
                className='gap-0 [&_[data-slot=progress-track]]:h-1'
              />
            )}
            <div className='flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[11px] tabular-nums'>
              <span className='text-muted-foreground'>
                {t('Used:')} {formatQuota(used)}
                {total > 0 && ` / ${formatQuota(total)}`}
              </span>
              <span className='font-medium'>
                {t('Remaining')}{' '}
                {total > 0 ? formatQuota(remaining) : t('Unlimited')}
              </span>
            </div>
            <p className='text-muted-foreground text-[10px] leading-4'>
              {t('Until')}{' '}
              {new Date(subscription.end_time * 1000).toLocaleDateString(
                locale,
                { year: 'numeric', month: 'short', day: 'numeric' }
              )}
            </p>
          </li>
        )
      })}
    </ul>
  )
}
