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

import { TooltipProvider } from '@/components/ui/tooltip'
import type { UserSubscriptionRecord } from '@/features/subscriptions/types'
import { api } from '@/lib/api'

import { MySubscriptionsSheet } from '../my-subscriptions-sheet'
import { RechargeTab } from '../recharge-tab'
import { RedemptionTab } from '../redemption-tab'
import { SubscriptionTab } from '../subscription-tab'

const rechargeProps = {
  onlinePaymentEnabled: true,
  presetAmounts: [{ value: 100, discount: 1 }],
  selectedPreset: 100,
  onSelectPreset: vi.fn(),
  topupAmount: 100,
  onTopupAmountChange: vi.fn(),
  paymentAmount: 700,
  calculating: false,
  minTopup: 1,
  priceRatio: 7,
  paymentLoading: null,
  onAlipayClick: vi.fn(),
  redemptionCode: '',
  onRedemptionCodeChange: vi.fn(),
  onRedeem: vi.fn(),
  redeeming: false,
  redemptionEnabled: true,
}

function subscription(id: number): UserSubscriptionRecord {
  return {
    plan_title: `Plan ${id}`,
    subscription: {
      id,
      user_id: 1,
      plan_id: id,
      status: 'active',
      start_time: Math.floor(Date.now() / 1000) - 100,
      end_time: Math.floor(Date.now() / 1000) + 86400 * 30,
      amount_total: 500000000,
      amount_used: 500000,
      user_priority: 10 - id,
    },
  }
}

async function renderSubscriptions(records: UserSubscriptionRecord[]) {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    let data: unknown = []
    if (url === '/api/subscription/self') {
      data = { subscriptions: records, all_subscriptions: records }
    } else if (url === '/api/user/self/groups') {
      data = { '【新】GPT稳定号池': { desc: 'GPT stable', ratio: 0.36 } }
    }
    return { data: { success: true, data } }
  })
  const result = render(
    <QueryClientProvider client={new QueryClient()}>
      <TooltipProvider>
        <SubscriptionTab topupInfo={null} />
        <MySubscriptionsSheet activeCount={records.length} onClose={vi.fn()} />
      </TooltipProvider>
    </QueryClientProvider>
  )
  await screen.findByText('No plans available')
  return result
}

it('submits a labeled redemption form with Enter', async () => {
  const onRedeem = vi.fn()
  render(
    <RedemptionTab
      code='valid-code'
      onCodeChange={vi.fn()}
      onRedeem={onRedeem}
      redeeming={false}
      enabled
    />
  )
  screen.getByRole('textbox', { name: 'Redemption Code' }).focus()
  await userEvent.keyboard('{Enter}')
  expect(onRedeem).toHaveBeenCalledOnce()
})

it.each([
  { code: '   ', redeeming: false },
  { code: 'valid-code', redeeming: true },
])(
  'prevents blank codes and duplicate redemption submissions: %j',
  async ({ code, redeeming }) => {
    const onRedeem = vi.fn()
    render(
      <RedemptionTab
        code={code}
        onCodeChange={vi.fn()}
        onRedeem={onRedeem}
        redeeming={redeeming}
        enabled
      />
    )
    expect(screen.getByRole('button', { name: 'Redeem' })).toBeDisabled()
    screen.getByRole('textbox', { name: 'Redemption Code' }).focus()
    await userEvent.keyboard('{Enter}')
    expect(onRedeem).not.toHaveBeenCalled()
  }
)

