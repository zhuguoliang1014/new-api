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
import { Clock, Gift, Sparkles, TrendingUp } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { toIntlLocale } from '@/i18n/languages'

import {
  formatCountdown,
  formatLotteryPercent,
  formatLotteryUSD,
  formatLotteryUSDFixed,
  formatOpenTimeLabel,
} from '../lib/lottery-format'
import type { LotteryPoolTodayResponse, LotteryUserState } from '../types'

interface PoolOverviewCardProps {
  pool: LotteryPoolTodayResponse
  state: LotteryUserState
  quotaPerUnit?: number
}

export function PoolOverviewCard(props: PoolOverviewCardProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [nowUnix, setNowUnix] = useState(() => Math.floor(Date.now() / 1000))

  useEffect(() => {
    if (props.pool.open_status === 'open') return
    const timer = window.setInterval(() => {
      setNowUnix(Math.floor(Date.now() / 1000))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [props.pool.open_status])

  const openTimeLabel = formatOpenTimeLabel(
    props.pool.draw_start_hour,
    props.pool.draw_start_minute
  )

  let progressValue = 100
  if (props.state.next_tier_min_quota > 0) {
    progressValue = Math.min(
      100,
      Math.round(
        (props.state.yesterday_cash_quota / props.state.next_tier_min_quota) *
          100
      )
    )
  }

  let statusBadgeVariant: 'default' | 'secondary' | 'outline' = 'default'
  let statusText = t('Open for draws')
  if (props.pool.open_status === 'settling') {
    statusBadgeVariant = 'secondary'
    statusText = t('Settling (00:00–00:05 UTC+8)')
  } else if (props.pool.open_status === 'waiting_open') {
    statusBadgeVariant = 'outline'
    statusText = t('Opens at {{time}} UTC+8', { time: openTimeLabel })
  }

  return (
    <div className='grid gap-4 md:grid-cols-3'>
      <Card className='border-primary/25 from-primary/10 via-card to-card bg-gradient-to-br'>
        <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
          <CardTitle className='text-sm font-medium'>
            {t("Today's Prize Pool")}
          </CardTitle>
          <span className='bg-primary/10 text-primary flex size-8 items-center justify-center rounded-lg'>
            <Sparkles className='size-4' aria-hidden='true' />
          </span>
        </CardHeader>
        <CardContent className='space-y-2'>
          <div className='text-3xl font-bold tracking-tight tabular-nums'>
            {formatLotteryUSD(
              props.pool.total_pool_quota,
              props.quotaPerUnit,
              locale
            )}
          </div>
          <p className='text-muted-foreground text-xs'>
            {t('Based on {{amount}} yesterday net cash consumption', {
              amount: formatLotteryUSD(
                props.pool.yesterday_net_cash_quota,
                props.quotaPerUnit,
                locale
              ),
            })}
          </p>
          <div className='flex flex-wrap items-center gap-2 pt-1'>
            <Badge variant={statusBadgeVariant}>{statusText}</Badge>
            {props.pool.open_status !== 'open' ? (
              <span className='text-muted-foreground inline-flex items-center gap-1 text-xs tabular-nums'>
                <Clock className='size-3.5' aria-hidden='true' />
                {formatCountdown(props.pool.opens_at_unix, nowUnix)}
              </span>
            ) : null}
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
          <CardTitle className='text-sm font-medium'>
            {t('Your Consumption Tier')}
          </CardTitle>
          <span className='bg-primary/10 text-primary flex size-8 items-center justify-center rounded-lg'>
            <TrendingUp className='size-4' aria-hidden='true' />
          </span>
        </CardHeader>
        <CardContent className='space-y-2'>
          <div className='flex items-baseline justify-between gap-2'>
            <span className='text-2xl font-bold tracking-tight tabular-nums'>
              {props.state.tier_name || t('Starter')}
            </span>
            <Badge variant='secondary' className='tabular-nums'>
              {t('Win rate {{rate}}', {
                rate: formatLotteryPercent(
                  props.state.effective_win_rate,
                  locale
                ),
              })}
            </Badge>
          </div>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Yesterday cash-equivalent: {{amount}} (excludes gift balance)',
              {
                amount: formatLotteryUSD(
                  props.state.yesterday_cash_quota,
                  props.quotaPerUnit,
                  locale
                ),
              }
            )}
          </p>
          <Progress value={progressValue} className='h-2' />
          {props.state.next_tier_min_quota > 0 ? (
            <p className='text-muted-foreground text-xs tabular-nums'>
              {t('Need {{amount}} more to reach next tier', {
                amount: formatLotteryUSDFixed(
                  Math.max(
                    0,
                    props.state.next_tier_min_quota -
                      props.state.yesterday_cash_quota
                  ),
                  props.quotaPerUnit
                ),
              })}
            </p>
          ) : (
            <p className='text-muted-foreground text-xs'>
              {t('Highest consumption tier reached')}
            </p>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
          <CardTitle className='text-sm font-medium'>
            {t('Available Draw Chances')}
          </CardTitle>
          <span className='bg-primary/10 text-primary flex size-8 items-center justify-center rounded-lg'>
            <Gift className='size-4' aria-hidden='true' />
          </span>
        </CardHeader>
        <CardContent className='space-y-3'>
          <div className='grid grid-cols-2 gap-3'>
            <div className='border-primary/20 bg-primary/5 rounded-lg border p-2.5'>
              <div className='text-muted-foreground text-xs'>
                {t('Daily Bucket')}
              </div>
              <div className='text-2xl font-bold tabular-nums'>
                {props.state.daily_quota}
              </div>
              <div className='text-muted-foreground text-[11px]'>
                {t('Resets 23:59 UTC+8')}
              </div>
            </div>
            <div className='bg-muted/50 rounded-lg border p-2.5'>
              <div className='text-muted-foreground text-xs'>
                {t('Bonus Bucket')}
              </div>
              <div className='text-2xl font-bold tabular-nums'>
                {props.state.bonus_quota}
              </div>
              <div className='text-muted-foreground text-[11px]'>
                {props.state.nearest_bonus_expiry > 0
                  ? t('Expires {{date}}', {
                      date: new Date(
                        props.state.nearest_bonus_expiry * 1000
                      ).toLocaleDateString(locale),
                    })
                  : t('Long-term valid')}
              </div>
            </div>
          </div>
          <p className='text-muted-foreground text-xs tabular-nums'>
            {t('Daily bucket is consumed first. Drawn today: {{count}}', {
              count: props.state.drawn_count_today,
            })}
          </p>
        </CardContent>
      </Card>
    </div>
  )
}
