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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { I18nextProvider } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'

import i18n from '@/i18n/config'
import { toIntlLocale } from '@/i18n/languages'
import zhCN from '@/i18n/locales/zh.json'

import {
  executeLotteryDraw,
  getLotteryMe,
  getLotteryPoolToday,
  getLotteryWinnings,
} from '../api'
import { DailyLottery } from '../index'
import { DrawBoard } from '../components/draw-board'
import { formatLotteryPercent } from '../lib/lottery-format'
import type { LotteryPoolTodayResponse, LotteryUserState } from '../types'

vi.mock('../api', () => ({
  getLotteryWinnings: vi.fn(),
  getLotteryPoolToday: vi.fn(),
  getLotteryMe: vi.fn(),
  executeLotteryDraw: vi.fn(),
}))
vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: { quota_per_unit: 500000 } }),
}))

const baseState: LotteryUserState = {
  period_date: '2026-12-31',
  yesterday_cash_quota: 25 * 500000,
  tier_name: 'T1',
  tier_index: 0,
  next_tier_name: 'T2',
  next_tier_min_quota: 50 * 500000,
  daily_quota: 1,
  bonus_quota: 2,
  nearest_bonus_expiry: 0,
  drawn_count_today: 0,
  dynamic_wins_today: 0,
  dynamic_win_limit_daily: 1,
  effective_win_rate: 0.3,
  open_status: 'open',
  opens_at_unix: 1800000000,
  tiers: [{ name: 'T1', min_cash_quota: 20 * 500000, daily_draws: 1 }],
}

const basePool: LotteryPoolTodayResponse = {
  period_date: '2026-12-31',
  total_pool_quota: 80 * 500000,
  yesterday_net_cash_quota: 800 * 500000,
  pool_ratio: 0.1,
  has_dynamic_prizes: false,
  dynamic_prizes: [],
  fixed_prizes: [
    {
      id: 1,
      category: 'FIXED',
      prize_type: 'GIFT_BALANCE',
      sku_code: 'fixed_10',
      name: '$10 Gift Balance',
      face_value_quota: 10 * 500000,
      total_qty: 2,
      remain_qty: 2,
      is_highlight: true,
    },
  ],
  banner_notice: "Today's entire pool goes to gift balance — win up to $10!",
  open_status: 'open',
  opens_at_unix: 1800000000,
  draw_start_hour: 6,
  draw_start_minute: 0,
  base_win_rate: 0.3,
  tier_bonus_step: 0.05,
  max_win_rate: 0.7,
  draw_count_bonus_step: 0,
  dynamic_win_limit_daily: 1,
  gift_expire_days: 30,
  tiers: [{ name: 'T1', min_cash_quota: 20 * 500000, daily_draws: 1 }],
  visibility: 'all_users',
  pool_ready: true,
}