it('exposes the selected recharge preset to assistive technology', () => {
  render(<RechargeTab {...rechargeProps} />)
  expect(screen.getByRole('button', { name: /\$100/ })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
})

it('keeps redemption independent of online topup availability', () => {
  render(
    <RedemptionTab
      code=''
      onCodeChange={vi.fn()}
      onRedeem={vi.fn()}
      redeeming={false}
      enabled
    />
  )
  expect(screen.getByRole('textbox', { name: 'Redemption Code' })).toBeVisible()
  expect(screen.queryByRole('spinbutton')).not.toBeInTheDocument()
})

it('opens active subscriptions in the shared sheet and restores keyboard focus on close', async () => {
  await renderSubscriptions([subscription(1)])
  expect(
    screen.queryByRole('region', { name: 'My Subscriptions' })
  ).not.toBeInTheDocument()
  expect(screen.queryByText('Plan 1')).not.toBeInTheDocument()
  const trigger = screen.getByRole('button', { name: /My Subscriptions/ })
  expect(trigger).toHaveTextContent('1 active')
  trigger.focus()
  await userEvent.keyboard('{Enter}')
  const panel = await screen.findByRole('dialog', { name: 'My Subscriptions' })
  expect(await within(panel).findByText('Plan 1')).toBeVisible()
  expect(panel).toHaveClass('w-full', 'sm:max-w-2xl')
  expect(
    within(panel).getByRole('tab', { name: 'Available 1' })
  ).toHaveAttribute('aria-selected', 'true')
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  expect(trigger).toHaveFocus()
})

it('keeps all three subscription views inside one sheet, including keyboard navigation', async () => {
  const available = subscription(1)
  const frozen = subscription(2)
  frozen.subscription.status = 'frozen'
  const spent = subscription(3)
  spent.subscription.amount_used = spent.subscription.amount_total
  const user = userEvent.setup()
  await renderSubscriptions([available, frozen, spent])
  await user.click(screen.getByRole('button', { name: /My Subscriptions/ }))
  const panel = await screen.findByRole('dialog', { name: 'My Subscriptions' })
  const tabs = within(panel)
  const active = await tabs.findByRole('tab', { name: 'Available 1' })
  expect(active).toHaveAttribute('aria-selected', 'true')
  expect(tabs.getByText('Plan 1')).toBeVisible()
  expect(tabs.queryByText('Plan 2')).not.toBeInTheDocument()
  expect(tabs.queryByText('Plan 3')).not.toBeInTheDocument()
  await user.click(tabs.getByRole('tab', { name: 'Frozen 1' }))
  expect(tabs.getByRole('button', { name: 'Resume Plan 2' })).toBeEnabled()
  await user.keyboard('{ArrowRight}{Enter}')
  const history = tabs.getByRole('tabpanel', { name: 'Subscription History 1' })
  expect(within(history).getByText('Plan 3')).toBeVisible()
  expect(within(history).getByText('Exhausted')).toBeVisible()
  expect(within(history).queryByRole('button')).not.toBeInTheDocument()
  expect(screen.getAllByRole('dialog', { hidden: true })).toEqual([panel])
  await user.click(active)
  expect(tabs.getByText('Plan 1')).toBeVisible()
})

it('opens directly on past plans when nothing is usable and paginates long histories in place', async () => {
  const records = Array.from({ length: 11 }, (_, index) => {
    const record = subscription(index + 1)
    record.subscription.status = index ? 'expired' : 'cancelled'
    return record
  })
  await renderSubscriptions(records)
  await userEvent.click(
    screen.getByRole('button', { name: /My Subscriptions/ })
  )
  const history = await screen.findByRole('tabpanel', {
    name: 'Subscription History 11',
  })
  expect(within(history).getByText('Plan 1')).toBeVisible()
  expect(within(history).getByText('Cancelled')).toBeVisible()
  expect(within(history).queryByText('Plan 11')).not.toBeInTheDocument()
  await userEvent.click(
    within(history).getByRole('button', { name: 'Go to next page' })
  )
  expect(await within(history).findByText('Plan 11')).toBeVisible()
  await userEvent.click(screen.getByRole('tab', { name: 'Available 0' }))
  expect(screen.getByText('No available subscriptions')).toBeVisible()
  await userEvent.click(screen.getByRole('tab', { name: 'Frozen 0' }))
  expect(screen.getByText('No frozen subscriptions')).toBeVisible()
})

it('wraps long purchased plan names and pairs used quota with the remaining amount', async () => {
  const record = subscription(1)
  record.plan_title = 'ExtendedSubscriptionPlan'.repeat(5)
  record.subscription.amount_total = 55_000_000
  record.subscription.amount_used = 54_030_000
  await renderSubscriptions([record])
  await userEvent.click(
    screen.getByRole('button', { name: /My Subscriptions/ })
  )
  const list = await screen.findByRole('list', {
    name: 'Subscription deduction order',
  })
  expect(
    within(list).getByRole('heading', { name: record.plan_title })
  ).toHaveClass('break-words')
  expect(within(list).getByText('$1.94')).toBeVisible()
  expect(
    within(list).getByRole('progressbar', { name: 'Used Quota' })
  ).toHaveAttribute('aria-valuenow', '98')
  expect(within(list).getByText('Used $108.06 of $110 (98%)')).toBeVisible()
})

it('shows all active subscriptions and ordering controls immediately without a manage button', async () => {
  await renderSubscriptions([subscription(1), subscription(2), subscription(3)])
  await userEvent.click(
    screen.getByRole('button', { name: /My Subscriptions/ })
  )
  expect(await screen.findByText('Plan 1')).toBeVisible()
  expect(screen.getByText('Plan 2')).toBeVisible()
  expect(screen.getByText('Plan 3')).toBeVisible()
  expect(
    screen.queryByRole('button', { name: /Manage subscriptions|Collapse/ })
  ).not.toBeInTheDocument()
  expect(
    screen.getAllByRole('button', { name: 'Drag to reorder' })
  ).toHaveLength(3)
  expect(screen.getByRole('button', { name: 'Move Plan 2 up' })).toBeEnabled()
})

it('keeps the empty subscription overview short and the catalog visible', async () => {
  await renderSubscriptions([])
  expect(screen.queryByRole('note')).not.toBeInTheDocument()
  expect(
    screen.queryByText('GPT subscriptions only support GPT models.')
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('region', { name: 'My Subscriptions' })
  ).not.toBeInTheDocument()
  expect(screen.queryByText('No subscription records')).not.toBeInTheDocument()
  expect(screen.getByText('No plans available')).toBeVisible()
  await userEvent.click(
    screen.getByRole('button', { name: 'My Subscriptions' })
  )
  expect(await screen.findByText('No subscription records')).toBeVisible()
})

it('keeps the remaining subscription visible and removes ordering controls after a refresh', async () => {
  const records = [subscription(1), subscription(2)]
  await renderSubscriptions(records)
  await userEvent.click(
    screen.getByRole('button', { name: /My Subscriptions/ })
  )
  await screen.findByText('Plan 1')
  expect(screen.getByText('Plan 2')).toBeVisible()
  records.splice(1)
  const overview = screen.getByRole('region', { name: 'My Subscriptions' })
  await userEvent.click(
    within(overview).getByRole('button', { name: 'Refresh' })
  )
  expect(
    await within(overview).findByRole('tab', { name: 'Available 1' })
  ).toBeVisible()
  expect(within(overview).getByText('Plan 1')).toBeVisible()
  expect(
    within(overview).queryByText(
      'Matching subscriptions first, then wallet balance'
    )
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Drag to reorder' })
  ).not.toBeInTheDocument()
})

it('previews the waived 1.6% service fee without adding it to the actual payment', async () => {
  const onConfirm = vi.fn()
  render(
    <RechargeTab
      {...rechargeProps}
      topupAmount={10}
      paymentAmount={10}
      currentBalance={10_000_000}
      onAlipayClick={onConfirm}
    />
  )
  const preview = screen.getByRole('complementary', {
    name: 'Recharge preview',
  })
  expect(within(preview).getByText('¥0.00')).toBeVisible()
  expect(within(preview).getByText('¥0.16').tagName).toBe('DEL')
  expect(within(preview).getByText('Temporarily waived')).toBeVisible()
  expect(within(preview).queryByText('¥10.16')).not.toBeInTheDocument()
  expect(screen.getByRole('radio', { name: /Alipay/ })).toBeChecked()
  await userEvent.click(
    within(preview).getByRole('button', { name: /Confirm Payment.*10\.00/ })
  )
  expect(onConfirm).toHaveBeenCalledOnce()
})

it.each([
  { calculating: true, paymentAmount: 10, paymentLoading: null },
  { calculating: false, paymentAmount: 0, paymentLoading: null },
  { calculating: false, paymentAmount: 10, paymentLoading: 'alipay' },
])(
  'blocks checkout for pending, invalid or submitted quotes: %j',
  async (state) => {
    const onConfirm = vi.fn()
    render(
      <RechargeTab {...rechargeProps} {...state} onAlipayClick={onConfirm} />
    )
    const preview = screen.getByRole('complementary', {
      name: 'Recharge preview',
    })
    const confirm = within(preview).getByRole('button', {
      name: /Confirm Payment/,
    })
    expect(confirm).toBeDisabled()
    await userEvent.click(confirm)
    expect(onConfirm).not.toHaveBeenCalled()
  }
)

it('shows the CNY principal and two-decimal credit, with the network inline before checkout', async () => {
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        base_amount: '104.948',
        credit_usd: '101.5',
        bonus_usd: '1.50',
        amount_cny: '100.00',
        market: { asset_cny: '6.67' },
      },
    },
  })
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <RechargeTab
        {...rechargeProps}
        chainPaymentEnabled
        networks={['bep20', 'erc20', 'polygon', 'arbitrum']}
        bonusPercent={1.5}
        onChainClick={vi.fn()}
      />
    </QueryClientProvider>
  )
  await userEvent.click(screen.getByRole('radio', { name: /U payment/ }))
  const preview = screen.getByRole('complementary', {
    name: 'Recharge preview',
  })
  expect(await within(preview).findByText('$101.50')).toBeVisible()
  expect(within(preview).queryByText(/104\.948/)).not.toBeInTheDocument()
  expect(screen.getByText('1.5% bonus')).toBeVisible()
  expect(screen.queryByText(/USDC/)).not.toBeInTheDocument()
  expect(within(preview).getByText('+$1.50')).toBeVisible()
  expect(screen.getByRole('radio', { name: 'BSC (BEP20)' })).toBeChecked()
  expect(screen.getByRole('radio', { name: 'Arbitrum One' })).toBeVisible()
  expect(screen.queryByText('Refresh network status')).not.toBeInTheDocument()
  expect(screen.queryByText('Node available')).not.toBeInTheDocument()
  expect(
    screen.getByRole('spinbutton', { name: 'Custom amount (CNY)' })
  ).toHaveAttribute('min', '1')
  expect(screen.getByRole('button', { name: '¥1,000' })).toBeVisible()
  expect(
    within(preview).queryByText('Quoted at checkout')
  ).not.toBeInTheDocument()
  expect(
    within(preview).getByRole('button', {
      name: /Confirm Payment.*¥100\.00/,
    })
  ).toBeEnabled()
  expect(post).toHaveBeenCalledWith(
    '/api/user/chain-payment/quote',
    { network: 'bep20', asset: 'USDT', amount_cny: '100' },
    expect.objectContaining({ signal: expect.any(AbortSignal) })
  )
  expect(
    post.mock.calls.some(([url]) => url === '/api/user/chain-payment')
  ).toBe(false)
})

