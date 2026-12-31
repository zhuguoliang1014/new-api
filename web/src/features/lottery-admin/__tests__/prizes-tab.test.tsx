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

import i18n from '@/i18n/config'

import { listAdminLotteryPrizes, updateAdminLotteryPrize } from '../api'
import { PrizesTab } from '../components/prizes-tab'

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: { quota_per_unit: 500000 } }),
}))

vi.mock('../api', () => ({
  listAdminLotteryPrizes: vi.fn(),
  createAdminLotteryPrize: vi.fn(),
  updateAdminLotteryPrize: vi.fn(),
  deleteAdminLotteryPrize: vi.fn(),
}))

describe('PrizesTab safeguard and localized selects', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(updateAdminLotteryPrize).mockResolvedValue({} as never)
    vi.mocked(listAdminLotteryPrizes).mockResolvedValue({
      balance_unit_price: 1,
      plans: [
        {
          id: 35,
          title: 'Legacy Double 11',
          price_cny: 450,
          suggested_cost_quota: 225000000,
          enabled: false,
        },
        {
          id: 49,
          title: 'Astra Plan',
          price_cny: 49,
          suggested_cost_quota: 24500000,
          enabled: true,
        },
      ],
      prizes: [
        {
          id: 2,
          category: 'DYNAMIC',
          prize_type: 'GIFT_BALANCE',
          sku_code: '',
          name: '$20 Gift Balance',
          plan_id: 35,
          face_value_quota: 10000000,
          cost_value_quota: 10000000,
          max_quantity: 1,
          min_quantity: 0,
          budget_ratio: 0,
          weight: 6,
          is_active: true,
          sort_order: 20,
          min_yesterday_cash_quota: 0,
          exclude_bonus_draw: false,
          release_schedule_json: '[{"hour":9,"minute":0,"ratio":1}]',
          created_at: 1,
          updated_at: 1,
        },
      ],
    })
  })

  it('clears stale plan_id when saving a GIFT_BALANCE prize and renders localized labels', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })

    render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <PrizesTab />
        </I18nextProvider>
      </QueryClientProvider>
    )

    expect(await screen.findByText('$20 Gift Balance')).toBeInTheDocument()
    expect(screen.getByText('Dynamic Prize')).toBeInTheDocument()
    expect(screen.getByText('Gift Balance')).toBeInTheDocument()
    expect(screen.queryByText('GIFT_BALANCE')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Edit prize' }))
    expect(await screen.findByText('Edit Prize')).toBeInTheDocument()
    expect(screen.queryByText('35')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Save Prize' }))
    await waitFor(() => {
      expect(updateAdminLotteryPrize).toHaveBeenCalledWith(
        2,
        expect.objectContaining({
          prize_type: 'GIFT_BALANCE',
          plan_id: 0,
          release_schedule_json: '[{"hour":9,"minute":0,"ratio":1}]',
          min_quantity: 0,
          budget_ratio: 0,
        })
      )
    })
  })

  it('saves min_yesterday_cash_quota and exclude_bonus_draw when bonus draws are disabled', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })

    render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <PrizesTab />
        </I18nextProvider>
      </QueryClientProvider>
    )

    await user.click(await screen.findByRole('button', { name: 'Edit prize' }))
    const minSpendInput = await screen.findByLabelText(
      'Min Yesterday Spend (USD, 0 = Any)'
    )
    await user.clear(minSpendInput)
    await user.type(minSpendInput, '30')

    const allowBonusSwitch = screen.getByRole('switch', {
      name: 'Allow Bonus Draws',
    })
    await user.click(allowBonusSwitch)

    await user.click(screen.getByRole('button', { name: 'Save Prize' }))
    await waitFor(() => {
      expect(updateAdminLotteryPrize).toHaveBeenCalledWith(
        2,
        expect.objectContaining({
          min_yesterday_cash_quota: 30 * 500000,
          exclude_bonus_draw: true,
        })
      )
    })
  })
  it('shows the floor cost before saving a small balance prize', async () => {
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <PrizesTab />
        </I18nextProvider>
      </QueryClientProvider>
    )
    await user.click(
      await screen.findByRole('button', { name: 'Add Fixed Prize' })
    )
    const face = screen.getByLabelText('Face Value (USD)')
    await user.clear(face)
    await user.type(face, '0.35')
    const floor = screen.getByLabelText('Min Floor Quantity')
    await user.clear(floor)
    await user.type(floor, '20')
    expect(screen.getByText(/20 × \$0\.35 = \$7/)).toBeInTheDocument()
    expect(screen.getByLabelText('Pool Cost Value (USD)')).toBeDisabled()
    expect(updateAdminLotteryPrize).not.toHaveBeenCalled()
  })
})
