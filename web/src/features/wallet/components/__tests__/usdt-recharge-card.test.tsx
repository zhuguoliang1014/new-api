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
  expect(post).toHaveBeenCalledWith('/api/user/topup/usdt', {
    amount: '2.5',
    network: 'bep20',
    asset: 'USDT',
  })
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
  expect(await screen.findByText('Crypto recharge completed')).toBeVisible()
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
        ...multiNetworkInfo,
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
    screen.getByRole('button', { name: 'Copy deposit address' })
  ).toBeVisible()
  expect(screen.getByRole('radio', { name: /Ethereum/ })).not.toHaveAttribute(
    'aria-disabled',
    'true'
  )
  expect(
    screen.getByText('Preview payment: 10.000 USDT on TRC20.')
  ).toBeInTheDocument()
  await userEvent.click(
    screen.getByRole('button', { name: 'Simulate payment confirmation' })
  )
  expect(await screen.findByText('Crypto recharge completed')).toBeVisible()
  expect(refreshBalance).not.toHaveBeenCalled()
  expect(
    get.mock.calls.every(([url]) =>
      String(url).startsWith('/api/user/topup/usdt?')
    )
  ).toBe(true)
  expect(post).not.toHaveBeenCalled()
  await userEvent.click(screen.getByRole('button', { name: 'Restart preview' }))
  expect(await screen.findByRole('spinbutton')).toBeVisible()
  expect(
    screen.queryByText('Crypto recharge completed')
  ).not.toBeInTheDocument()
})

const networks = [
  { id: 'bep20', name: 'BNB Smart Chain', label: 'BEP20', enabled: true },
  { id: 'erc20', name: 'Ethereum', label: 'ERC20', enabled: true },
  { id: 'polygon', name: 'Polygon PoS', label: 'Polygon', enabled: true },
  { id: 'trc20', name: 'TRON', label: 'TRC20', enabled: true },
]
const multiNetworkInfo = {
  enabled: true,
  rate: '6.658',
  min: 0.001,
  max: 1000,
  networks,
  order: null,
}
const pendingOrder = {
  trade_no: 'BEP-ORDER',
  network: 'bep20',
  address: '0x70997970c51812dc3a010c7d01b50e0d17dc79c8',
  amount: '0.001',
  credit_usd: '0.006658',
  status: 'pending',
  expires_at: Math.floor(Date.now() / 1000) + 1800,
  review_required: false,
  review_tx: '',
  tx_hash: '',
}

it('scopes pending addresses and queries to each production network and restores the selected order', async () => {
  vi.stubEnv('DEV', false)
  try {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
      data: {
        success: true,
        data: {
          ...multiNetworkInfo,
          order: String(url).includes('network=trc20')
            ? {
                ...pendingOrder,
                network: 'trc20',
                trade_no: 'TRON-ORDER',
                address: 'TRealProductionAddress',
              }
            : pendingOrder,
        },
      },
    }))
    render(
      <QueryClientProvider client={client}>
        <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
      </QueryClientProvider>
    )
    expect(await screen.findByText(pendingOrder.address)).toBeVisible()
    await userEvent.click(screen.getByRole('radio', { name: /TRON/ }))
    expect(screen.queryByText(pendingOrder.address)).not.toBeInTheDocument()
    expect(await screen.findByText('TRealProductionAddress')).toBeVisible()
    expect(
      get.mock.calls.some(([url]) => String(url).includes('network=trc20'))
    ).toBe(true)
    expect(
      screen.getByText(/Send exactly 0.001 USDT on TRON/)
    ).toBeInTheDocument()
    await userEvent.click(screen.getByRole('radio', { name: /BNB/ }))
    expect(await screen.findByText(pendingOrder.address)).toBeVisible()
    expect(screen.queryByText('TRealProductionAddress')).not.toBeInTheDocument()
  } finally {
    vi.unstubAllEnvs()
  }
})

it('uses server network names and disables unavailable networks without exposing simulated addresses', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        ...multiNetworkInfo,
        networks: networks.map((network) => ({
          ...network,
          name: network.id === 'bep20' ? 'Server BNB' : network.name,
          enabled: network.id === 'bep20',
        })),
      },
    },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  expect(await screen.findByRole('radio', { name: /Server BNB/ })).toBeVisible()
  expect(screen.getByRole('radio', { name: /Ethereum/ })).toHaveAttribute(
    'aria-disabled',
    'true'
  )
  expect(screen.queryByRole('radio', { name: /TRON/ })).not.toBeInTheDocument()
  expect(
    within(screen.getByRole('radiogroup')).getAllByText('Not configured')
  ).toHaveLength(2)
  await userEvent.click(screen.getByRole('radio', { name: /Ethereum/ }))
  expect(screen.getByRole('radio', { name: /Server BNB/ })).toHaveAttribute(
    'aria-checked',
    'true'
  )
  expect(
    screen.queryByRole('button', { name: 'Copy deposit address' })
  ).not.toBeInTheDocument()
})