it('replaces the estimate when the recharge amount changes and blocks checkout while the new quote is pending', async () => {
  let completeQuote: ((value: unknown) => void) | undefined
  vi.spyOn(api, 'post').mockImplementation(async (_url, request) => {
    if ((request as { amount_cny: string }).amount_cny === '100') {
      return {
        data: {
          success: true,
          data: {
            base_amount: '104.948',
            credit_usd: '101.5',
            bonus_usd: '1.50',
            amount_cny: '100.00',
          },
        },
      }
    }
    return await new Promise((resolve) => {
      completeQuote = resolve
    })
  })
  const onConfirm = vi.fn()
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const view = (amount: number) => (
    <QueryClientProvider client={client}>
      <RechargeTab
        {...rechargeProps}
        topupAmount={amount}
        chainPaymentEnabled
        networks={['bep20', 'erc20', 'polygon', 'arbitrum']}
        bonusPercent={1.5}
        onChainClick={onConfirm}
      />
    </QueryClientProvider>
  )
  const result = render(view(100))
  await userEvent.click(screen.getByRole('radio', { name: /U payment/ }))
  const preview = screen.getByRole('complementary', {
    name: 'Recharge preview',
  })
  expect(await within(preview).findByText('$101.50')).toBeVisible()
  expect(within(preview).queryByText(/104\.948/)).not.toBeInTheDocument()
  result.rerender(view(50))
  await waitFor(() => expect(completeQuote).toBeTypeOf('function'))
  expect(within(preview).queryByText('$101.50')).not.toBeInTheDocument()
  expect(
    within(preview).getByRole('button', { name: /Confirm Payment/ })
  ).toBeDisabled()
  await act(async () => {
    completeQuote?.({
      data: {
        success: true,
        data: {
          base_amount: '52.474',
          credit_usd: '50.75',
          bonus_usd: '0.75',
          amount_cny: '50.00',
        },
      },
    })
  })
  const confirm = await within(preview).findByRole('button', {
    name: /Confirm Payment.*¥50\.00/,
  })
  expect(confirm).toBeEnabled()
  await userEvent.click(confirm)
  expect(onConfirm).toHaveBeenCalledExactlyOnceWith(50, 'bep20')
})

