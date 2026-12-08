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

import type {
  CryptoAsset,
  CryptoAssetId,
  USDTNetworkId,
  USDTRechargeInfo,
} from '../../types'
import { USDTRechargeCard } from '../usdt-recharge-card'

const assets: CryptoAsset[] = [
  {
    id: 'USDT',
    symbol: 'USDT',
    enabled: true,
    precision: 3,
    min: 0.001,
    max: 1000,
  },
  {
    id: 'USDC',
    symbol: 'USDC',
    enabled: true,
    precision: 3,
    min: 0.001,
    max: 1000,
  },
]
const networks = [
  { id: 'bep20', name: 'BSC', label: 'BEP20', enabled: true },
  { id: 'erc20', name: 'Ethereum', label: 'ERC20', enabled: true },
  { id: 'polygon', name: 'Polygon PoS', label: 'Polygon', enabled: true },
  { id: 'trc20', name: 'TRON', label: 'TRC20', enabled: false },
] satisfies USDTRechargeInfo['networks']

function metadata(
  network: USDTNetworkId,
  asset: CryptoAssetId
): USDTRechargeInfo {
  const selected = assets.find((item) => item.id === asset) ?? assets[0]
  return {
    enabled: true,
    networks,
    assets: network === 'bep20' ? assets : assets.slice(0, 2),
    asset,
    precision: selected.precision,
    min: selected.min,
    max: selected.max,
    rate: '6.658',
    asset_cny: '6.658',
    order: null,
  }
}
const order = {
  trade_no: 'USDC-PENDING',
  network: 'bep20' as const,
  asset: 'USDC' as const,
  address: '0x70997970c51812dc3a010c7d01b50e0d17dc79c8',
  amount: '0.001',
  credit_usd: '0.006658',
  status: 'pending' as const,
  expires_at: Math.floor(Date.now() / 1000) + 1800,
  tx_hash: '',
  review_required: false,
  review_tx: '',
}

function renderCard(): QueryClient {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <USDTRechargeCard userId={7} refreshBalance={vi.fn(async () => {})} />
    </QueryClientProvider>
  )
  return client
}

it('shows three EVM networks and server-enabled currency tabs without a deposit address before creation', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: metadata('bep20', 'USDT') },
  })
  renderCard()
  await screen.findByRole('spinbutton')
  expect(
    screen.getAllByRole('radio').map((item) => item.getAttribute('aria-label'))
  ).toEqual(['BSC BEP20', 'Ethereum ERC20', 'Polygon PoS Polygon'])
  expect(
    within(screen.getByRole('tablist', { name: 'Currency' })).getAllByRole(
      'tab'
    )
  ).toHaveLength(2)
  expect(
    screen.queryByRole('button', { name: 'Copy deposit address' })
  ).not.toBeInTheDocument()
  expect(
    screen.getByText('Create a recharge order to get a deposit address.')
  ).toBeVisible()
})

it('submits USDC and labels the actual payment and deposit address as USDC', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: metadata(
        'bep20',
        String(url).includes('asset=USDC') ? 'USDC' : 'USDT'
      ),
    },
  }))
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true, data: order } })
  renderCard()
  await screen.findByRole('spinbutton')
  await userEvent.click(screen.getByRole('tab', { name: 'USDC' }))
  await userEvent.type(
    await screen.findByRole('spinbutton', { name: 'USDC amount' }),
    '0.001'
  )
  expect(screen.getByText('USDC/CNY · 6.658')).toBeVisible()
  await userEvent.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(post).toHaveBeenCalledWith('/api/user/topup/usdt', {
    amount: '0.001',
    network: 'bep20',
    asset: 'USDC',
  })
  expect(await screen.findByText(order.address)).toBeVisible()
  expect(screen.getByText(/Send exactly 0.001 USDC on BSC/)).toBeInTheDocument()
  expect(
    screen.getByRole('heading', { name: /USDC deposit address/ })
  ).toBeVisible()
})