it('selects the first configured network when BEP20 is disabled and supports keyboard switching', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: {
        ...multiNetworkInfo,
        enabled: !String(url).includes('network=bep20'),
        networks: networks.map((network) => ({
          ...network,
          enabled: network.id !== 'bep20',
        })),
      },
    },
  }))
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  await screen.findByRole('spinbutton')
  const ethereum = screen.getByRole('radio', { name: /Ethereum/ })
  expect(ethereum).toHaveAttribute('aria-checked', 'true')
  expect(get).toHaveBeenCalledTimes(2)
  act(() => ethereum.focus())
  await userEvent.keyboard('{ArrowDown}')
  await waitFor(() =>
    expect(screen.getByRole('radio', { name: /Polygon/ })).toHaveAttribute(
      'aria-checked',
      'true'
    )
  )
})

it('keeps every network disabled and hides order creation when none is configured', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        ...multiNetworkInfo,
        enabled: false,
        networks: networks.map((network) => ({ ...network, enabled: false })),
      },
    },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  await screen.findByText('Crypto recharge is unavailable')
  for (const radio of screen.getAllByRole('radio')) {
    expect(radio).toHaveAttribute('aria-disabled', 'true')
  }
  expect(screen.queryByRole('spinbutton')).not.toBeInTheDocument()
})

it('creates an ERC20 order with three decimal precision and keeps tiny locked credit visible', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: multiNetworkInfo },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { ...pendingOrder, network: 'erc20' } },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  await screen.findByRole('spinbutton')
  await userEvent.click(screen.getByRole('radio', { name: /Ethereum/ }))
  const input = await screen.findByRole('spinbutton')
  expect(input).toHaveAttribute('min', '0.001')
  expect(input).toHaveAttribute('max', '1000')
  expect(input).toHaveAttribute('step', '0.001')
  await userEvent.type(input, '0.001')
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(post).toHaveBeenCalledWith('/api/user/topup/usdt', {
    amount: '0.001',
    network: 'erc20',
    asset: 'USDT',
  })
  expect(await screen.findByText(pendingOrder.address)).toBeVisible()
  expect(screen.getByText('$0.006658')).toBeVisible()
  expect(screen.getByText('0.001', { selector: 'dd' })).toBeVisible()
})

it.each(['0.000', '0.0001', '1.0001', '1000.001'])(
  'rejects out of bounds or overprecision amount %s before creating an order',
  async (amount) => {
    vi.spyOn(api, 'get').mockResolvedValue({
      data: { success: true, data: multiNetworkInfo },
    })
    const post = vi.spyOn(api, 'post')
    render(
      <QueryClientProvider client={new QueryClient()}>
        <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
      </QueryClientProvider>
    )
    await userEvent.type(await screen.findByRole('spinbutton'), amount)
    expect(
      screen.getByRole('button', { name: 'Create recharge order' })
    ).toBeDisabled()
    expect(post).not.toHaveBeenCalled()
  }
)

it('accepts the 1000 USDT upper bound and submits it unchanged', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: multiNetworkInfo },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { ...pendingOrder, amount: '1000.000' } },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  await userEvent.type(await screen.findByRole('spinbutton'), '1000')
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(post).toHaveBeenCalledWith('/api/user/topup/usdt', {
    amount: '1000',
    network: 'bep20',
    asset: 'USDT',
  })
  expect(await screen.findByText('1000.000')).toBeVisible()
})

it('keeps the amount editable and exposes no deposit address after an order creation failure', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: multiNetworkInfo },
  })
  vi.spyOn(api, 'post').mockResolvedValue({ data: { success: false } })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  await userEvent.type(await screen.findByRole('spinbutton'), '0.001')
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(
    await screen.findByText('Crypto recharge is unavailable')
  ).toHaveAttribute('role', 'alert')
  expect(screen.getByRole('spinbutton')).toHaveValue(0.001)
  expect(
    screen.queryByRole('button', { name: 'Copy deposit address' })
  ).not.toBeInTheDocument()
})

