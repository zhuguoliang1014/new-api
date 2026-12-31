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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { I18nextProvider } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import i18n from '@/i18n/config'

import {
  getAdminLotteryPoolToday,
  previewReplenishLotteryPool,
  replenishAdminLotteryPool,
} from '../api'
import { TodayPoolTab } from '../components/today-pool-tab'
import type { AdminPoolDetailResponse, PoolSimulationResult } from '../types'

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: { quota_per_unit: 500000 } }),
}))
vi.mock('../api', () => ({
  getAdminLotteryPoolToday: vi.fn(),
  generateAdminLotteryPool: vi.fn(),
  simulateAdminLotteryPool: vi.fn(),
  previewReplenishLotteryPool: vi.fn(),
  replenishAdminLotteryPool: vi.fn(),
}))

const exhaustedPool: AdminPoolDetailResponse = {
  pool: {
    id: 1,
    period_date: '2026-12-31',
    yesterday_net_cash_quota: 500 * 500000,
    pool_ratio: 0.1,
    initial_pool_quota: 50 * 500000,
    clamped_pool_quota: 50 * 500000,
    carryover_in_quota: 0,
    total_budget_quota: 50 * 500000,
    subsidy_used_quota: 0,
    allocated_quota: 50 * 500000,
    next_carryover_quota: 0,
    has_dynamic_prizes: false,
    banner_notice: '',
    status: 'ready',
    generated_at: 1800000000,
  },
  notes: [],
  items: [],
  budget_plus_subsidy: 50 * 500000,
  issued_fixed_quota: 50 * 500000,
  issued_dynamic_quota: 0,
  remaining_or_expired_quota: 0,
  next_carryover_quota: 0,
  reconciliation_diff: 0,
  total_draws: 10,
  total_wins: 5,
  open_status: 'open',
  opens_at_unix: 1800000000,
  can_regenerate: false,
  can_replenish: true,
  is_exhausted: true,
}

const samplePreview: PoolSimulationResult = {
  period_date: '2026-12-31',
  yesterday_net_cash_quota: 0,
  pool_ratio: 0,
  initial_pool_quota: 0,
  clamped_pool_quota: 50 * 500000,
  carryover_in_quota: 0,
  total_budget_quota: 50 * 500000,
  subsidy_used_quota: 0,
  allocated_quota: 48 * 500000,
  next_carryover_quota: 2 * 500000,
  has_dynamic_prizes: false,
  banner_notice: '',
  items: [
    {
      prize_id: 1,
      category: 'FIXED',
      prize_type: 'GIFT_BALANCE',
      sku_code: 'fix_2',
      name: 'Gift $2',
      plan_id: 0,
      face_value_quota: 2 * 500000,
      cost_value_quota: 2 * 500000,
      total_qty: 24,
      weight: 10,
      is_highlight: false,
      allocation_reason: 'ok',
      sort_order: 0,
      min_yesterday_cash_quota: 0,
      exclude_bonus_draw: false,
    },
  ],
  skipped_items: [],
  notes: [],
  reconciliation_diff: 0,
}

function renderTodayPool() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <TodayPoolTab />
      </I18nextProvider>
    </QueryClientProvider>
  )
  return userEvent.setup()
}

describe('TodayPoolTab replenish workflow', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(getAdminLotteryPoolToday).mockResolvedValue(exhaustedPool)
    vi.mocked(previewReplenishLotteryPool).mockResolvedValue(samplePreview)
    vi.mocked(replenishAdminLotteryPool).mockResolvedValue({
      detail: { ...exhaustedPool, is_exhausted: false },
      preview: samplePreview,
    })
  })

  it('shows exhausted banner, requires fresh preview after editing budget, and confirms replenish', async () => {
    const user = renderTodayPool()
    expect(
      await screen.findByText(/Today's prize pool is exhausted/)
    ).toBeInTheDocument()

    const replenishButtons = screen.getAllByRole('button', {
      name: 'Replenish Pool',
    })
    await user.click(replenishButtons[0])

    const dialog = within(await screen.findByRole('dialog'))
    await user.click(dialog.getByRole('button', { name: 'Preview Allocation' }))
    expect(await dialog.findByText('+24')).toBeInTheDocument()
    expect(dialog.getByText(/Unused \(discarded\): \$2/)).toBeInTheDocument()

    // Editing budget invalidates stale preview.
    const input = dialog.getByLabelText('Additional Budget (USD)')
    await user.clear(input)
    await user.type(input, '30')
    expect(
      dialog.queryByRole('button', { name: 'Confirm Replenish' })
    ).not.toBeInTheDocument()

    await user.click(dialog.getByRole('button', { name: 'Preview Allocation' }))
    await user.click(
      await dialog.findByRole('button', { name: 'Confirm Replenish' })
    )
    await waitFor(() =>
      expect(replenishAdminLotteryPool).toHaveBeenCalledWith({
        period_date: undefined,
        budget_quota: 30 * 500000,
      })
    )
  })
})