it('keeps separate pending orders when switching between USDT and USDC on the same network', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    const asset = String(url).includes('asset=USDC') ? 'USDC' : 'USDT'
    return {
      data: {
        success: true,
        data: {
          ...metadata('bep20', asset),
          order: {
            ...order,
            asset,
            address: asset === 'USDC' ? order.address : 'USDT-ORDER-ADDRESS',
          },
        },
      },
    }
  })
  renderCard()
  await screen.findByText('USDT-ORDER-ADDRESS')
  await userEvent.click(screen.getByRole('tab', { name: 'USDC' }))
  expect(screen.queryByText('USDT-ORDER-ADDRESS')).not.toBeInTheDocument()
  expect(await screen.findByText(order.address)).toBeVisible()
  expect(
    get.mock.calls.some(([url]) =>
      String(url).includes('network=bep20&asset=USDC')
    )
  ).toBe(true)
  await userEvent.click(screen.getByRole('tab', { name: 'USDT' }))
  expect(await screen.findByText('USDT-ORDER-ADDRESS')).toBeVisible()
  expect(screen.queryByText(order.address)).not.toBeInTheDocument()
})

it('preserves USDC when switching to Polygon and keeps exactly two currency tabs', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: metadata(
        String(url).includes('network=polygon') ? 'polygon' : 'bep20',
        String(url).includes('asset=USDC') ? 'USDC' : 'USDT'
      ),
    },
  }))
  renderCard()
  await screen.findByRole('spinbutton')
  await userEvent.click(screen.getByRole('tab', { name: 'USDC' }))
  await screen.findByRole('spinbutton', { name: 'USDC amount' })
  await userEvent.click(screen.getByRole('radio', { name: /Polygon/ }))
  expect(
    await screen.findByRole('spinbutton', { name: 'USDC amount' })
  ).toBeVisible()
  expect(
    within(screen.getByRole('tablist', { name: 'Currency' })).getAllByRole(
      'tab'
    )
  ).toHaveLength(2)
})

it('switches currency by keyboard and keeps a server-disabled currency unselectable', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: metadata(
        'bep20',
        String(url).includes('asset=USDC') ? 'USDC' : 'USDT'
      ),
    },
  }))
  renderCard()
  await screen.findByRole('spinbutton')
  act(() => screen.getByRole('tab', { name: 'USDT' }).focus())
  await userEvent.keyboard('{ArrowRight}{Enter}')
  await screen.findByRole('spinbutton', { name: 'USDC amount' })
  await userEvent.click(screen.getByRole('tab', { name: 'USDT' }))
  await screen.findByRole('spinbutton', { name: 'USDT amount' })
  get.mockResolvedValue({
    data: {
      success: true,
      data: {
        ...metadata('bep20', 'USDT'),
        assets: assets.map((item) => ({
          ...item,
          enabled: item.id === 'USDT',
        })),
      },
    },
  })
  await userEvent.click(
    screen.getByRole('button', { name: 'Refresh network status' })
  )
  await waitFor(() =>
    expect(screen.getByRole('tab', { name: /USDC/ })).toHaveAttribute(
      'aria-disabled',
      'true'
    )
  )
  await userEvent.click(screen.getByRole('tab', { name: /USDC/ }))
  expect(screen.getByRole('tab', { name: 'USDT' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
})

it('refuses a response for the wrong asset without exposing its address', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: {
        ...metadata(
          'bep20',
          String(url).includes('asset=USDC') ? 'USDC' : 'USDT'
        ),
        order: String(url).includes('asset=USDC')
          ? { ...order, asset: 'USDT' }
          : null,
      },
    },
  }))
  renderCard()
  await screen.findByRole('spinbutton')
  await userEvent.click(screen.getByRole('tab', { name: 'USDC' }))
  expect(
    await screen.findByText('Could not load crypto recharge')
  ).toBeVisible()
  expect(screen.queryByText(order.address)).not.toBeInTheDocument()
})