it('rejects an order returned for the wrong selected network instead of exposing its address', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: {
        ...multiNetworkInfo,
        order: String(url).includes('network=erc20') ? pendingOrder : null,
      },
    },
  }))
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  await screen.findByRole('spinbutton')
  await userEvent.click(screen.getByRole('radio', { name: /Ethereum/ }))
  expect(
    await screen.findByText('Could not load crypto recharge')
  ).toBeVisible()
  expect(screen.queryByText(pendingOrder.address)).not.toBeInTheDocument()
  expect(screen.queryByRole('spinbutton')).not.toBeInTheDocument()
})

it('rejects creation responses that belong to another network', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: multiNetworkInfo },
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: pendingOrder },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  await screen.findByRole('spinbutton')
  await userEvent.click(screen.getByRole('radio', { name: /Ethereum/ }))
  await userEvent.type(await screen.findByRole('spinbutton'), '0.001')
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(
    await screen.findByText('Crypto recharge is unavailable')
  ).toHaveAttribute('role', 'alert')
  expect(screen.queryByText(pendingOrder.address)).not.toBeInTheDocument()
})

it.each([
  [
    'erc20',
    'Ethereum',
    'https://etherscan.io/tx/paid-tx',
    'https://etherscan.io/tx/review-tx',
  ],
  [
    'trc20',
    'TRON',
    'https://tronscan.org/#/transaction/paid-tx',
    'https://tronscan.org/#/transaction/review-tx',
  ],
])(
  'links paid and review transactions to the actual %s explorer',
  async (network, name, paidURL, reviewURL) => {
    vi.spyOn(api, 'get').mockImplementation(async (url) => ({
      data: {
        success: true,
        data: {
          ...multiNetworkInfo,
          order: String(url).includes(`network=${network}`)
            ? {
                ...pendingOrder,
                network,
                status: 'success',
                tx_hash: 'paid-tx',
                review_required: true,
                review_tx: 'review-tx',
              }
            : null,
        },
      },
    }))
    render(
      <QueryClientProvider client={new QueryClient()}>
        <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
      </QueryClientProvider>
    )
    await screen.findByRole('spinbutton')
    await userEvent.click(screen.getByRole('radio', { name: new RegExp(name) }))
    await screen.findByText('Crypto recharge completed')
    const links = screen.getAllByRole('link')
    expect(links.map((link) => link.getAttribute('href'))).toEqual([
      reviewURL,
      paidURL,
    ])
  }
)

it('hides a previous network address and blocks creation while the next network loads', async () => {
  let finish: (response: {
    data: { success: boolean; data: typeof multiNetworkInfo }
  }) => void = () => {}
  const delayed = new Promise<{
    data: { success: boolean; data: typeof multiNetworkInfo }
  }>((resolve) => {
    finish = resolve
  })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (String(url).includes('network=erc20')) return delayed
    return {
      data: {
        success: true,
        data: { ...multiNetworkInfo, order: pendingOrder },
      },
    }
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  await screen.findByText(pendingOrder.address)
  await userEvent.click(screen.getByRole('radio', { name: /Ethereum/ }))
  expect(screen.queryByText(pendingOrder.address)).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Create recharge order' })
  ).not.toBeInTheDocument()
  await act(async () =>
    finish({ data: { success: true, data: multiNetworkInfo } })
  )
  expect(await screen.findByRole('spinbutton')).toBeVisible()
})

it('keeps three payment decimals and six credit decimals when previewing the minimum amount', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { ...multiNetworkInfo, rate: '6.658' } },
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
  const input = await screen.findByRole('spinbutton')
  await userEvent.clear(input)
  await userEvent.type(input, '0.001')
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(
    await screen.findByText('Preview payment: 0.001 USDT on BEP20.')
  ).toBeVisible()
  expect(screen.getByText('$0.006658')).toBeVisible()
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
  expect(
    await screen.findByText('Crypto recharge is unavailable')
  ).toBeVisible()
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
      await screen.findByText('Crypto recharge is unavailable')
    ).toBeVisible()
    expect(get).toHaveBeenCalled()
    expect(
      screen.queryByRole('button', { name: 'Open local payment preview' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('radio', { name: /TRON/ })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Copy deposit address' })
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
        ...multiNetworkInfo,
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
        ...multiNetworkInfo,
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
        ...multiNetworkInfo,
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
