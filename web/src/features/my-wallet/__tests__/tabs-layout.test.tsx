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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { api } from '@/lib/api'

import { MyWallet } from '..'

it.each([false, true])(
  'shows four wallet actions with all USDT networks and switches directly to redemption (preview: %s)',
  async (previewUSDT) => {
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      let data: unknown = []
      if (url === '/api/user/self') {
        data = { id: 7, username: 'wallet-user', quota: 0 }
      } else if (url === '/api/user/topup/info') {
        data = { enable_online_topup: false, enable_hupijiao_topup: false }
      } else if (url === '/api/user/aff') {
        data = 'demo'
      }
      return { data: { success: true, data } }
    })

    render(
      <QueryClientProvider client={new QueryClient()}>
        <TooltipProvider>
          <MyWallet initialTab='subscription' previewUSDT={previewUSDT} />
        </TooltipProvider>
      </QueryClientProvider>
    )

    const navigation = screen.getByRole('tablist')
    expect(navigation).toHaveAttribute('data-variant', 'default')
    expect(navigation).toHaveClass('w-full', 'grid-cols-2', 'sm:grid-cols-4')
    const tabs = within(navigation).getAllByRole('tab')
    expect(
      within(tabs[2]).getByText('BSC · Ethereum · Polygon PoS')
    ).toBeInTheDocument()
    expect(tabs).toHaveLength(4)
    for (const [index, name] of [
      'Online recharge',
      'Subscription',
      'Crypto recharge',
      'Redemption Code',
    ].entries()) {
      expect(tabs[index]).toHaveAccessibleName(name)
    }
    for (const tab of tabs) expect(tab).toHaveClass('min-h-16', 'rounded-md')
    expect(
      screen.queryByRole('button', { name: /My Subscriptions/ })
    ).not.toBeInTheDocument()
    expect(screen.queryByText('Total Usage')).not.toBeInTheDocument()
    expect(screen.queryByText('API Requests')).not.toBeInTheDocument()
    expect(screen.queryByText('Account balance')).not.toBeInTheDocument()
    expect(screen.queryByText('Gift balance')).not.toBeInTheDocument()
    tabs[2].focus()
    await userEvent.keyboard('{ArrowRight}')
    expect(tabs[3]).toHaveFocus()
    await userEvent.keyboard('{Enter}')
    expect(tabs[3]).toHaveAttribute('aria-selected', 'true')
    expect(
      screen.getByRole('textbox', { name: 'Redemption Code' })
    ).toBeVisible()
    expect(screen.queryByRole('spinbutton')).not.toBeInTheDocument()
    expect(api.get).not.toHaveBeenCalledWith('/api/user/aff')
  }
)

it('shows the real offer in the Subscription tab instead of outside wallet navigation', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    let data: unknown = []
    if (url === '/api/user/self') {
      data = { id: 7, username: 'wallet-user', quota: 0 }
    }
    if (url === '/api/user/topup/info') {
      data = {
        enable_hupijiao_topup: true,
        hupijiao_price: 1,
        enable_online_topup: false,
      }
    }
    if (url === '/api/subscription/plans') {
      data = [
        {
          total_amount_usd: 6000,
          plan: {
            id: 1,
            price_cny: 1088,
            enabled: true,
            billing_ratio: 1,
            allowed_groups: ['GPT'],
          },
        },
      ]
    }
    if (url === '/api/user/self/groups') {
      data = { GPT: { desc: 'GPT', ratio: 0.36 } }
    }
    return { data: { success: true, data } }
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TooltipProvider>
        <MyWallet />
      </TooltipProvider>
    </QueryClientProvider>
  )
  const offer = await screen.findByText('Save up to 50%')
  expect(screen.getByRole('tab', { name: /Subscription/ })).toContainElement(
    offer
  )
})