describe('Player lottery', () => {
  it('disables draw button before 06:00 open time', () => {
    const waitingPool: LotteryPoolTodayResponse = {
      ...basePool,
      open_status: 'waiting_open',
    }
    render(
      <I18nextProvider i18n={i18n}>
        <DrawBoard
          pool={waitingPool}
          state={baseState}
          quotaPerUnit={500000}
          isDrawing={false}
          lastResult={null}
          onDraw={vi.fn()}
        />
      </I18nextProvider>
    )
    const btn = screen.getByRole('button', { name: /06:00/ })
    expect(btn).toBeDisabled()
    expect(btn.textContent).toContain('06:00')
  })

  it('shows only the total remaining chances and available prizes', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <DrawBoard
          pool={basePool}
          state={baseState}
          quotaPerUnit={500000}
          isDrawing={false}
          lastResult={null}
          onDraw={vi.fn()}
        />
      </I18nextProvider>
    )
    expect(screen.queryByText(basePool.banner_notice)).not.toBeInTheDocument()
    expect(screen.getByText('Draws remaining · 3')).toBeInTheDocument()
    expect(
      screen.queryByText(
        /Bonus draws|Daily draws|Win rate|T1|T2|30%|Total budget|Activity Rules/i
      )
    ).not.toBeInTheDocument()
    expect(screen.getByText('$10 Gift Balance')).toBeInTheDocument()
  })

  it('can inspect a prize without drawing and switch interface languages', async () => {
    const user = userEvent.setup()
    const onDraw = vi.fn()
    const instance = i18n.cloneInstance({
      lng: 'en',
      debug: false,
      forkResourceStore: true,
    })
    instance.addResourceBundle('zhCN', 'translation', zhCN.translation)
    render(
      <I18nextProvider i18n={instance}>
        <DrawBoard
          pool={basePool}
          state={baseState}
          quotaPerUnit={500000}
          isDrawing={false}
          lastResult={null}
          onDraw={onDraw}
        />
      </I18nextProvider>
    )
    await user.click(screen.getByRole('button', { name: '$10 Gift Balance' }))
    const dialog = within(await screen.findByRole('dialog'))
    expect(
      dialog.getByText('Gift balances expire 30 days after you win.')
    ).toBeInTheDocument()
    await user.keyboard('{Escape}')
    await act(async () => {
      await instance.changeLanguage('zhCN')
    })
    expect(await screen.findByText('剩余 3 次')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '立即抽奖' })).toBeEnabled()
    expect(onDraw).not.toHaveBeenCalled()
  })

  it('keeps a claimed prize in place with its details and lets other prizes be drawn', async () => {
    const user = userEvent.setup()
    const onDraw = vi.fn()
    const soldOutPool: LotteryPoolTodayResponse = {
      ...basePool,
      has_dynamic_prizes: true,
      banner_notice: '',
      dynamic_prizes: [
        {
          id: 9,
          category: 'DYNAMIC',
          prize_type: 'SUBSCRIPTION',
          sku_code: 'plan_starter',
          name: 'Starter Monthly',
          face_value_quota: 0,
          total_qty: 2,
          remain_qty: 0,
          is_highlight: false,
        },
      ],
    }
    render(
      <I18nextProvider i18n={i18n}>
        <DrawBoard
          pool={soldOutPool}
          state={baseState}
          quotaPerUnit={500000}
          isDrawing={false}
          lastResult={null}
          onDraw={onDraw}
        />
      </I18nextProvider>
    )
    const prizeList = screen.getAllByRole('listitem')
    expect(prizeList).toHaveLength(2)
    const first = within(prizeList[0])
    expect(first.getByText('Fully claimed')).toBeInTheDocument()
    await user.click(first.getByRole('button', { name: /Starter Monthly/ }))
    expect(
      within(await screen.findByRole('dialog')).getByText('Fully claimed')
    ).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(onDraw).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Draw Now' }))
    expect(onDraw).toHaveBeenCalledTimes(1)
  })

  it('updates an open detail and disables drawing when the last unit is claimed', async () => {
    const user = userEvent.setup()
    const onDraw = vi.fn()
    const board = (stock: number) => (
      <I18nextProvider i18n={i18n}>
        <DrawBoard
          pool={{
            ...basePool,
            fixed_prizes: [{ ...basePool.fixed_prizes[0], remain_qty: stock }],
          }}
          state={baseState}
          isDrawing={false}
          lastResult={null}
          onDraw={onDraw}
        />
      </I18nextProvider>
    )
    const { rerender } = render(board(1))
    await user.click(screen.getByRole('button', { name: '$10 Gift Balance' }))
    const details = within(await screen.findByRole('dialog'))
    expect(details.queryByText('Fully claimed')).not.toBeInTheDocument()
    rerender(board(0))
    expect(details.getByText('Fully claimed')).toBeVisible()
    await user.keyboard('{Escape}')
    expect(screen.getByText('$10 Gift Balance')).toBeVisible()
    expect(screen.getByText('Fully claimed')).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'All prizes claimed' })
    ).toBeDisabled()
    expect(onDraw).not.toHaveBeenCalled()
    rerender(board(1))
    expect(screen.queryByText('Fully claimed')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Draw Now' })).toBeEnabled()
  })

  it('triggers onDraw when open and user has chances', async () => {
    const user = userEvent.setup()
    const onDraw = vi.fn()
    render(
      <I18nextProvider i18n={i18n}>
        <DrawBoard
          pool={basePool}
          state={baseState}
          quotaPerUnit={500000}
          isDrawing={false}
          lastResult={null}
          onDraw={onDraw}
        />
      </I18nextProvider>
    )
    await user.click(screen.getByRole('button', { name: 'Draw Now' }))
    expect(onDraw).toHaveBeenCalledTimes(1)
  })

  it('loads personal wins on demand and pages independently from the masked feed', async () => {
    const user = userEvent.setup()
    const win = {
      id: '15',
      created_at: 1800000001,
      prize_name: 'Personal reward',
    }
    vi.mocked(getLotteryWinnings)
      .mockResolvedValueOnce({ items: [win], next_before_id: '15' })
      .mockResolvedValueOnce({
        items: [{ ...win, id: '10', prize_name: 'Older reward' }],
        next_before_id: '0',
      })
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <DrawBoard
            pool={basePool}
            state={baseState}
            isDrawing={false}
            lastResult={null}
            onDraw={vi.fn()}
            recentWinners={[
              {
                masked_username: 'r***d',
                prize_name: 'Week pass',
                prize_category: 'DYNAMIC',
                created_at: 1800000002,
              },
            ]}
          />
        </I18nextProvider>
      </QueryClientProvider>
    )
    expect(getLotteryWinnings).not.toHaveBeenCalled()
    expect(screen.getByText('r***d won Week pass')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'My winnings' }))
    const mine = within(
      await screen.findByRole('dialog', { name: 'My winnings' })
    )
    expect(await mine.findByText('Personal reward')).toBeInTheDocument()
    await user.click(mine.getByRole('button', { name: 'Show more' }))
    expect(await mine.findByText('Older reward')).toBeInTheDocument()
    expect(getLotteryWinnings).toHaveBeenLastCalledWith('15')
    expect(
      mine.queryByRole('button', { name: 'Show more' })
    ).not.toBeInTheDocument()
    expect(
      mine.queryByText(/Missed reward|Week pass|No prize/)
    ).not.toBeInTheDocument()
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'Recent Winners' }))
    const all = within(
      await screen.findByRole('dialog', { name: 'Recent Winners' })
    )
    expect(all.getByText('Week pass')).toBeInTheDocument()
    expect(all.queryByText('Personal reward')).not.toBeInTheDocument()
  })

  it('distinguishes personal restrictions from sold-out stock without explaining tiers', () => {
    const restrictedPool: LotteryPoolTodayResponse = {
      ...basePool,
      has_dynamic_prizes: true,
      banner_notice: '',
      dynamic_prizes: [
        {
          id: 10,
          category: 'DYNAMIC',
          prize_type: 'SUBSCRIPTION',
          sku_code: 'vip_49',
          name: 'VIP Monthly',
          face_value_quota: 0,
          total_qty: 1,
          remain_qty: 1,
          is_highlight: false,
          min_yesterday_cash_quota: 30 * 500000,
          exclude_bonus_draw: true,
        },
      ],
    }
    render(
      <I18nextProvider i18n={i18n}>
        <DrawBoard
          pool={restrictedPool}
          state={baseState}
          quotaPerUnit={500000}
          isDrawing={false}
          lastResult={null}
          onDraw={vi.fn()}
        />
      </I18nextProvider>
    )
    expect(screen.getByText('VIP Monthly')).toBeInTheDocument()
    expect(screen.getByText('Not available for this draw')).toBeInTheDocument()
    expect(
      screen.queryByText(/Fully claimed|Daily Draws Only|Requires/)
    ).not.toBeInTheDocument()
    expect(screen.getByText('$10 Gift Balance')).toBeInTheDocument()
  })
})

