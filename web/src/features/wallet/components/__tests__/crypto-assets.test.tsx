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
import { act, renderHook, waitFor } from '@testing-library/react'
import { expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { useUSDTCheckout } from '../../hooks/use-usdt-checkout'
import { getUSDTNetworks } from '../../lib/usdt'
import type { USDTCheckoutNetwork } from '../../types'

vi.mock('@/hooks/use-mobile', () => ({ useIsMobile: () => false }))
const order = {
  amount_cny: '25.00',
  credit_usd: '25.38',
  bonus_usd: '0.38',
  amount: '3.215128',
  trade_no: 'TEST',
  address: `0x${'a'.repeat(40)}`,
  asset: 'USDT',
  network: 'bep20',
  status: 'pending',
  expires_at: Math.floor(Date.now() / 1000) + 1800,
  pay_url: 'https://pay.example/pay/checkout/FixtureTrade000001',
}
function setup(override: Record<string, unknown> = {}, success = true) {
  const replace = vi.fn(),
    close = vi.fn()
  const popup = { opener: window, location: { replace }, close, closed: false }
  vi.spyOn(window, 'open').mockReturnValue(popup as unknown as Window)
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success, message: 'rejected', data: { ...order, ...override } },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const { result } = renderHook(() => useUSDTCheckout(), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
  return { post, result, replace, close, popup, client }
}
it('filters retired networks, respects disabled networks and prefers the first enabled one', () => {
  expect(
    getUSDTNetworks(['trc20', 'arbitrum'] as USDTCheckoutNetwork[]).map(
      (n) => n.id
    )
  ).toEqual(['arbitrum'])
  expect(getUSDTNetworks([])).toEqual([])
})
it.each(['bep20', 'erc20', 'polygon', 'arbitrum'] as const)(
  'creates one %s checkout on confirm and opens the hosted payment page',
  async (network) => {
    const { result, post, replace, close, popup } = setup({ network })
    expect(post).not.toHaveBeenCalled()
    act(() => {
      result.current.start(25, network)
      result.current.start(25, network)
    })
    await waitFor(() => expect(replace).toHaveBeenCalledWith(order.pay_url))
    expect(popup.opener).toBeNull()
    expect(post).toHaveBeenCalledExactlyOnceWith('/api/user/chain-payment', {
      network,
      asset: 'USDT',
      amount_cny: '25',
    })
    expect(close).not.toHaveBeenCalled()
  }
)
it.each([
  { network: 'erc20' },
  { network: 'trc20' },
  { asset: 'USDC' },
  { plan_id: 2 },
  { amount_cny: '10.00' },
  { address: 'wrong' },
  { amount: '1.2345678' },
  { review_required: true },
  { status: 'success' },
  { expires_at: 1 },
  { pay_url: 'http://pay.example/pay/checkout/FixtureTrade000001' },
  { pay_url: 'https://pay.example/other' },
  { pay_url: undefined },
])('rejects inconsistent or closed checkouts %j', async (override) => {
  const { result, replace, close } = setup(override)
  act(() => result.current.start(25, 'bep20'))
  await waitFor(() => expect(close).toHaveBeenCalledOnce())
  expect(replace).not.toHaveBeenCalled()
  expect(result.current.order).toBeUndefined()
})
it('closes the empty payment window on a server order limit rejection', async () => {
  const { result, replace, close } = setup({}, false)
  act(() => result.current.start(25, 'bep20'))
  await waitFor(() => expect(close).toHaveBeenCalledOnce())
  expect(replace).not.toHaveBeenCalled()
  expect(result.current.order).toBeUndefined()
})
it('sends the displayed network and amount bonus even when the bonus is zero', async () => {
  const { result, post, client } = setup({
    bonus_usd: '0.00',
    credit_usd: '25.00',
  })
  client.setQueryData(['merchant-payment-quote', undefined, 'bep20', 25], {
    bonus_usd: '0.00',
  })
  act(() => result.current.start(25, 'bep20'))
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith('/api/user/chain-payment', {
      amount_cny: '25',
      network: 'bep20',
      asset: 'USDT',
      expected_bonus_usd: 0,
    })
  )
})
