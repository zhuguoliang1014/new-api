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
import { expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { USDTRechargeCard } from '../usdt-recharge-card'

it('shows the exact order address and amount, then refreshes the wallet after confirmation', async () => {
  const queryClient = new QueryClient()
  const refreshBalance = vi.fn(async () => {})
  const order = {
    trade_no: 'USDT-TEST',
    address: '0x70997970c51812dc3a010c7d01b50e0d17dc79c8',
    amount: '2.50',
    credit_usd: '3.25',
    status: 'pending',
    expires_at: Math.floor(Date.now() / 1000) + 1800,
    review_required: false,
    review_tx: '',
    tx_hash: '',
  }
  const recharge = { enabled: true, min: 1, max: 100, rate: '1.3', order: null }
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: recharge },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: order },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <USDTRechargeCard userId={7} refreshBalance={refreshBalance} />
    </QueryClientProvider>
  )

  await userEvent.type(await screen.findByRole('spinbutton'), '2.50')
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(post).toHaveBeenCalledWith('/api/user/topup/usdt', { amount: '2.5' })
  expect(await screen.findByText(order.address)).toBeVisible()
  expect(screen.getByText(/Send exactly 2.50 USDT/)).toBeVisible()
  expect(refreshBalance).not.toHaveBeenCalled()

  get.mockResolvedValue({
    data: {
      success: true,
      data: { ...recharge, order: { ...order, status: 'success' } },
    },
  })
  await queryClient.invalidateQueries({ queryKey: ['wallet-usdt-recharge', 7] })
  expect(await screen.findByText('USDT recharge completed')).toBeVisible()
  expect(screen.queryByText(order.address)).not.toBeInTheDocument()
  await waitFor(() => expect(refreshBalance).toHaveBeenCalledTimes(1))
})

it('previews multiple networks and a complete order without calling payment APIs or changing balance', async () => {
  const queryClient = new QueryClient()
  const refreshBalance = vi.fn(async () => {})
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        rate: '6.658',
        usdt_cny: '6.658',
        cny_per_credit: '1',
        quote_source: 'CoinGecko',
        quote_updated_at: Math.floor(Date.now() / 1000),
      },
    },
  })
  const post = vi.spyOn(api, 'post')
  render(
    <QueryClientProvider client={queryClient}>
      <USDTRechargeCard userId={7} refreshBalance={refreshBalance} preview />
    </QueryClientProvider>
  )
  expect(
    await screen.findByRole('spinbutton', { name: 'USDT amount' })
  ).toHaveValue(25)
  await userEvent.click(screen.getByRole('radio', { name: /TRON/ }))
  await userEvent.clear(screen.getByRole('spinbutton'))
  await userEvent.type(screen.getByRole('spinbutton'), '10')
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(
    await screen.findByText('T9yD14Nj9j7xAB4dbGeiX9h8unkKHxuWwb')
  ).toBeVisible()
  expect(screen.getByRole('radio', { name: /Ethereum/ })).toHaveAttribute(
    'aria-disabled',
    'true'
  )
  expect(
    screen.getByText('Preview payment: 10.00 USDT on TRC20.')
  ).toBeInTheDocument()
  await userEvent.click(
    screen.getByRole('button', { name: 'Simulate payment confirmation' })
  )
  expect(await screen.findByText('USDT recharge completed')).toBeVisible()
  expect(refreshBalance).not.toHaveBeenCalled()
  expect(
    get.mock.calls.every(([url]) => url === '/api/user/topup/usdt/quote')
  ).toBe(true)
  expect(post).not.toHaveBeenCalled()
  await userEvent.click(screen.getByRole('button', { name: 'Restart preview' }))
  expect(await screen.findByRole('spinbutton')).toBeVisible()
  expect(screen.queryByText('USDT recharge completed')).not.toBeInTheDocument()
})

it('keeps real disabled payment configuration disabled and offers a local preview separately', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: { enabled: false, min: 1, max: 100, rate: '0', order: null },
    },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  expect(await screen.findByText('USDT recharge is unavailable')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Open local payment preview' })
  ).toBeVisible()
  expect(
    screen.queryByRole('button', { name: 'Create recharge order' })
  ).not.toBeInTheDocument()
})

it('does not allow a preview request to bypass real payment configuration in production', async () => {
  vi.stubEnv('DEV', false)
  try {
    const get = vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: { enabled: false, min: 1, max: 100, rate: '0', order: null },
      },
    })
    render(
      <QueryClientProvider client={new QueryClient()}>
        <USDTRechargeCard
          userId={7}
          refreshBalance={vi.fn(async () => {})}
          preview
        />
      </QueryClientProvider>
    )
    expect(
      await screen.findByText('USDT recharge is unavailable')
    ).toBeVisible()
    expect(get).toHaveBeenCalled()
    expect(
      screen.queryByRole('button', { name: 'Open local payment preview' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('radio', { name: /TRON/ })
    ).not.toBeInTheDocument()
  } finally {
    vi.unstubAllEnvs()
  }
})

it('keeps the order credit locked when the market quote changes while payment is pending', async () => {
  const client = new QueryClient()
  const order = {
    trade_no: 'LOCKED-QUOTE',
    address: '0x70997970c51812dc3a010c7d01b50e0d17dc79c8',
    amount: '25.00',
    credit_usd: '166.45',
    status: 'pending',
    expires_at: Math.floor(Date.now() / 1000) + 1800,
    review_required: false,
    review_tx: '',
    tx_hash: '',
  }
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        enabled: true,
        min: 1,
        max: 100,
        rate: '6.658',
        usdt_cny: '6.658',
        order,
      },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  expect(await screen.findByText('$166.45')).toBeVisible()
  get.mockResolvedValue({
    data: {
      success: true,
      data: {
        enabled: true,
        min: 1,
        max: 100,
        rate: '7',
        usdt_cny: '7',
        order,
      },
    },
  })
  await client.invalidateQueries({ queryKey: ['wallet-usdt-recharge', 7] })
  expect(screen.getByText('$166.45')).toBeVisible()
  expect(screen.getByText('6.658')).toBeVisible()
  expect(screen.queryByText('$175')).not.toBeInTheDocument()
  expect(
    screen.getByText('This order uses its locked rate until it expires.')
  ).toBeVisible()
})

it('refreshes the CNY market quote and estimate before creating a preview order', async () => {
  const client = new QueryClient()
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        rate: '6.658',
        usdt_cny: '6.658',
        cny_per_credit: '1',
        quote_source: 'CoinGecko',
        quote_updated_at: Math.floor(Date.now() / 1000),
      },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <USDTRechargeCard
        userId={7}
        refreshBalance={vi.fn(async () => {})}
        preview
      />
    </QueryClientProvider>
  )
  expect(await screen.findByText('$166.45')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Copy deposit address' })
  ).toBeVisible()
  get.mockResolvedValue({
    data: {
      success: true,
      data: {
        rate: '6.7',
        usdt_cny: '6.7',
        cny_per_credit: '1',
        quote_source: 'CoinGecko',
        quote_updated_at: Math.floor(Date.now() / 1000),
      },
    },
  })
  await userEvent.click(
    screen.getByRole('button', { name: 'Refresh network status' })
  )
  expect(await screen.findByText('$167.5')).toBeVisible()
})