describe('Draw eligibility guard', () => {
  it.each([
    { name: 'sold out', prize: { remain_qty: 0 }, state: {} },
    {
      name: 'minimum spend not met',
      prize: { min_yesterday_cash_quota: 30 * 500000 },
      state: {},
    },
    {
      name: 'bonus-only user and daily-only prize',
      prize: { exclude_bonus_draw: true },
      state: { daily_quota: 0 },
    },
    {
      name: 'limited prize already won',
      prize: { category: 'DYNAMIC' as const },
      state: { dynamic_wins_today: 1 },
    },
  ])('does not use a chance when $name', async ({ prize, state }) => {
    const onDraw = vi.fn()
    const item = { ...basePool.fixed_prizes[0], ...prize }
    const limited = item.category === 'DYNAMIC'
    render(
      <I18nextProvider i18n={i18n}>
        <DrawBoard
          pool={{
            ...basePool,
            has_dynamic_prizes: limited,
            dynamic_prizes: limited ? [item] : [],
            fixed_prizes: limited ? [] : [item],
          }}
          state={{ ...baseState, ...state }}
          isDrawing={false}
          lastResult={null}
          onDraw={onDraw}
        />
      </I18nextProvider>
    )
    const button = screen.getByRole('button', {
      name:
        item.remain_qty === 0
          ? 'All prizes claimed'
          : 'No eligible prizes left',
    })
    expect(button).toBeDisabled()
    await userEvent.click(button)
    expect(onDraw).not.toHaveBeenCalled()
  })
  it('allows daily-only prizes without explaining qualifying buckets or win rates', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <DrawBoard
          pool={{
            ...basePool,
            fixed_prizes: [
              { ...basePool.fixed_prizes[0], exclude_bonus_draw: true },
            ],
          }}
          state={{ ...baseState, effective_win_rate: 0.045 }}
          isDrawing={false}
          lastResult={null}
          onDraw={vi.fn()}
        />
      </I18nextProvider>
    )
    expect(screen.queryByText('4.5%')).not.toBeInTheDocument()
    expect(screen.getByText('$10 Gift Balance')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Draw Now' })).toBeEnabled()
  })
  it.each([
    { state: baseState, pending: true, label: 'Drawing...' },
    {
      state: { ...baseState, daily_quota: 0, bonus_quota: 0 },
      pending: false,
      label: 'No Draw Chances Left',
    },
    {
      state: { ...baseState, period_date: '2026-12-30' },
      pending: false,
      label: 'Settling Pool',
    },
    {
      state: { ...baseState, daily_win_limit: 2, wins_today: 2 },
      pending: false,
      label: 'Daily win limit reached',
    },
  ])(
    'prevents extra requests while showing $label',
    async ({ state, pending, label }) => {
      const onDraw = vi.fn()
      render(
        <I18nextProvider i18n={i18n}>
          <DrawBoard
            pool={basePool}
            state={state}
            isDrawing={pending}
            lastResult={null}
            onDraw={onDraw}
          />
        </I18nextProvider>
      )
      const button = screen.getByRole('button', { name: label })
      expect(button).toBeDisabled()
      await userEvent.click(button)
      expect(onDraw).not.toHaveBeenCalled()
    }
  )

  it('triggers onOpenReached once when the waiting countdown reaches zero', () => {
    vi.useFakeTimers()
    try {
      const nowSec = 1800000000
      vi.setSystemTime(nowSec * 1000)
      const onOpenReached = vi.fn()
      render(
        <I18nextProvider i18n={i18n}>
          <DrawBoard
            pool={{
              ...basePool,
              open_status: 'waiting_open',
              opens_at_unix: nowSec + 2,
            }}
            state={baseState}
            isDrawing={false}
            lastResult={null}
            onDraw={vi.fn()}
            onOpenReached={onOpenReached}
          />
        </I18nextProvider>
      )
      expect(onOpenReached).not.toHaveBeenCalled()
      act(() => {
        vi.advanceTimersByTime(2500)
      })
      expect(onOpenReached).toHaveBeenCalledTimes(1)
      act(() => {
        vi.advanceTimersByTime(2000)
      })
      expect(onOpenReached).toHaveBeenCalledTimes(1)
    } finally {
      vi.useRealTimers()
    }
  })

  it('optimistically updates dynamic win count and prize stock on winning a dynamic prize', async () => {
    const user = userEvent.setup()
    const matchMedia = vi.spyOn(window, 'matchMedia').mockReturnValue({
      matches: true,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    } as unknown as MediaQueryList)
    const dynamicPool: LotteryPoolTodayResponse = {
      ...basePool,
      has_dynamic_prizes: true,
      dynamic_prizes: [
        {
          id: 99,
          category: 'DYNAMIC',
          prize_type: 'SUBSCRIPTION',
          sku_code: 'dyn_plan',
          name: 'Pro Monthly',
          face_value_quota: 0,
          total_qty: 1,
          remain_qty: 1,
          is_highlight: true,
        },
      ],
      fixed_prizes: [],
    }
    vi.mocked(getLotteryPoolToday)
      .mockResolvedValueOnce(dynamicPool)
      .mockImplementationOnce(() => new Promise(() => {}))
    vi.mocked(getLotteryMe)
      .mockResolvedValueOnce({
        state: {
          ...baseState,
          dynamic_wins_today: 0,
          dynamic_win_limit_daily: 1,
        },
        my_records: [],
        recent_winners: [],
      })
      .mockImplementationOnce(() => new Promise(() => {}))
    vi.mocked(executeLotteryDraw).mockResolvedValue({
      record: {
        id: 1,
        period_date: dynamicPool.period_date,
        user_id: 1,
        username: 'alice',
        draw_seq: 1,
        idempotency_key: 'k1',
        bucket_used: 'daily',
        bonus_bucket_id: 0,
        tier_name: 'T1',
        tier_index: 0,
        yesterday_cash_quota: 25 * 500000,
        effective_win_rate: 0.3,
        won: true,
        pool_item_id: 99,
        prize_category: 'DYNAMIC',
        prize_type: 'SUBSCRIPTION',
        prize_name: 'Pro Monthly',
        face_value_quota: 0,
        cost_value_quota: 10 * 500000,
        plan_id: 1,
        fulfillment_ref: 'subscription:1',
        created_at: 1800000000,
      },
      daily_quota: 0,
      bonus_quota: 2,
      next_effective_win_rate: 0.15,
    })

    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    try {
      render(
        <QueryClientProvider client={client}>
          <I18nextProvider i18n={i18n}>
            <DailyLottery />
          </I18nextProvider>
        </QueryClientProvider>
      )
      await user.click(await screen.findByRole('button', { name: 'Draw Now' }))
      const dialog = await screen.findByRole('dialog')
      expect(within(dialog).getByText(/Pro Monthly/)).toBeInTheDocument()
      const cachedPool = client.getQueryData<LotteryPoolTodayResponse>([
        'lottery',
        'pool',
        'today',
      ])
      expect(cachedPool?.dynamic_prizes[0].remain_qty).toBe(0)
      const cachedMe = client.getQueryData<{ state: LotteryUserState }>([
        'lottery',
        'me',
        undefined,
      ])
      expect(cachedMe?.state.dynamic_wins_today).toBe(1)
      expect(cachedMe?.state.wins_today).toBe(1)
      expect(cachedMe?.state.miss_streak_today).toBe(0)
      expect(
        within(dialog).queryByRole('button', { name: 'Draw again' })
      ).not.toBeInTheDocument()
    } finally {
      matchMedia.mockRestore()
    }
  })
})

describe('Lottery number formats', () => {
  it.each(['zhCN', 'zhTW', 'en', 'ja', 'fr', 'ru', 'vi', 'invalid_locale'])(
    'keeps small probabilities nonzero in %s',
    (language) => {
      const locale = toIntlLocale(language)
      expect(formatLotteryPercent(0.000005, locale)).not.toBe(
        formatLotteryPercent(0, locale)
      )
      expect(formatLotteryPercent(0.125, locale)).toBe(
        new Intl.NumberFormat(locale, {
          style: 'percent',
          maximumFractionDigits: 2,
        }).format(0.125)
      )
    }
  )
})
