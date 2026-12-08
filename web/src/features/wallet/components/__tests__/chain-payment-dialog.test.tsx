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

const metadata = {
  enabled: true,
  rate: '6.67',
  min: 0.001,
  max: 1000,
  order: null,
  networks: [
    { id: 'bep20', name: 'BSC', label: 'BEP20', enabled: true },
    { id: 'erc20', name: 'Ethereum', label: 'ERC20', enabled: true },
    { id: 'polygon', name: 'Polygon', label: 'PoS', enabled: true },
  ],
}
const order = {
  trade_no: 'MERCHANT-TEST',
  network: 'bep20',
  asset: 'USDT',
  address: '0x70997970c51812dc3a010c7d01b50e0d17dc79c8',
  address_scope: 'merchant',
  base_amount: '25.000',
  adjustment_amount: '0.01',
  amount: '25.01',
  credit_usd: '100',
  status: 'pending',
  expires_at: Math.floor(Date.now() / 1000) + 1800,
  tx_hash: '',
  review_required: false,
  review_tx: '',
}

it('shows only the final merchant payment amount and refreshes the wallet once after payment', async () => {
  let confirmed = false
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: String(url).startsWith('/api/user/chain-payment/')
        ? { ...order, status: confirmed ? 'success' : 'pending' }
        : metadata,
    },
  }))
  const post = vi.spyOn(api, 'post').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: String(url).endsWith('/quote')
        ? { base_amount: '25.000', credit_usd: '100' }
        : order,
    },
  }))
  const paid = vi.fn()
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ChainPaymentDialog
        open
        onOpenChange={vi.fn()}
        creditAmount={100}
        onPaid={paid}
      />
    </QueryClientProvider>
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Create recharge order' })
    ).toBeEnabled()
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(await screen.findByText(order.address)).toBeVisible()
  expect(screen.getByText('Payment amount')).toBeVisible()
  expect(screen.queryByText('Base payment amount')).not.toBeInTheDocument()
  expect(
    screen.queryByText('Order matching adjustment')
  ).not.toBeInTheDocument()
  expect(screen.queryByText('+0.01 USDT')).not.toBeInTheDocument()
  expect(screen.getByText('25.01')).toBeVisible()
  expect(screen.getByTitle('USDT deposit address').closest('svg')).toBeVisible()
  expect(
    screen.getByRole('timer', { name: 'Time remaining' })
  ).toHaveTextContent(/(?:29:5\d|30:00)/)
  expect(
    screen.getByRole('button', { name: 'Copy exact amount' })
  ).toBeVisible()
  expect(screen.getByText('Transfer the exact amount')).toBeVisible()
  expect(
    screen.getByText(/A different amount cannot be matched automatically/)
  ).toBeVisible()
  expect(post).toHaveBeenCalledWith('/api/user/chain-payment', {
    network: 'bep20',
    asset: 'USDT',
    credit_amount: '100',
  })
  expect(
    get.mock.calls.some(
      ([url]) => String(url) === '/api/user/chain-payment/MERCHANT-TEST'
    )
  ).toBe(true)
  confirmed = true
  await client.invalidateQueries({
    queryKey: ['merchant-payment-order', 'MERCHANT-TEST'],
  })
  expect(await screen.findByText('Payment successful')).toBeVisible()
  await waitFor(() => expect(paid).toHaveBeenCalledTimes(1))
})

it('submits the subscription plan ID without treating it as a balance recharge', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: metadata },
  })
  const post = vi.spyOn(api, 'post').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: String(url).endsWith('/quote')
        ? { base_amount: '25.000', credit_usd: '0' }
        : { ...order, plan_id: 8 },
    },
  }))
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <ChainPaymentDialog
        open
        onOpenChange={vi.fn()}
        planId={8}
        expectedPriceCNY={166.75}
      />
    </QueryClientProvider>
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Create recharge order' })
    ).toBeEnabled()
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(post).toHaveBeenCalledWith('/api/user/chain-payment', {
    network: 'bep20',
    asset: 'USDT',
    plan_id: 8,
    expected_price_cny: 166.75,
  })
})

it('offers U payment for subscriptions even when Alipay is disabled', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: metadata },
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { base_amount: '25.000', credit_usd: '0' } },
  })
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
        enableChain
        enableEpay={false}
        enableHupijiao={false}
      />
    </QueryClientProvider>
  )
  await userEvent.click(screen.getByRole('radio', { name: /U payment/ }))
  await userEvent.click(screen.getByRole('button', { name: 'Confirm Payment' }))
  expect(await screen.findByRole('dialog', { name: 'U payment' })).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Create recharge order' })
  ).toBeVisible()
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
        enableChain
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

  await userEvent.click(screen.getByRole('radio', { name: /U payment/ }))
  expect(screen.queryByText('¥0.00')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Confirm Payment' })).toBeVisible()
  await userEvent.click(screen.getByRole('radio', { name: /Alipay/ }))
  expect(screen.getByText('¥0.00')).toBeVisible()
  await userEvent.click(confirm)
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith('/api/subscription/epay/pay', {
      plan_id: 8,
      expected_price_cny: 166.75,
      payment_method: 'alipay',
    })
  )
})

it('hides the transfer address and QR code when the countdown reaches zero', async () => {
  let now = Date.now()
  vi.spyOn(Date, 'now').mockImplementation(() => now)
  const expiring = { ...order, expires_at: Math.floor(now / 1000) + 2 }
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: String(url).startsWith('/api/user/chain-payment/')
        ? expiring
        : metadata,
    },
  }))
  vi.spyOn(api, 'post').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: String(url).endsWith('/quote')
        ? { base_amount: '25.000', credit_usd: '100' }
        : expiring,
    },
  }))
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <ChainPaymentDialog open onOpenChange={vi.fn()} creditAmount={100} />
    </QueryClientProvider>
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Create recharge order' })
    ).toBeEnabled()
  )
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  try {
    await userEvent.click(
      screen.getByRole('button', { name: 'Create recharge order' })
    )
    expect(
      await screen.findByRole('timer', { name: 'Time remaining' })
    ).toHaveTextContent('00:02')
    now += 2000
    await act(async () => {
      vi.advanceTimersByTime(2000)
    })
    expect(
      screen.getByRole('timer', { name: 'Time remaining' })
    ).toHaveTextContent('00:00')
    expect(
      screen.getByText('Order expired. Do not transfer funds to this order.')
    ).toBeVisible()
    expect(screen.queryByTitle('USDT deposit address')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Copy exact amount' })
    ).not.toBeInTheDocument()
  } finally {
    vi.useRealTimers()
  }
})

it('shows a server order-limit rejection without displaying transfer details', async () => {
  const message =
    'You have an unpaid crypto order. Complete it or wait for it to expire before creating another.'
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: metadata },
  })
  vi.spyOn(api, 'post').mockImplementation(async (url) => ({
    data: String(url).endsWith('/quote')
      ? { success: true, data: { base_amount: '25.000', credit_usd: '100' } }
      : { success: false, message },
  }))
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <ChainPaymentDialog open onOpenChange={vi.fn()} creditAmount={100} />
    </QueryClientProvider>
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Create recharge order' })
    ).toBeEnabled()
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(await screen.findByRole('alert')).toHaveTextContent(message)
  expect(screen.queryByTitle('USDT deposit address')).not.toBeInTheDocument()
})
