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
import { Gift, Loader2, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { toIntlLocale } from '@/i18n/languages'

import { formatLotteryUSD, formatOpenTimeLabel } from '../lib/lottery-format'
import type {
  LotteryDrawRecord,
  LotteryPoolTodayResponse,
  LotteryPublicPrizeItem,
  LotteryUserState,
} from '../types'

interface DrawBoardProps {
  pool: LotteryPoolTodayResponse
  state: LotteryUserState
  quotaPerUnit?: number
  isDrawing: boolean
  lastResult: LotteryDrawRecord | null
  onDraw: () => void
}

function PrizeTile(props: {
  item: LotteryPublicPrizeItem
  quotaPerUnit?: number
  locale: string | undefined
  highlighted: boolean
}) {
  const { t } = useTranslation()
  const soldOut = props.item.remain_qty <= 0
  let statusBadge: React.ReactNode = null
  if (soldOut) {
    statusBadge = <Badge variant='secondary'>{t('Sold Out Today')}</Badge>
  } else if (props.item.is_highlight) {
    statusBadge = <Badge variant='default'>{t('Boosted Today')}</Badge>
  } else if (props.item.category === 'DYNAMIC') {
    statusBadge = <Badge variant='outline'>{t('Limited')}</Badge>
  }

  return (
    <div
      className={
        props.highlighted
          ? 'border-primary bg-primary/5 flex flex-col justify-between gap-2 rounded-xl border-2 p-4'
          : 'bg-card flex flex-col justify-between gap-2 rounded-xl border p-4'
      }
    >
      <div className='flex items-start justify-between gap-2'>
        <span className='text-sm font-semibold'>{props.item.name}</span>
        {statusBadge}
      </div>
      <div className='flex items-center justify-between text-xs'>
        <span className='text-muted-foreground'>
          {props.item.prize_type === 'SUBSCRIPTION'
            ? t('Subscription Plan')
            : formatLotteryUSD(
                props.item.face_value_quota,
                props.quotaPerUnit,
                props.locale
              )}
        </span>
        <span className='font-medium'>
          {t('Left {{remain}} / {{total}}', {
            remain: props.item.remain_qty,
            total: props.item.total_qty,
          })}
        </span>
      </div>
    </div>
  )
}

export function DrawBoard(props: DrawBoardProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const totalChances = props.state.daily_quota + props.state.bonus_quota
  const isOpen = props.pool.open_status === 'open'
  const canDraw = isOpen && totalChances > 0 && !props.isDrawing
  const openTimeLabel = formatOpenTimeLabel(
    props.pool.draw_start_hour,
    props.pool.draw_start_minute
  )

  let buttonLabel = t('Draw Now')
  if (props.isDrawing) {
    buttonLabel = t('Drawing...')
  } else if (props.pool.open_status === 'settling') {
    buttonLabel = t('Settling Pool')
  } else if (props.pool.open_status === 'waiting_open') {
    buttonLabel = t('Opens at {{time}} UTC+8', { time: openTimeLabel })
  } else if (totalChances <= 0) {
    buttonLabel = t('No Draw Chances Left')
  }

  return (
    <Card>
      <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2'>
        <CardTitle className='flex items-center gap-2 text-base'>
          <Gift className='text-primary size-5' aria-hidden='true' />
          {t('Prize Pool Board')}
        </CardTitle>
        <Button size='lg' disabled={!canDraw} onClick={props.onDraw}>
          {props.isDrawing ? (
            <Loader2 className='mr-2 size-4 animate-spin' aria-hidden='true' />
          ) : (
            <Sparkles className='mr-2 size-4' aria-hidden='true' />
          )}
          {buttonLabel}
        </Button>
      </CardHeader>
      <CardContent className='space-y-4'>
        {!props.pool.has_dynamic_prizes && props.pool.banner_notice ? (
          <Alert>
            <AlertDescription>{props.pool.banner_notice}</AlertDescription>
          </Alert>
        ) : null}

        {props.lastResult ? (
          <Alert variant={props.lastResult.won ? 'default' : undefined}>
            <AlertDescription className='font-medium'>
              {props.lastResult.won
                ? t('Congratulations! You won {{prize}}.', {
                    prize: props.lastResult.prize_name,
                  })
                : t('Thank you for participating! Better luck next draw.')}
            </AlertDescription>
          </Alert>
        ) : null}

        {props.pool.has_dynamic_prizes &&
        props.pool.dynamic_prizes.length > 0 ? (
          <div className='space-y-2'>
            <h3 className='text-muted-foreground text-xs font-medium tracking-wide uppercase'>
              {t('Featured Limited Prizes')}
            </h3>
            <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-3'>
              {props.pool.dynamic_prizes.map((item) => (
                <PrizeTile
                  key={item.id}
                  item={item}
                  quotaPerUnit={props.quotaPerUnit}
                  locale={locale}
                  highlighted={item.remain_qty > 0}
                />
              ))}
            </div>
          </div>
        ) : null}

        <div className='space-y-2'>
          <h3 className='text-muted-foreground text-xs font-medium tracking-wide uppercase'>
            {t('Fixed Gift Balance Prizes')}
          </h3>
          {props.pool.fixed_prizes.length === 0 ? (
            <p className='text-muted-foreground text-sm'>
              {t('Prize pool is being prepared.')}
            </p>
          ) : (
            <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
              {props.pool.fixed_prizes.map((item) => (
                <PrizeTile
                  key={item.id}
                  item={item}
                  quotaPerUnit={props.quotaPerUnit}
                  locale={locale}
                  highlighted={
                    !props.pool.has_dynamic_prizes && item.is_highlight
                  }
                />
              ))}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  )
}
