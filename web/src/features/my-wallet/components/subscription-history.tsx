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
import { CalendarClock } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePagination, useDataTable } from '@/components/data-table'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  getWalletSubscriptionStatus,
  subscriptionUsagePercent,
} from '@/features/subscriptions/lib/availability'
import type { UserSubscriptionRecord } from '@/features/subscriptions/types'
import { useMediaQuery } from '@/hooks/use-media-query'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber, formatQuota } from '@/lib/format'

interface SubscriptionHistoryProps {
  records: UserSubscriptionRecord[]
  busy: boolean
  nowSec: number
  onResume: (id: number) => void
}

export function SubscriptionHistory(props: SubscriptionHistoryProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const compact = useMediaQuery('(max-width: 639px)')
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: 10 })
  const { table } = useDataTable({
    data: props.records,
    columns: [],
    pagination,
    onPaginationChange: setPagination,
    autoResetPageIndex: false,
    ensurePageInRange: (pageCount) => {
      if (pageCount > 0 && pagination.pageIndex >= pageCount) {
        setPagination((previous) => ({ ...previous, pageIndex: pageCount - 1 }))
      }
    },
    columnVisibilityStorageKey: false,
    columnSizingStorageKey: false,
  })
  return (
    <>
      <div
        key={table.getState().pagination.pageIndex}
        className='min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 sm:px-6'
      >
        <ul aria-label={t('Subscription History')} className='divide-y'>
          {table.getRowModel().rows.map(({ original: record }) => {
            const sub = record.subscription
            const status = getWalletSubscriptionStatus(sub, props.nowSec)
            const nextReset = sub.next_reset_time ?? 0
            const hasReset =
              status === 'exhausted' &&
              nextReset > 0 &&
              nextReset < sub.end_time
            const paused = sub.status === 'frozen'
            let statusLabel = t('Expired')
            let dateLabel = t('Expired at')
            if (status === 'cancelled') {
              statusLabel = t('Cancelled')
              dateLabel = t('Cancelled at')
            } else if (status === 'exhausted') {
              statusLabel = t('Exhausted')
              dateLabel = hasReset ? t('Next reset') : t('Expires at')
            }
            return (
              <li key={sub.id} className='flex min-w-0 flex-col gap-2 py-5'>
                <div className='flex items-start justify-between gap-3'>
                  <h3 className='min-w-0 text-base leading-6 font-semibold [overflow-wrap:anywhere]'>
                    {record.plan_title ||
                      record.plan?.title ||
                      t('Subscription')}
                  </h3>
                  <StatusBadge
                    label={statusLabel}
                    variant={status === 'exhausted' ? 'warning' : 'neutral'}
                    copyable={false}
                    className={
                      status === 'exhausted'
                        ? 'bg-warning/15 text-foreground shrink-0 rounded-md px-2 py-1'
                        : 'bg-muted shrink-0 rounded-md px-2 py-1'
                    }
                  />
                </div>
                <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-sm leading-5 tabular-nums'>
                  {!paused && (
                    <span className='inline-flex items-center gap-1.5'>
                      <CalendarClock aria-hidden='true' className='size-3.5' />
                      {dateLabel}{' '}
                      {hasReset
                        ? new Date(nextReset * 1000).toLocaleString(locale)
                        : new Date(sub.end_time * 1000).toLocaleDateString(
                            locale
                          )}
                    </span>
                  )}
                  <span>
                    {sub.amount_total > 0
                      ? t('Used {{used}} of {{total}} ({{percent}}%)', {
                          used: formatQuota(sub.amount_used),
                          total: formatQuota(sub.amount_total),
                          percent: formatNumber(
                            subscriptionUsagePercent(sub),
                            locale
                          ),
                        })
                      : t('Unlimited')}
                  </span>
                </div>
                {paused && hasReset && (
                  <Button
                    variant='outline'
                    className='self-start'
                    disabled={props.busy}
                    onClick={() => props.onResume(sub.id)}
                  >
                    {t('Resume quota resets')}
                  </Button>
                )}
              </li>
            )
          })}
        </ul>
      </div>
      {props.records.length > 10 && (
        <div className='shrink-0 border-t px-4 py-2 sm:px-6'>
          <DataTablePagination table={table} compact={compact} />
        </div>
      )}
    </>
  )
}