it.each([
  ['bep20', 'BSC', 'USDT'],
  ['bep20', 'BSC', 'USDC'],
  ['erc20', 'Ethereum', 'USDT'],
  ['erc20', 'Ethereum', 'USDC'],
  ['polygon', 'Polygon', 'USDT'],
  ['polygon', 'Polygon', 'USDC'],
] as const)(
  'creates a %s %s %s order with stablecoin limits and exact currency',
  async (network, name, asset) => {
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      const params = new URL(String(url), 'https://example.test').searchParams
      return {
        data: {
          success: true,
          data: metadata(
            params.get('network') as USDTNetworkId,
            params.get('asset') as CryptoAssetId
          ),
        },
      }
    })
    const post = vi.spyOn(api, 'post').mockResolvedValue({
      data: { success: true, data: { ...order, network, asset } },
    })
    renderCard()
    await screen.findByRole('spinbutton')
    if (network !== 'bep20') {
      await userEvent.click(
        screen.getByRole('radio', { name: new RegExp(name) })
      )
      await screen.findByRole('spinbutton')
    }
    if (asset === 'USDC') {
      await userEvent.click(screen.getByRole('tab', { name: asset }))
    }
    const input = await screen.findByRole('spinbutton', {
      name: `${asset} amount`,
    })
    expect(input).toHaveAttribute('min', '0.001')
    expect(input).toHaveAttribute('max', '1000')
    expect(input).toHaveAttribute('step', '0.001')
    await userEvent.type(input, '0.001')
    await userEvent.click(
      screen.getByRole('button', { name: 'Create recharge order' })
    )
    expect(post).toHaveBeenCalledWith('/api/user/topup/usdt', {
      amount: '0.001',
      network,
      asset,
    })
    expect(await screen.findByText(order.address)).toBeVisible()
    expect(screen.getByText('$0.006658')).toBeVisible()
  }
)

it('keeps a USDC order rate locked after the server quote changes', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: {
        ...metadata(
          'bep20',
          String(url).includes('asset=USDC') ? 'USDC' : 'USDT'
        ),
        order: String(url).includes('asset=USDC') ? order : null,
      },
    },
  }))
  const client = renderCard()
  await screen.findByRole('spinbutton')
  await userEvent.click(screen.getByRole('tab', { name: 'USDC' }))
  expect(await screen.findByText('$0.006658')).toBeVisible()
  get.mockResolvedValue({
    data: {
      success: true,
      data: { ...metadata('bep20', 'USDC'), rate: '7', asset_cny: '7', order },
    },
  })
  await client.invalidateQueries({
    queryKey: ['wallet-usdt-recharge', 7, 'bep20', 'USDC'],
  })
  expect(screen.getByText('$0.006658')).toBeVisible()
  expect(screen.getByText('6.658')).toBeVisible()
  expect(screen.queryByText('USDC/CNY · 7')).not.toBeInTheDocument()
})

it('shows simulated USDC address and QR only in local development preview without creating a real order', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: metadata(
        'bep20',
        String(url).includes('asset=USDC') ? 'USDC' : 'USDT'
      ),
    },
  }))
  const post = vi.spyOn(api, 'post')
  const user = userEvent.setup()
  const writeText = vi.spyOn(navigator.clipboard, 'writeText')
  render(
    <QueryClientProvider client={new QueryClient()}>
      <USDTRechargeCard
        userId={7}
        refreshBalance={vi.fn(async () => {})}
        preview
      />
    </QueryClientProvider>
  )
  await screen.findByRole('spinbutton')
  await user.click(screen.getByRole('tab', { name: 'USDC' }))
  const input = await screen.findByRole('spinbutton', { name: 'USDC amount' })
  expect(
    screen.getByText('0x0000000000000000000000000000000000000000')
  ).toBeVisible()
  expect(screen.getByTitle('USDC deposit address').closest('svg')).toBeVisible()
  expect(
    screen.getByText(
      'This is a simulated address for layout preview. Do not transfer funds.'
    )
  ).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Copy deposit address' }))
  expect(writeText).toHaveBeenCalledWith(
    '0x0000000000000000000000000000000000000000'
  )
  await user.type(input, '0.001')
  await user.click(
    screen.getByRole('button', { name: 'Create recharge order' })
  )
  expect(
    await screen.findByText('Preview payment: 0.001 USDC on BEP20.')
  ).toBeVisible()
  expect(screen.getByTitle('USDC deposit address').closest('svg')).toBeVisible()
  expect(post).not.toHaveBeenCalled()
})
