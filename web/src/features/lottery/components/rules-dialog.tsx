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

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { toIntlLocale } from '@/i18n/languages'

import {
  formatLotteryPercent,
  formatLotteryUSD,
  formatOpenTimeLabel,
} from '../lib/lottery-format'
import type { LotteryPoolTodayResponse } from '../types'

interface RulesDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  pool: LotteryPoolTodayResponse
  quotaPerUnit?: number
}

export function RulesDialog(props: RulesDialogProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const allPrizes = [...props.pool.dynamic_prizes, ...props.pool.fixed_prizes]
  const openTimeLabel = formatOpenTimeLabel(
    props.pool.draw_start_hour,
    props.pool.draw_start_minute
  )

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='max-h-[85vh] max-w-2xl overflow-y-auto'>
        <DialogHeader>
          <DialogTitle>{t('Activity Rules & Public Disclosure')}</DialogTitle>
          <DialogDescription>
            {t('Period: {{date}} (UTC+8)', { date: props.pool.period_date })}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4 text-sm'>
          <section className='space-y-1'>
            <h4 className='font-semibold'>{t('1. Daily Schedule')}</h4>
            <p className='text-muted-foreground'>
              {t(
                '00:00–00:05 UTC+8 is the daily settlement lock window. Draws open at {{time}} UTC+8 every day. Whole-unit undrawn prizes expire at the end of the period.',
                { time: openTimeLabel }
              )}
            </p>
          </section>

          <section className='space-y-1'>
            <h4 className='font-semibold'>
              {t('2. Pool & Cash-Equivalent Basis')}
            </h4>
            <p className='text-muted-foreground'>
              {t(
                "Today's pool budget is {{pool}}, calculated from yesterday's net cash-equivalent consumption of {{yesterday}} (wallet permanent balance ×1, paid subscription converted by purchase snapshot ratio, gift balance and free/lottery subscriptions ×0).",
                {
                  pool: formatLotteryUSD(
                    props.pool.total_pool_quota,
                    props.quotaPerUnit,
                    locale
                  ),
                  yesterday: formatLotteryUSD(
                    props.pool.yesterday_net_cash_quota,
                    props.quotaPerUnit,
                    locale
                  ),
                }
              )}
            </p>
          </section>

          <section className='space-y-1'>
            <h4 className='font-semibold'>
              {t('3. Win Rate & Two-Step Draw Logic')}
            </h4>
            <p className='text-muted-foreground'>
              {t(
                'Step 1 determines whether you win: base win rate is {{base}}, plus {{step}} per consumption tier above T1, capped at {{cap}}. Step 2 selects an available prize by weight. Each user may win at most {{limit}} limited dynamic prize(s) per day.',
                {
                  base: formatLotteryPercent(props.pool.base_win_rate, locale),
                  step: formatLotteryPercent(
                    props.pool.tier_bonus_step,
                    locale
                  ),
                  cap: formatLotteryPercent(props.pool.max_win_rate, locale),
                  limit: props.pool.dynamic_win_limit_daily,
                }
              )}
            </p>
            {props.pool.draw_count_bonus_step > 0 ? (
              <p className='text-muted-foreground'>
                {t(
                  'Each additional draw on the same day increases win rate by {{drawStep}}, subject to the maximum win rate cap.',
                  {
                    drawStep: formatLotteryPercent(
                      props.pool.draw_count_bonus_step,
                      locale
                    ),
                  }
                )}
              </p>
            ) : null}
          </section>

          <section className='space-y-1'>
            <h4 className='font-semibold'>
              {t('4. Dual Buckets & Prize Validity')}
            </h4>
            <p className='text-muted-foreground'>
              {t(
                'Daily bucket chances reset at 23:59 UTC+8. Bonus bucket chances keep their configured validity period. Gift balance prizes expire {{days}} days after issuance.',
                { days: props.pool.gift_expire_days }
              )}
            </p>
          </section>

          <section className='space-y-2'>
            <h4 className='font-semibold'>{t('5. Current Pool Inventory')}</h4>
            <div className='rounded-md border'>
              <table className='w-full text-xs'>
                <thead className='bg-muted/50 border-b'>
                  <tr>
                    <th className='px-3 py-2 text-left font-medium'>
                      {t('Prize')}
                    </th>
                    <th className='px-3 py-2 text-right font-medium'>
                      {t('Total')}
                    </th>
                    <th className='px-3 py-2 text-right font-medium'>
                      {t('Remaining')}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {allPrizes.map((p) => (
                    <tr key={p.id} className='border-b last:border-0'>
                      <td className='px-3 py-2'>{p.name}</td>
                      <td className='px-3 py-2 text-right'>{p.total_qty}</td>
                      <td className='px-3 py-2 text-right'>{p.remain_qty}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {!props.pool.has_dynamic_prizes ? (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Special dynamic prizes are released periodically and subject to actual daily pool display.'
                )}
              </p>
            ) : null}
          </section>
        </div>
      </DialogContent>
    </Dialog>
  )
}
