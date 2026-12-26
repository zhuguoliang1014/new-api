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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import { api } from '@/lib/api'

import { MyWallet } from '..'

it.each([false, true])(
  'shows three wallet actions with U payment integrated and switches directly to redemption (preview: %s)',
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

    expect(screen.getByRole('heading', { name: 'Wallet' })).toBeVisible()
    const navigation = screen.getByRole('tablist', { name: 'Wallet' })
    expect(navigation).toHaveAttribute('data-variant', 'line')
    expect(navigation).toHaveClass('shrink-0', 'w-full', 'grid-cols-3')
    const tabs = within(navigation).getAllByRole('tab')
    expect(tabs).toHaveLength(3)
    expect(
      screen.queryByRole('tab', { name: 'Crypto recharge' })
    ).not.toBeInTheDocument()
    for (const [index, name] of [
      'Recharge',
      'Subscription',
      'Redeem code',
    ].entries()) {
      expect(tabs[index]).toHaveAccessibleName(name)
      expect(tabs[index]).toHaveClass('min-h-11', 'sm:flex-none')
      expect(within(tabs[index]).getByText(name)).toHaveClass('truncate')
    }
    expect(
      screen.queryByRole('button', { name: /My Subscriptions/ })
    ).not.toBeInTheDocument()
    expect(screen.queryByText('Total Usage')).not.toBeInTheDocument()
    expect(screen.queryByText('API Requests')).not.toBeInTheDocument()
    expect(screen.queryByText('Account balance')).not.toBeInTheDocument()
    expect(screen.queryByText('Gift balance')).not.toBeInTheDocument()
    expect(tabs[1]).toHaveAttribute('aria-selected', 'true')
    tabs[1].focus()
    await userEvent.keyboard('{ArrowRight}')
    expect(tabs[2]).toHaveFocus()
    await userEvent.keyboard('{Enter}')
    expect(tabs[2]).toHaveAttribute('aria-selected', 'true')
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

it('offers U payment inside online recharge instead of a separate tab', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    let data: unknown = []
    if (url === '/api/user/self') {
      data = { id: 7, username: 'wallet-user', quota: 0 }
    }
    if (url === '/api/user/topup/info') {
      data = {
        enable_online_topup: false,
        enable_hupijiao_topup: false,
        enable_usdt_topup: true,
      }
    }
    return { data: { success: true, data } }
  })
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <TooltipProvider>
        <MyWallet initialTab='usdt' />
      </TooltipProvider>
    </QueryClientProvider>
  )
  expect(await screen.findByRole('radio', { name: /U payment/ })).toBeVisible()
  expect(screen.getByRole('tab', { name: 'Recharge' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  expect(
    screen.queryByRole('tab', { name: 'Crypto recharge' })
  ).not.toBeInTheDocument()
})

it.each([false, true])(
  'keeps the subscription tab active on return, prompting only for an eligible repeat purchase (%s)',
  async (shouldPrompt) => {
    const user = userEvent.setup()
    const close = vi.fn()
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    vi.spyOn(api, 'get').mockImplementation(async (url) => {
      let data: unknown = []
      if (url === '/api/user/self') {
        data = { id: 7, username: 'buyer', quota: 0 }
      }
      if (url === '/api/user/topup/info') data = { enable_online_topup: false }
      if (url === '/api/subscription/order/ORDER_1/status') {
        data = {
          paid: true,
          quantity: 2,
          quick_freeze: shouldPrompt
            ? { max_quantity: 2, use_freeze_card: true }
            : undefined,
          subscription_ids: [81, 80],
          freeze_cards_granted: 2,
          freeze_cards: 2,
          plan_title: 'Monthly Pro',
          freeze_policy: { allowed: false, calendar_available: true },
        }
      }
      return { data: { success: true, data } }
    })
    const client = new QueryClient()
    const wallet = (order?: string) => (
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <MyWallet
            initialTab={order ? 'recharge' : 'subscription'}
            subscriptionOrder={order}
            onOrderClose={close}
          />
        </TooltipProvider>
      </QueryClientProvider>
    )
    const view = render(wallet('ORDER_1'))
    expect(screen.getByRole('tab', { name: 'Subscription' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    if (shouldPrompt) {
      await user.click(
        await screen.findByRole('button', { name: 'Keep active' })
      )
    }
    await waitFor(() => expect(close).toHaveBeenCalledOnce())
    view.rerender(wallet())
    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(screen.getByRole('tab', { name: 'Subscription' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(put).not.toHaveBeenCalled()
  }
)
