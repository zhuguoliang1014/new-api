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
import { expect, it } from 'vitest'

import type { USDTOrder } from '../../types'
import { USDTRechargeCard } from '../usdt-recharge-card'

const order: USDTOrder = {
  trade_no: 'USDT-TEST',
  pay_url: 'https://pay.example/pay/checkout/FixtureTrade000001',
  network: 'arbitrum',
  asset: 'USDT',
  address: `0x${'7'.repeat(40)}`,
  amount: '0.132481',
  credit_usd: '1.02',
  bonus_usd: '0.02',
  amount_cny: '1.00',
  status: 'pending',
  expires_at: Math.floor(Date.now() / 1000) + 1800,
  tx_hash: '',
  review_tx: '',
  review_required: false,
}

it('keeps transfer instructions in the gateway and shows the selected network, bonus and total', () => {
  render(
    <USDTRechargeCard
      order={order}
      networks={[
        {
          id: 'arbitrum',
          name: 'Arbitrum One',
          label: 'Arbitrum',
          enabled: true,
        },
      ]}
      preview={false}
    />
  )
  expect(screen.queryByText(order.address)).not.toBeInTheDocument()
  expect(screen.queryByText(/0\.132481/)).not.toBeInTheDocument()
  expect(screen.getByText(/Arbitrum One/)).toBeVisible()
  expect(screen.getByText('+$0.02')).toBeVisible()
  expect(screen.getByText('$1.02')).toBeVisible()
  expect(screen.getByRole('link', { name: 'Pay now' })).toHaveAttribute(
    'href',
    order.pay_url
  )
})

it.each(['expired', 'success', 'canceled', 'failed'] as const)(
  'hides transfer instructions after %s',
  (status) => {
    render(
      <USDTRechargeCard
        order={{ ...order, status }}
        networks={[]}
        preview={false}
      />
    )
    expect(screen.queryByText(order.address)).not.toBeInTheDocument()
    expect(
      screen.queryByRole('link', { name: 'Pay now' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Copy exact amount' })
    ).not.toBeInTheDocument()
    expect(screen.queryByTitle('USDT deposit address')).not.toBeInTheDocument()
  }
)

it.each([
  ['bep20', 'https://bscscan.com/tx/'],
  ['erc20', 'https://etherscan.io/tx/'],
  ['polygon', 'https://polygonscan.com/tx/'],
  ['arbitrum', 'https://arbiscan.io/tx/'],
  ['trc20', 'https://tronscan.org/#/transaction/'],
] as const)(
  'links successful and review receipts to the original %s explorer',
  (network, explorer) => {
    const view = render(
      <USDTRechargeCard
        order={{ ...order, network, status: 'success', tx_hash: '0x123' }}
        networks={[]}
        preview={false}
      />
    )
    expect(
      screen.getByRole('link', { name: 'View transaction' })
    ).toHaveAttribute('href', `${explorer}0x123`)
    view.rerender(
      <USDTRechargeCard
        order={{ ...order, network, review_required: true, review_tx: '0x456' }}
        networks={[]}
        preview={false}
      />
    )
    expect(
      screen.getByRole('link', { name: 'View transaction' })
    ).toHaveAttribute('href', `${explorer}0x456`)
    expect(screen.getByText(/transfer needs review/)).toBeVisible()
    expect(screen.queryByText(order.address)).not.toBeInTheDocument()
    expect(
      screen.queryByRole('link', { name: 'Pay now' })
    ).not.toBeInTheDocument()
  }
)

it.each([{ network: 'trc20' as const }, { asset: 'USDC' as const }])(
  'never prompts for a retired payment method',
  (fields) => {
    render(
      <USDTRechargeCard
        order={{ ...order, ...fields }}
        networks={[]}
        preview={false}
      />
    )
    expect(screen.queryByText(order.address)).not.toBeInTheDocument()
    expect(
      screen.queryByRole('link', { name: 'Pay now' })
    ).not.toBeInTheDocument()
  }
)
