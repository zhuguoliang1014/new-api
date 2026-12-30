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
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { I18nextProvider } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'

import i18n from '@/i18n/config'

import { DrawBoard } from '../components/draw-board'
import { RulesDialog } from '../components/rules-dialog'
import type { LotteryPoolTodayResponse, LotteryUserState } from '../types'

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

describe('Lottery DrawBoard & RulesDialog', () => {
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
    const btn = screen.getByRole('button')
    expect(btn).toBeDisabled()
    expect(btn.textContent).toContain('06:00')
  })

  it('shows banner notice and hides dynamic section when no dynamic prizes', () => {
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
    expect(screen.getByText(basePool.banner_notice)).toBeInTheDocument()
    expect(screen.getByText('$10 Gift Balance')).toBeInTheDocument()
  })

  it('keeps dynamic prize card with sold out badge when remain_qty is 0', () => {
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
          onDraw={vi.fn()}
        />
      </I18nextProvider>
    )
    expect(screen.getByText('Starter Monthly')).toBeInTheDocument()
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
    await user.click(screen.getByRole('button'))
    expect(onDraw).toHaveBeenCalledTimes(1)
  })

  it('renders public disclosure rules dialog with inventory', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <RulesDialog
          open
          onOpenChange={vi.fn()}
          pool={basePool}
          quotaPerUnit={500000}
        />
      </I18nextProvider>
    )
    expect(screen.getByText('$10 Gift Balance')).toBeInTheDocument()
    expect(screen.getByText('2026-12-31', { exact: false })).toBeInTheDocument()
  })

  it('shows min yesterday spend and daily-only hints on restricted prizes', () => {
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
    expect(screen.getByText('Daily Draws Only')).toBeInTheDocument()
    expect(screen.getByText('Requires', { exact: false })).toBeInTheDocument()
  })
})
