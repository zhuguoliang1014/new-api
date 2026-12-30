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
import { I18nextProvider } from 'react-i18next'
import { describe, expect, it } from 'vitest'

import { LotteryDrawGift } from '@/features/subscriptions/components/lottery-draw-gift'
import i18n from '@/i18n/config'

import {
  computeSubscriptionLotteryDraws,
  computeTopupLotteryDraws,
} from '../lib/lottery-bonus'

describe('lottery order bonus calculations & gift card', () => {
  it('prefers per-plan lottery_draws over global rules and multiplies by quantity', () => {
    const rules = {
      subscription_enabled: true,
      subscription_min_cny: 10,
      subscription_draws: 5,
    }
    expect(
      computeSubscriptionLotteryDraws(
        { lottery_draws: 2, price_cny: 30 },
        3,
        rules,
        90
      )
    ).toBe(6)
    expect(
      computeSubscriptionLotteryDraws(
        { lottery_draws: 0, price_cny: 30 },
        2,
        rules,
        60
      )
    ).toBe(5)
    expect(
      computeSubscriptionLotteryDraws(
        { lottery_draws: 0, price_cny: 5 },
        1,
        rules,
        5
      )
    ).toBe(0)
    expect(
      computeSubscriptionLotteryDraws(
        { lottery_draws: 2, price_cny: 30 },
        0,
        rules,
        0
      )
    ).toBe(0)
    expect(
      computeSubscriptionLotteryDraws(
        { lottery_draws: 2, price_cny: 30 },
        -2,
        rules,
        -60
      )
    ).toBe(0)
    expect(
      computeSubscriptionLotteryDraws(
        { lottery_draws: 2, price_cny: 30 },
        Number.NaN,
        rules,
        30
      )
    ).toBe(0)
  })

  it('computes top-up bonus qualification', () => {
    expect(
      computeTopupLotteryDraws(100, { topup_enabled: false }).enabled
    ).toBe(false)
    const below = computeTopupLotteryDraws(20, {
      topup_enabled: true,
      topup_min_cny: 50,
      topup_draws: 2,
    })
    expect(below).toEqual({
      enabled: true,
      minCNY: 50,
      draws: 2,
      qualified: false,
    })
    const met = computeTopupLotteryDraws(50, {
      topup_enabled: true,
      topup_min_cny: 50,
      topup_draws: 2,
    })
    expect(met.qualified).toBe(true)
    expect(met.draws).toBe(2)
  })

  it('renders LotteryDrawGift only when count > 0', () => {
    const { container, rerender } = render(
      <I18nextProvider i18n={i18n}>
        <LotteryDrawGift count={0} />
      </I18nextProvider>
    )
    expect(container).toBeEmptyDOMElement()

    rerender(
      <I18nextProvider i18n={i18n}>
        <LotteryDrawGift count={3} />
      </I18nextProvider>
    )
    expect(screen.getByText('Bonus lottery draws')).toBeInTheDocument()
    expect(screen.getByText('3 draws')).toBeInTheDocument()
  })
})
