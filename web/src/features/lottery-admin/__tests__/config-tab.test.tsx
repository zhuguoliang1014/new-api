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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { I18nextProvider } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import {
  previewDailyWinRate,
  previewDrawRate,
  previewTierFloor,
} from '@/features/lottery/lib/lottery-odds'
import i18n from '@/i18n/config'

import { getAdminLotteryConfig, saveAdminLotteryConfig } from '../api'
import { ConfigTab } from '../components/config-tab'
import type { LotteryConfigView } from '../types'

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: { quota_per_unit: 500000 } }),
}))
vi.mock('../api', () => ({
  getAdminLotteryConfig: vi.fn(),
  saveAdminLotteryConfig: vi.fn(),
}))
const rules: LotteryConfigView = {
  visibility: 'admin_only',
  draw_start_hour: 6,
  draw_start_minute: 15,
  min_pool_quota: 20 * 500000,
  max_pool_quota: 180 * 500000,
  pool_ratio: 0.1,
  allow_subsidy: false,
  max_subsidy_quota: 0,
  exclude_user_ids: [42],
  effective_mode: 'REMAINING_STOCK',
  base_win_rate: 0.1,
  max_win_rate: 0.2,
  min_win_rate_ratio: 0.5,
  tier_bonus_step: 0.05,
  draw_count_bonus_step: 0.03,
  fixed_win_decay_step: 0,
  dynamic_win_decay_step: 0,
  miss_bonus_from_floor: false,
  dynamic_win_limit_daily: 1,
  daily_win_limit: 0,
  tiers: [
    { name: 'First', min_cash_quota: 20 * 500000, daily_draws: 1 },
    { name: 'Second', min_cash_quota: 50 * 500000, daily_draws: 2 },
  ],
  order_bonus_rules: {
    topup_enabled: true,
    topup_min_cny: 30,
    topup_draws: 1,
    subscription_enabled: false,
    subscription_min_cny: 10,
    subscription_draws: 2,
    bonus_expire_days: 7,
  },
}
function renderConfig() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <ConfigTab />
      </I18nextProvider>
    </QueryClientProvider>
  )
  return userEvent.setup()
}
describe('Lottery configuration previews', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(getAdminLotteryConfig).mockResolvedValue({
      config: rules,
      balance_unit_price: 1,
    })
    vi.mocked(saveAdminLotteryConfig).mockImplementation(
      async (payload) => payload
    )
  })
  it('applies the tier step, per-draw step and cap before accumulating chances', () => {
    expect(previewDrawRate(rules, 1, 2)).toBeCloseTo(0.18)
    expect(previewDrawRate(rules, 1, 3)).toBe(0.2)
    expect(previewDailyWinRate(rules, 1, 0)).toBe(0)
    expect(previewDailyWinRate(rules, 1, 3)).toBeCloseTo(1 - 0.85 * 0.82 * 0.8)
  })
  it('keeps odds edits in a draft and saves the percentage once with the other rules intact', async () => {
    const user = renderConfig()
    const rate = await screen.findByLabelText('Base Win Rate (%)')
    const save = screen.getByRole('button', { name: 'Save Configuration' })
    expect(save).toBeDisabled()
    await user.click(screen.getByRole('button', { name: 'At least one win' }))
    expect(screen.getByText('30.3%')).toBeInTheDocument()
    await user.clear(rate)
    await user.type(rate, '12.5')
    await user.click(screen.getByRole('button', { name: 'Draw #2' }))
    expect(screen.getByText('15.5%')).toBeInTheDocument()
    expect(screen.getByText('20%')).toBeInTheDocument()
    await user.click(screen.getByRole('tab', { name: 'Budget' }))
    expect(screen.getByText('$100')).toBeInTheDocument()
    expect(saveAdminLotteryConfig).not.toHaveBeenCalled()
    await user.click(save)
    await waitFor(() =>
      expect(saveAdminLotteryConfig).toHaveBeenCalledWith({
        ...rules,
        base_win_rate: 0.125,
      })
    )
    expect(saveAdminLotteryConfig).toHaveBeenCalledTimes(1)
  })
  it('blocks invalid caps and previews both budget bounds without saving', async () => {
    const user = renderConfig()
    const cap = await screen.findByLabelText('Max Win Rate Cap (%)')
    await user.clear(cap)
    await user.type(cap, '5')
    expect(screen.getByRole('alert')).toHaveTextContent(
      'The cap cannot be lower'
    )
    expect(
      screen.getByRole('button', { name: 'Save Configuration' })
    ).toBeDisabled()
    await user.click(screen.getByRole('tab', { name: 'Budget' }))
    const cash = screen.getByLabelText('Yesterday Net Cash (USD)')
    await user.clear(cash)
    await user.type(cash, '100')
    expect(screen.getByText('$20')).toBeInTheDocument()
    await user.clear(cash)
    await user.type(cash, '5000')
    expect(screen.getByText('$180')).toBeInTheDocument()
    expect(saveAdminLotteryConfig).not.toHaveBeenCalled()
  })
  it('previews tier-relative floors and saves win decay and daily win limit settings', async () => {
    const decayRules: LotteryConfigView = {
      ...rules,
      base_win_rate: 0.3,
      max_win_rate: 0.7,
      tier_bonus_step: 0.05,
      min_win_rate_ratio: 0.5,
      fixed_win_decay_step: 0.1,
      dynamic_win_decay_step: 0.25,
    }
    expect(previewTierFloor(decayRules, 0)).toBeCloseTo(0.15)
    expect(previewTierFloor(decayRules, 1)).toBeCloseTo(0.175)
    expect(
      previewDrawRate(decayRules, 0, 1, { fixedWins: 1 })
    ).toBeCloseTo(0.2)
    expect(
      previewDrawRate(decayRules, 1, 1, { dynamicWins: 1 })
    ).toBeCloseTo(0.175)
    expect(
      previewDrawRate(
        { ...decayRules, draw_count_bonus_step: 0.05 },
        0,
        3,
        { dynamicWins: 1 }
      )
    ).toBeCloseTo(0.15)
    expect(
      previewDrawRate(
        {
          ...decayRules,
          draw_count_bonus_step: 0.05,
          miss_bonus_from_floor: true,
        },
        0,
        3,
        { dynamicWins: 1 }
      )
    ).toBeCloseTo(0.25)
    expect(
      previewDrawRate(
        { ...decayRules, daily_win_limit: 1 },
        0,
        1,
        { fixedWins: 1 }
      )
    ).toBe(0)

    vi.mocked(getAdminLotteryConfig).mockResolvedValue({
      config: decayRules,
      balance_unit_price: 1,
    })
    const user = renderConfig()
    await user.click(
      await screen.findByRole('button', { name: 'After 1 fixed win' })
    )
    expect(screen.getByText('20%')).toBeInTheDocument()
    expect(screen.getByText('25%')).toBeInTheDocument()
    await user.click(
      screen.getByRole('button', { name: 'After 1 dynamic win' })
    )
    expect(screen.getByText('15%')).toBeInTheDocument()
    expect(screen.getByText('17.5%')).toBeInTheDocument()
    await user.click(
      screen.getByRole('button', { name: 'After 1 dynamic + 2 misses' })
    )
    expect(screen.getByText('15%')).toBeInTheDocument()
    expect(screen.getByText('17.5%')).toBeInTheDocument()
    await user.click(
      screen.getByRole('switch', { name: 'Miss Bonus Starts From Floor' })
    )
    expect(screen.getByText('21%')).toBeInTheDocument()
    expect(screen.getByText('23.5%')).toBeInTheDocument()

    const floorInput = screen.getByLabelText('Min Win Rate Floor (% of Tier)')
    await user.clear(floorInput)
    await user.type(floorInput, '40')
    const limitInput = screen.getByLabelText(
      'Daily Win Limit / User (0 = Unlimited)'
    )
    await user.clear(limitInput)
    await user.type(limitInput, '3')
    await user.click(screen.getByRole('button', { name: 'Save Configuration' }))
    await waitFor(() =>
      expect(saveAdminLotteryConfig).toHaveBeenCalledWith({
        ...decayRules,
        miss_bonus_from_floor: true,
        min_win_rate_ratio: 0.4,
        daily_win_limit: 3,
      })
    )
  })
})
