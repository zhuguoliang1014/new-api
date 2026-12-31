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
import { ArrowUpRight, Clock, Loader2, Ticket } from 'lucide-react'
import { type CSSProperties, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/dialog'
import { toIntlLocale } from '@/i18n/languages'

import '@/styles/lottery.css'

import {
  formatCountdown,
  formatLotteryUSD,
  formatOpenTimeLabel,
} from '../lib/lottery-format'
import type {
  LotteryDrawRecord,
  LotteryPoolTodayResponse,
  LotteryPublicPrizeItem,
  LotteryUserState,
  MaskedWinnerFeedItem,
} from '../types'
import { LuckySky, LuckySignature } from './lucky-sky'
import { PoolDuck } from './pool-duck'
import { PrizeArt } from './prize-art'
import { WinnerFeed, MyWinningsButton } from './winner-feed'

interface DrawBoardProps {
  pool: LotteryPoolTodayResponse
  state: LotteryUserState
  quotaPerUnit?: number
  recentWinners?: MaskedWinnerFeedItem[]
  isDrawing: boolean
  retrySeconds?: number
  lastResult: LotteryDrawRecord | null
  onDismiss?: () => void
  onDraw: () => void
  onOpenReached?: () => void
}

function Countdown(props: { target: number; onReach?: () => void }) {
  const [now, setNow] = useState(() => Math.floor(Date.now() / 1000))
  const firedTargetRef = useRef<number | null>(null)
  const onReachRef = useRef(props.onReach)
  useEffect(() => {
    onReachRef.current = props.onReach
  }, [props.onReach])
  useEffect(() => {
    const timer = window.setInterval(
      () => setNow(Math.floor(Date.now() / 1000)),
      1000
    )
    return () => window.clearInterval(timer)
  }, [])
  useEffect(() => {
    if (
      props.target > 0 &&
      now >= props.target &&
      firedTargetRef.current !== props.target
    ) {
      firedTargetRef.current = props.target
      onReachRef.current?.()
    }
  }, [now, props.target])
  if (props.target <= now) return null
  return (
    <span className='inline-flex items-center gap-1 tabular-nums'>
      <Clock className='size-4' aria-hidden='true' />
      {formatCountdown(props.target, now)}
    </span>
  )
}

function hasReachedDailyWinLimit(state: LotteryUserState): boolean {
  const limit = state.daily_win_limit ?? 0
  if (limit <= 0) return false
  const wins = state.wins_today ?? state.dynamic_wins_today
  return wins >= limit
}

// The pool shows stock. Personal eligibility only controls the draw action.
function isClaimed(item: LotteryPublicPrizeItem): boolean {
  return item.remain_qty <= 0
}

function isEligibleForDraw(
  item: LotteryPublicPrizeItem,
  state: LotteryUserState
): boolean {
  if (isClaimed(item)) return false
  const reachedLimit =
    item.category === 'DYNAMIC' &&
    state.dynamic_win_limit_daily > 0 &&
    state.dynamic_wins_today >= state.dynamic_win_limit_daily
  return (
    !reachedLimit &&
    (item.min_yesterday_cash_quota ?? 0) <= state.yesterday_cash_quota &&
    (state.daily_quota > 0 || !item.exclude_bonus_draw)
  )
}

export function DrawBoard(props: DrawBoardProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { state, pool, lastResult } = props
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const chances = state.daily_quota + state.bonus_quota
  const prizes = [...pool.dynamic_prizes, ...pool.fixed_prizes]
  // Spread prizes across whole rows before the available width forces wrapping.
  const rows = Math.max(1, Math.ceil(prizes.length / 6))
  const poolLayout = {
    '--pool-columns': Math.ceil(prizes.length / rows),
  } as CSSProperties
  const selectedPrize = prizes.find((item) => item.id === selectedId)
  const eligible = prizes.some((item) => isEligibleForDraw(item, state))
  const allClaimed = prizes.length > 0 && prizes.every(isClaimed)
  const open =
    pool.open_status === 'open' &&
    pool.pool_ready &&
    pool.period_date === state.period_date
  const reachedDailyWinLimit = hasReachedDailyWinLimit(state)
  const canDraw =
    open &&
    chances > 0 &&
    !reachedDailyWinLimit &&
    eligible &&
    !props.isDrawing &&
    !props.retrySeconds
  const time = formatOpenTimeLabel(pool.draw_start_hour, pool.draw_start_minute)
  let buttonLabel = t('Draw Now')
  if (props.isDrawing) buttonLabel = t('Drawing...')
  else if (props.retrySeconds) {
    buttonLabel = t('Retry in {{seconds}}s', { seconds: props.retrySeconds })
  } else if (pool.open_status === 'waiting_open') {
    buttonLabel = t('Opens at {{time}} UTC+8', { time })
  } else if (!open) buttonLabel = t('Settling Pool')
  else if (allClaimed) buttonLabel = t('All prizes claimed')
  else if (!chances) buttonLabel = t('No Draw Chances Left')
  else if (reachedDailyWinLimit) buttonLabel = t('Daily win limit reached')
  else if (!eligible) buttonLabel = t('No eligible prizes left')

  const chancesLabel = t('Draws remaining · {{n}}', { n: chances })
  const prizeImage = (item: LotteryPublicPrizeItem | LotteryDrawRecord) => (
    <PrizeArt
      subscription={item.prize_type === 'SUBSCRIPTION'}
      featured={
        'is_highlight' in item
          ? item.is_highlight
          : prizes.find((prize) => prize.id === item.pool_item_id)?.is_highlight
      }
      quota={item.face_value_quota}
      quotaPerUnit={props.quotaPerUnit}
    />
  )

  return (
    <div className='lottery-show' lang={locale} data-drawing={props.isDrawing}>
      <section className='lottery-stage'>
        <div className='lottery-heading'>
          <LuckySignature />
          <h1 className='lottery-title'>{t('Daily Lottery')}</h1>
        </div>
        <LuckySky isDrawing={props.isDrawing} />
        <div className='lottery-action'>
          <Button
            className='lottery-draw'
            disabled={!canDraw}
            aria-busy={props.isDrawing}
            aria-label={buttonLabel}
            aria-describedby='lottery-remaining'
            onClick={props.onDraw}
          >
            <span className='lottery-draw-label'>
              {buttonLabel}
              {props.isDrawing && (
                <Loader2
                  className='size-5 motion-safe:animate-spin'
                  aria-hidden='true'
                />
              )}
              {canDraw && (
                <ArrowUpRight
                  className='size-5'
                  strokeWidth={2.5}
                  aria-hidden='true'
                />
              )}
            </span>
            <span
              className='lottery-remaining'
              id='lottery-remaining'
              aria-live='polite'
            >
              <strong key={chances}>{chancesLabel}</strong>
            </span>
          </Button>
          {!open && (
            <Countdown
              target={pool.opens_at_unix}
              onReach={props.onOpenReached}
            />
          )}
          <WinnerFeed
            disabled={props.isDrawing}
            recentWinners={props.recentWinners ?? []}
          />
        </div>
      </section>
      <section
        className='lottery-prizes'
        aria-labelledby='lottery-prizes-title'
      >
        <header>
          <h2 id='lottery-prizes-title'>{t("Today's prizes")}</h2>
          <MyWinningsButton disabled={props.isDrawing} />
        </header>
        <div className='lottery-pool'>
          <div className='lottery-basin' aria-hidden='true' />
          <PoolDuck />
          {prizes.length > 0 ? (
            <ul className='lottery-floats' style={poolLayout}>
              {prizes.map((item) => {
                const claimed = isClaimed(item)
                return (
                  <li key={item.id}>
                    <Button
                      className='lottery-item'
                      variant='ghost'
                      aria-haspopup='dialog'
                      disabled={props.isDrawing}
                      data-availability={claimed ? 'claimed' : 'available'}
                      onClick={() => setSelectedId(item.id)}
                    >
                      <span className='lottery-thumbnail'>
                        <span
                          className='lottery-float'
                          data-featured={item.is_highlight}
                        >
                          {prizeImage(item)}
                        </span>
                        {claimed && (
                          <span className='lottery-badge'>
                            {t('Fully claimed')}
                          </span>
                        )}
                      </span>
                      <span className='lottery-name'>{item.name}</span>
                    </Button>
                  </li>
                )
              })}
            </ul>
          ) : (
            <p className='py-6 text-center font-medium'>
              {open
                ? t('No eligible prizes left')
                : t('Prize pool is being prepared.')}
            </p>
          )}
        </div>
      </section>
      {selectedPrize && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) setSelectedId(null)
          }}
        >
          <DialogContent
            className='lottery-paper lottery-result text-center sm:max-w-sm'
            overlayClassName='bg-slate-950/35'
          >
            {prizeImage(selectedPrize)}
            <DialogTitle className='lottery-paper-title'>
              {selectedPrize.name}
            </DialogTitle>
            <DialogDescription className='text-inherit'>
              {isClaimed(selectedPrize) && (
                <strong className='lottery-detail-status'>
                  {t('Fully claimed')}
                </strong>
              )}
              {selectedPrize.prize_type === 'SUBSCRIPTION' ? (
                t('Subscription')
              ) : (
                <>
                  {t('Gift Balance')} ·{' '}
                  {formatLotteryUSD(
                    selectedPrize.face_value_quota,
                    props.quotaPerUnit,
                    locale
                  )}
                  {pool.gift_expire_days > 0 && (
                    <span className='mt-1 block'>
                      {t('Gift balances expire {{days}} days after you win.', {
                        days: pool.gift_expire_days,
                      })}
                    </span>
                  )}
                </>
              )}
            </DialogDescription>
            <Button
              className='lottery-finish'
              onClick={() => setSelectedId(null)}
            >
              {t('Got it')}
            </Button>
          </DialogContent>
        </Dialog>
      )}
      {lastResult && (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) props.onDismiss?.()
          }}
        >
          <DialogContent
            className='lottery-paper lottery-result text-center sm:max-w-sm'
            overlayClassName='bg-slate-950/35'
          >
            {lastResult.won ? (
              <>
                <div className='lottery-celebrate' aria-hidden='true' />
                {prizeImage(lastResult)}
              </>
            ) : (
              <Ticket
                className='lottery-miss mx-auto size-14 -rotate-12'
                aria-hidden='true'
              />
            )}
            <DialogTitle className='lottery-paper-title'>
              {lastResult.won
                ? t('Congratulations! You won {{prize}}.', {
                    prize: lastResult.prize_name,
                  })
                : t('Thank you for participating! Better luck next draw.')}
            </DialogTitle>
            <DialogDescription className='text-inherit'>
              {chancesLabel}
            </DialogDescription>
            <div className='mt-2 flex flex-wrap gap-2'>
              <Button
                variant='ghost'
                className='lottery-finish'
                onClick={props.onDismiss}
              >
                {t('Got it')}
              </Button>
              {canDraw && (
                <Button
                  className='lottery-again'
                  onClick={() => {
                    props.onDismiss?.()
                    props.onDraw()
                  }}
                >
                  {t('Draw again')}
                </Button>
              )}
            </div>
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}
