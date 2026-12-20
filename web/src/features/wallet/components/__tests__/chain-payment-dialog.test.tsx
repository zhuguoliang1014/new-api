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
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { LocalSubscriptionPurchaseDialog } from '@/features/my-wallet/components/local-subscription-purchase-dialog'
import type { PlanRecord } from '@/features/subscriptions/types'
import { api } from '@/lib/api'

import { ChainPaymentDialog } from '../chain-payment-dialog'

const order = {
  trade_no: 'MERCHANT-TEST',
  pay_url: 'https://pay.example/pay/checkout/FixtureTrade000001',
  network: 'bep20',
  asset: 'USDT',
  address: '0x70997970c51812dc3a010c7d01b50e0d17dc79c8',
  address_scope: 'merchant',
  base_amount: '25.000',
  adjustment_amount: '0.01',
  amount: '25.01',
  credit_usd: '101.5',
  bonus_usd: '1.50',
  amount_cny: '100.00',
  status: 'pending',
  expires_at: Math.floor(Date.now() / 1000) + 1800,
  tx_hash: '',
  review_required: false,
  review_tx: '',
} as const

it('waits for the hosted checkout and refreshes the wallet once after payment', async () => {
  let confirmed = false
  const get = vi.spyOn(api, 'get').mockImplementation(async () => ({
    data: {
      success: true,
      data: { ...order, status: confirmed ? 'success' : 'pending' },
    },
  }))
  const paid = vi.fn()
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ChainPaymentDialog order={order} onClose={vi.fn()} onPaid={paid} />
    </QueryClientProvider>
  )
  expect(await screen.findByRole('link', { name: 'Pay now' })).toHaveAttribute(
    'href',
    order.pay_url
  )
  expect(screen.getByText('+$1.50')).toBeVisible()
  expect(screen.getByText('$101.50')).toBeVisible()
  expect(screen.queryByText(order.address)).not.toBeInTheDocument()
  expect(screen.queryByText('25.01')).not.toBeInTheDocument()
  expect(screen.getByRole('timer', { name: 'Time remaining' })).toBeVisible()
  expect(
    get.mock.calls.every(
      ([url]) => url === '/api/user/chain-payment/MERCHANT-TEST'
    )
  ).toBe(true)
  confirmed = true
  await act(async () => {
    await client.invalidateQueries({
      queryKey: ['merchant-payment-order', 'MERCHANT-TEST'],
    })
  })
  expect(await screen.findByText('Payment successful')).toBeVisible()
  expect(
    screen.queryByRole('link', { name: 'Pay now' })
  ).not.toBeInTheDocument()
  await waitFor(() => expect(paid).toHaveBeenCalledTimes(1))
})

it('does not offer USDT for subscriptions when Alipay is disabled', () => {
  const plan = {
    plan: {
      id: 8,
      title: 'USDT plan',
      price_cny: 166.75,
      price_amount: 25,
      currency: 'USD',
      duration_unit: 'month',
      duration_value: 1,
      quota_reset_period: 'never',
      enabled: true,
      total_amount: 1000000,
    },
  } as PlanRecord
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <LocalSubscriptionPurchaseDialog
        open
        onOpenChange={vi.fn()}
        plan={plan}
        enableEpay={false}
        enableHupijiao={false}
      />
    </QueryClientProvider>
  )
  expect(
    screen.queryByRole('radio', { name: /U payment/ })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: /Confirm Payment/ })
  ).not.toBeInTheDocument()
})

it('shows the subscription Alipay fee as waived and submits the unchanged plan price', async () => {
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { message: 'rejected' } })
  const plan = {
    plan: {
      id: 8,
      title: 'Fee preview plan',
      freeze_cards: 2,
      price_cny: 166.75,
      price_amount: 25,
      currency: 'USD',
      duration_unit: 'month',
      duration_value: 1,
      quota_reset_period: 'never',
      enabled: true,
      total_amount: 1000000,
    },
  } as PlanRecord
  render(
    <QueryClientProvider client={new QueryClient()}>
      <LocalSubscriptionPurchaseDialog
        open
        onOpenChange={vi.fn()}
        plan={plan}
        enableEpay
        enableHupijiao={false}
      />
    </QueryClientProvider>
  )
  expect(screen.getByRole('radio', { name: /Alipay/ })).toBeVisible()
  const gift = screen.getByRole('region', { name: 'Bonus freeze cards' })
  expect(within(gift).getByText('Complimentary')).toBeVisible()
  expect(within(gift).getByText('2 cards')).toBeVisible()
  const fee = screen.getByText('¥2.67')
  expect(fee.tagName).toBe('DEL')
  expect(screen.getByText('¥0.00')).toBeVisible()
  expect(
    screen.getByText(
      'The platform covers the 1.6% service fee. You pay no additional fee for now.'
    )
  ).toBeVisible()
  const confirm = screen.getByRole('button', { name: /Confirm Payment/ })
  expect(confirm).toHaveTextContent('¥166.75')
  expect(confirm).toHaveClass('h-10', 'w-full')

  expect(
    screen.queryByRole('radio', { name: /U payment/ })
  ).not.toBeInTheDocument()
  await userEvent.click(confirm)
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith('/api/subscription/epay/pay', {
      plan_id: 8,
      expected_price_cny: 166.75,
      payment_method: 'alipay',
    })
  )
})

it('does not reopen a checkout past its original deadline', () => {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ChainPaymentDialog
        order={{ ...order, expires_at: Math.floor(Date.now() / 1000) - 1 }}
        onClose={vi.fn()}
        preview
      />
    </QueryClientProvider>
  )
  expect(screen.getByText('Order expired, please order again')).toBeVisible()
  expect(
    screen.queryByRole('link', { name: 'Pay now' })
  ).not.toBeInTheDocument()
})
