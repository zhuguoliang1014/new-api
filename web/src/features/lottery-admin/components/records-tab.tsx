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
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import {
  formatLotteryPercent,
  formatLotteryUSD,
  getTodayUTC8Date,
} from '@/features/lottery/lib/lottery-format'
import { useStatus } from '@/hooks/use-status'
import { toIntlLocale } from '@/i18n/languages'

import { listAdminLotteryPools, listAdminLotteryRecords } from '../api'

export function RecordsTab() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { status } = useStatus()
  const quotaPerUnit = status?.quota_per_unit as number | undefined

  const [page, setPage] = useState(1)
  const [periodDate, setPeriodDate] = useState(getTodayUTC8Date)
  const [wonOnly, setWonOnly] = useState(false)

  const poolsQuery = useQuery({
    queryKey: ['lottery-admin', 'pools'],
    queryFn: listAdminLotteryPools,
  })
  const recordsQuery = useQuery({
    queryKey: ['lottery-admin', 'records', page, periodDate, wonOnly],
    queryFn: () =>
      listAdminLotteryRecords({
        p: page,
        page_size: 20,
        period_date: periodDate || undefined,
        won_only: wonOnly || undefined,
      }),
  })

  let poolsBody: React.ReactNode
  if (poolsQuery.isLoading) {
    poolsBody = <LoadingState message={t('Loading pool history...')} />
  } else if (poolsQuery.error) {
    poolsBody = (
      <ErrorState
        title={t('Failed to load pool history')}
        onRetry={() => void poolsQuery.refetch()}
      />
    )
  } else if (!poolsQuery.data || poolsQuery.data.length === 0) {
    poolsBody = (
      <EmptyState
        title={t('No historical pools yet')}
        description={t('Generated daily pools will appear here.')}
      />
    )
  } else {
    poolsBody = (
      <div className='overflow-x-auto rounded-md border'>
        <table className='w-full text-sm'>
          <thead className='bg-muted/50 border-b text-xs'>
            <tr>
              <th className='px-3 py-2 text-left'>{t('Date')}</th>
              <th className='px-3 py-2 text-right'>{t('Yesterday Cash')}</th>
              <th className='px-3 py-2 text-right'>{t('Budget')}</th>
              <th className='px-3 py-2 text-right'>{t('Subsidy')}</th>
              <th className='px-3 py-2 text-right'>{t('Allocated')}</th>
              <th className='px-3 py-2 text-right'>{t('Carryover')}</th>
              <th className='px-3 py-2 text-left'>{t('Status')}</th>
            </tr>
          </thead>
          <tbody>
            {poolsQuery.data.map((p) => (
              <tr
                key={p.id}
                className='hover:bg-muted/30 border-b transition-colors last:border-0'
              >
                <td className='px-3 py-2 font-mono'>{p.period_date}</td>
                <td className='px-3 py-2 text-right tabular-nums'>
                  {formatLotteryUSD(
                    p.yesterday_net_cash_quota,
                    quotaPerUnit,
                    locale
                  )}
                </td>
                <td className='px-3 py-2 text-right tabular-nums'>
                  {formatLotteryUSD(p.total_budget_quota, quotaPerUnit, locale)}
                </td>
                <td className='px-3 py-2 text-right tabular-nums'>
                  {formatLotteryUSD(p.subsidy_used_quota, quotaPerUnit, locale)}
                </td>
                <td className='px-3 py-2 text-right tabular-nums'>
                  {formatLotteryUSD(p.allocated_quota, quotaPerUnit, locale)}
                </td>
                <td className='px-3 py-2 text-right tabular-nums'>
                  {formatLotteryUSD(
                    p.next_carryover_quota,
                    quotaPerUnit,
                    locale
                  )}
                </td>
                <td className='px-3 py-2'>
                  <Badge variant='outline'>
                    {p.status === 'ready' ? t('Ready') : p.status}
                  </Badge>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    )
  }

  let recordsBody: React.ReactNode
  if (recordsQuery.isLoading) {
    recordsBody = <LoadingState message={t('Loading draw records...')} />
  } else if (recordsQuery.error) {
    recordsBody = (
      <ErrorState
        title={t('Failed to load draw records')}
        onRetry={() => void recordsQuery.refetch()}
      />
    )
  } else if (!recordsQuery.data?.items?.length) {
    recordsBody = (
      <EmptyState
        title={t('No draw records found')}
        description={t('Try adjusting your filters.')}
      />
    )
  } else {
    recordsBody = (
      <>
        <div className='overflow-x-auto rounded-md border'>
          <table className='w-full text-sm'>
            <thead className='bg-muted/50 border-b text-xs'>
              <tr>
                <th className='px-3 py-2 text-left'>{t('Time')}</th>
                <th className='px-3 py-2 text-left'>{t('User')}</th>
                <th className='px-3 py-2 text-left'>{t('Bucket')}</th>
                <th className='px-3 py-2 text-right'>{t('Win Rate')}</th>
                <th className='px-3 py-2 text-left'>{t('Result')}</th>
              </tr>
            </thead>
            <tbody>
              {recordsQuery.data.items.map((r) => (
                <tr
                  key={r.id}
                  className='hover:bg-muted/30 border-b transition-colors last:border-0'
                >
                  <td className='text-muted-foreground px-3 py-2 text-xs tabular-nums'>
                    {new Date(r.created_at * 1000).toLocaleString(locale)}
                  </td>
                  <td className='px-3 py-2'>
                    {r.username} (#{r.user_id})
                    <p className='text-muted-foreground text-xs'>
                      {r.tier_name} · {t('Draw #{{n}}', { n: r.draw_seq })}
                    </p>
                  </td>
                  <td className='px-3 py-2'>
                    <Badge variant='outline'>
                      {r.bucket_used === 'daily'
                        ? t('Daily Bucket')
                        : t('Bonus Bucket')}
                    </Badge>
                  </td>
                  <td className='px-3 py-2 text-right tabular-nums'>
                    {formatLotteryPercent(r.effective_win_rate, locale)}
                  </td>
                  <td className='px-3 py-2'>
                    {r.won ? (
                      <Badge variant='default'>{r.prize_name}</Badge>
                    ) : (
                      <Badge variant='secondary'>{t('No prize')}</Badge>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div className='flex items-center justify-between text-xs'>
          <span className='text-muted-foreground'>
            {t('Total: {{total}}', { total: recordsQuery.data.total })}
          </span>
          <div className='flex gap-2'>
            <Button
              variant='outline'
              size='sm'
              disabled={page <= 1}
              onClick={() => setPage((p) => Math.max(1, p - 1))}
            >
              {t('Previous')}
            </Button>
            <Button
              variant='outline'
              size='sm'
              disabled={page * 20 >= recordsQuery.data.total}
              onClick={() => setPage((p) => p + 1)}
            >
              {t('Next')}
            </Button>
          </div>
        </div>
      </>
    )
  }

  return (
    <div className='space-y-6'>
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2'>
          <CardTitle className='text-base'>{t('Draw Records')}</CardTitle>
          <div className='flex flex-wrap items-center gap-3'>
            <Input
              type='date'
              aria-label={t('Select pool date')}
              className='w-40'
              value={periodDate}
              onChange={(e) => {
                setPeriodDate(e.target.value)
                setPage(1)
              }}
            />
            <div className='flex items-center gap-2'>
              <Switch
                id='lottery-won-only'
                checked={wonOnly}
                onCheckedChange={(checked) => {
                  setWonOnly(checked)
                  setPage(1)
                }}
              />
              <Label htmlFor='lottery-won-only'>{t('Winners Only')}</Label>
            </div>
          </div>
        </CardHeader>
        <CardContent className='space-y-4'>{recordsBody}</CardContent>
      </Card>
      <details className='bg-card space-y-4 rounded-xl border p-4'>
        <summary className='cursor-pointer font-semibold'>
          {t('Daily Pool History')}
        </summary>
        {poolsBody}
      </details>
    </div>
  )
}