it('shows quote failures and prevents checkout rather than displaying a stale numeric estimate', async () => {
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: false, message: 'Could not load exchange rate' },
  })
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <RechargeTab
        {...rechargeProps}
        chainPaymentEnabled
        networks={['bep20', 'erc20', 'polygon', 'arbitrum']}
        bonusPercent={1.5}
        onChainClick={vi.fn()}
      />
    </QueryClientProvider>
  )
  await userEvent.click(screen.getByRole('radio', { name: /U payment/ }))
  const preview = screen.getByRole('complementary', {
    name: 'Recharge preview',
  })
  expect(await within(preview).findByRole('alert')).toHaveTextContent(
    'Could not load exchange rate'
  )
  expect(
    within(preview).getByRole('button', { name: /Confirm Payment/ })
  ).toBeDisabled()
})

it('shows the server bonus for each method without stacking the standard USDT incentive', async () => {
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        base_amount: '13.5',
        credit_usd: '105.00',
        bonus_usd: '5.00',
        amount_cny: '100.00',
      },
    },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RechargeTab
        {...rechargeProps}
        paymentAmount={100}
        fiatQuote={{ credit_usd: 105, bonus_usd: 5 }}
        campaign={{
          fiat: true,
          usdt: true,
          tiers: [
            { min_amount: 0, bonus_percent: 5 },
            { min_amount: 100.01, bonus_percent: 10 },
            { min_amount: 2000, bonus_percent: 15 },
          ],
        }}
        chainPaymentEnabled
        bonusPercent={1.5}
      />
    </QueryClientProvider>
  )
  const preview = screen.getByRole('complementary', {
    name: 'Recharge preview',
  })
  expect(within(preview).getByText('+$5.00')).toBeVisible()
  expect(within(preview).getByText('$105.00')).toBeVisible()
  expect(screen.getByText('≤ ¥100 · +5%')).toBeVisible()
  expect(screen.getByText('¥100.01 – ¥1,999.99 · +10%')).toBeVisible()
  await userEvent.click(screen.getByRole('radio', { name: /U payment/ }))
  expect(screen.queryByText('1.5% bonus')).not.toBeInTheDocument()
  expect(screen.getByText(/2,000.*15%/)).toBeVisible()
  const chainPreview = screen.getByRole('complementary', {
    name: 'Recharge preview',
  })
  expect(await within(chainPreview).findByText('+$5.00')).toBeVisible()
  expect(within(chainPreview).getByText('$105.00')).toBeVisible()
})
