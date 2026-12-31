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
import { toast } from 'sonner'
import { expect, it, vi } from 'vitest'

import type {
  SelfSubscriptionData,
  UserSubscription,
} from '@/features/subscriptions/types'
import { api } from '@/lib/api'

import { MySubscriptionsCard } from '../my-subscriptions-card'

function renderSubscription(
  frozen: boolean,
  allowed: boolean,
  known = true,
  cards = 0,
  overrides: Partial<UserSubscription> = {}
) {
  const now = Math.floor(Date.now() / 1000)
  const data: SelfSubscriptionData = {
    billing_preference: 'subscription_first',
    freeze_cards: cards,
    subscriptions: [],
    all_subscriptions: [
      {
        plan_title: 'Pro',
        subscription: {
          id: 7,
          plan_id: 1,
          user_id: 1,
          status: frozen ? 'frozen' : 'active',
          start_time: now - 86400,
          end_time: now + 86400 * 29,
          frozen_at: frozen ? now - 3600 : 0,
          amount_total: 1000,
          amount_used: 250,
          ...overrides,
        },
      },
    ],
    freeze_policy: {
      allowed,
      calendar_available: known,
      date: '2026-10-10',
      server_time: now,
    },
  }
  if (!frozen) data.subscriptions = data.all_subscriptions
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    return {
      data: {
        success: true,
        data: url === '/api/subscription/self' ? data : [],
      },
    }
  })
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { mutations: { retry: false } } })
      }
    >
      <MySubscriptionsCard />
    </QueryClientProvider>
  )
  return data
}

it('uses the subscription snapshot without loading the store or requesting a second history', async () => {
  renderSubscription(false, false, true, 1)
  const user = userEvent.setup()
  await screen.findByText('Pro')
  await user.click(screen.getByRole('tab', { name: 'Subscription History 0' }))
  await user.click(screen.getByRole('tab', { name: 'Available 1' }))
  expect(screen.getByText('Pro')).toBeVisible()
  expect(vi.mocked(api.get).mock.calls.map(([url]) => url)).toEqual([
    '/api/subscription/self',
  ])
})

it.each([
  { frozen: false, used: 1000 },
  { frozen: true, used: 1001 },
])(
  'shows a spent subscription only in history when frozen=$frozen',
  async ({ frozen, used }) => {
    renderSubscription(frozen, false, true, 1, { amount_used: used })
    const history = await screen.findByRole('tabpanel', {
      name: 'Subscription History 1',
    })
    expect(screen.getByRole('tab', { name: 'Available 0' })).toBeVisible()
    expect(screen.getByRole('tab', { name: 'Frozen 0' })).toBeVisible()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /Freeze Pro|Resume Pro/ })
    ).not.toBeInTheDocument()
    expect(await within(history).findByText('Pro')).toBeVisible()
    expect(within(history).getByText('Exhausted')).toBeVisible()
    expect(
      within(history).queryByText(/Expired at|Frozen|Resume/)
    ).not.toBeInTheDocument()
  }
)

it('allows a paused recurring plan to resume its reset clock from history without spending a card', async () => {
  const data = renderSubscription(true, false, true, 1, {
    amount_used: 1000,
    next_reset_time: Math.floor(Date.now() / 1000) + 3600,
  })
  const put = vi.spyOn(api, 'put').mockImplementation(async () => {
    const sub = data.all_subscriptions[0].subscription
    sub.status = 'active'
    sub.frozen_at = 0
    return { data: { success: true, data: sub } }
  })
  await userEvent.click(
    await screen.findByRole('button', { name: 'Resume quota resets' })
  )
  await waitFor(() =>
    expect(put).toHaveBeenCalledExactlyOnceWith(
      '/api/subscription/self/7/freeze',
      { frozen: false }
    )
  )
  expect(
    screen.queryByRole('button', { name: 'Freeze Pro' })
  ).not.toBeInTheDocument()
  data.all_subscriptions[0].subscription.amount_used = 0
  data.subscriptions = data.all_subscriptions
  await userEvent.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(
    await screen.findByRole('button', { name: 'Freeze Pro' })
  ).toBeEnabled()
})

it('disables freezing when the server reports a non-holiday', async () => {
  const put = vi.spyOn(api, 'put')
  renderSubscription(false, false)
  const button = await screen.findByRole('button', { name: 'Freeze Pro' })
  expect(
    screen.getByRole('region', { name: 'Freeze cards' })
  ).toHaveTextContent('No freeze cards available')
  expect(button).toBeDisabled()
  await userEvent.click(button)
  expect(put).not.toHaveBeenCalled()
})

it('freezes once, displays the frozen subscription, and exposes resume', async () => {
  const data = renderSubscription(false, true)
  let resolve: (response: unknown) => void = () => {}
  const put = vi.spyOn(api, 'put').mockImplementation(
    () =>
      new Promise((done) => {
        resolve = done
      }) as ReturnType<typeof api.put>
  )
  const button = await screen.findByRole('button', { name: 'Freeze Pro' })
  await userEvent.click(button)
  expect(button).toBeDisabled()
  await userEvent.click(button)
  expect(put).toHaveBeenCalledOnce()
  expect(put).toHaveBeenCalledWith('/api/subscription/self/7/freeze', {
    frozen: true,
  })
  data.all_subscriptions[0].subscription.status = 'frozen'
  data.all_subscriptions[0].subscription.frozen_at =
    data.freeze_policy?.server_time ?? 0
  data.subscriptions = []
  resolve({
    data: { success: true, data: data.all_subscriptions[0].subscription },
  })
  expect(
    await screen.findByRole('tabpanel', { name: 'Frozen 1' })
  ).toBeVisible()
  expect(screen.queryByText('No Active')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Resume Pro' })).toBeEnabled()
  expect(
    screen.queryByRole('button', { name: /Subscription History/ })
  ).not.toBeInTheDocument()
})

it.each([true, false])(
  'keeps resume available outside holidays even when calendar availability is %s',
  async (known) => {
    const data = renderSubscription(true, false, known)
    const put = vi.spyOn(api, 'put').mockImplementation(async () => {
      data.all_subscriptions[0].subscription.status = 'active'
      data.all_subscriptions[0].subscription.frozen_at = 0
      data.subscriptions = data.all_subscriptions
      return {
        data: { success: true, data: data.all_subscriptions[0].subscription },
      }
    })
    const button = await screen.findByRole('button', { name: 'Resume Pro' })
    expect(button).toBeEnabled()
    const cards = screen.getByRole('region', { name: 'Freeze cards' })
    expect(cards).toContainElement(screen.getByText(/Resume anytime\./))
    await userEvent.click(button)
    expect(put).toHaveBeenCalledWith('/api/subscription/self/7/freeze', {
      frozen: false,
    })
    expect(
      await screen.findByRole('button', { name: 'Freeze Pro' })
    ).toBeDisabled()
  }
)

it('keeps frozen validity paused after the original end date passes', async () => {
  const data = renderSubscription(true, false)
  const sub = data.all_subscriptions[0].subscription
  sub.end_time = Math.floor(Date.now() / 1000) - 86400
  sub.frozen_at = sub.end_time - 29 * 86400
  expect(await screen.findByText('29 days remaining')).toBeVisible()
  expect(screen.getByRole('tabpanel', { name: 'Frozen 1' })).toBeVisible()
  expect(screen.getByRole('button', { name: 'Resume Pro' })).toBeEnabled()
})

it('retains the active state and shows the server rejection when freezing fails', async () => {
  renderSubscription(false, true)
  const error = vi.spyOn(toast, 'error').mockImplementation(() => 'error')
  vi.spyOn(api, 'put').mockResolvedValue({
    data: { success: false, message: 'Today is not a public holiday.' },
  })
  await userEvent.click(
    await screen.findByRole('button', { name: 'Freeze Pro' })
  )
  await waitFor(() =>
    expect(error).toHaveBeenCalledWith('Today is not a public holiday.')
  )
  expect(screen.getByRole('tabpanel', { name: 'Available 1' })).toBeVisible()
  expect(screen.getByRole('button', { name: 'Freeze Pro' })).toBeEnabled()
})

it('shows one non-interactive freeze card and its rules above the tabs, including after refresh', async () => {
  const data = renderSubscription(false, false, true, 12)
  const put = vi.spyOn(api, 'put')
  const user = userEvent.setup()
  const region = await screen.findByRole('region', { name: 'Freeze cards' })
  expect(region).toAppearBefore(screen.getByRole('tablist'))
  expect(within(region).queryByRole('button')).not.toBeInTheDocument()
  const quantity = within(region).getByText('12 cards')
  expect(quantity).toHaveAttribute('aria-live', 'polite')
  const holidayRule = within(region).getByText(/Free on mainland China/)
  expect(holidayRule).toBeVisible()
  expect(within(region).getByText(/Resume anytime\./)).toBeVisible()
  await user.click(quantity)
  expect(holidayRule).toBeVisible()
  data.freeze_cards = 1
  await user.click(screen.getByRole('button', { name: 'Refresh' }))
  expect(await within(region).findByText('1 card')).toBeVisible()
  expect(holidayRule).toBeVisible()
  expect(put).not.toHaveBeenCalled()
})

it('requires explicit confirmation before using a card and allows cancel without a request', async () => {
  renderSubscription(false, false, true, 2)
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const cards = await screen.findByRole('region', { name: 'Freeze cards' })
  expect(within(cards).getByText('2 cards')).toBeVisible()
  expect(cards).toHaveTextContent('1 card per freeze')
  const plan = screen.getByRole('button', { name: 'Freeze Pro' })
  expect(plan).toHaveTextContent('Freeze with 1 card')
  await userEvent.click(screen.getByRole('button', { name: 'Freeze Pro' }))
  const confirmation = await screen.findByRole('group', {
    name: 'Use a freeze card?',
  })
  expect(within(confirmation).getByText(/will not be returned/)).toBeVisible()
  expect(confirmation.closest('[role=listitem]')).toHaveTextContent('Pro')
  expect(confirmation).toHaveFocus()
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(put).not.toHaveBeenCalled()
  await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(screen.getByRole('button', { name: 'Freeze Pro' })).toHaveFocus()
  expect(put).not.toHaveBeenCalled()
  await userEvent.click(screen.getByRole('button', { name: 'Freeze Pro' }))
  await userEvent.click(
    screen.getByRole('button', { name: 'Use 1 card and freeze' })
  )
  await waitFor(() =>
    expect(put).toHaveBeenCalledExactlyOnceWith(
      '/api/subscription/self/7/freeze',
      { frozen: true, use_freeze_card: true }
    )
  )
})

it.each([0, 2])(
  'uses holiday freezing without confirmation with %i cards left',
  async (cards) => {
    renderSubscription(false, true, true, cards)
    expect(
      await screen.findByRole('region', { name: 'Freeze cards' })
    ).toHaveTextContent('Free to freeze today')
    expect(
      screen.getByRole('button', { name: 'Freeze Pro' })
    ).toHaveTextContent('Freeze for free')
    const put = vi
      .spyOn(api, 'put')
      .mockResolvedValue({ data: { success: true } })
    await userEvent.click(
      await screen.findByRole('button', { name: 'Freeze Pro' })
    )
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    expect(put).toHaveBeenCalledWith('/api/subscription/self/7/freeze', {
      frozen: true,
    })
  }
)

it('never offers to spend a card when the holiday calendar is unavailable', async () => {
  renderSubscription(false, false, false, 1)
  const put = vi.spyOn(api, 'put')
  const freeze = await screen.findByRole('button', { name: 'Freeze Pro' })
  expect(freeze).toBeDisabled()
  await userEvent.click(freeze)
  expect(put).not.toHaveBeenCalled()
  expect(screen.queryByText('Use 1 card and freeze')).toBeNull()
  const cards = screen.getByRole('region', { name: 'Freeze cards' })
  expect(within(cards).getByText('1 card')).toBeVisible()
  expect(cards).toHaveTextContent('Freezing temporarily unavailable')
  expect(cards).toHaveTextContent('No cards will be used.')
  expect(cards).not.toHaveTextContent('1 card per freeze')
  expect(cards).toHaveTextContent('Resume anytime.')
})

it('restores free freezing after the calendar recovers without reopening the manager', async () => {
  vi.useFakeTimers()
  try {
    const data = renderSubscription(false, false, false, 1)
    await act(async () => vi.advanceTimersByTimeAsync(0))
    expect(screen.getByRole('button', { name: 'Freeze Pro' })).toBeDisabled()
    data.freeze_policy = {
      allowed: true,
      calendar_available: true,
      date: '2027-01-01',
      server_time: Date.parse('2027-01-01T00:01:00+08:00') / 1000,
    }
    await act(async () => vi.advanceTimersByTimeAsync(60000))
    expect(screen.getByText('Freeze for free')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Freeze Pro' })).toBeEnabled()
    await act(async () => vi.advanceTimersByTimeAsync(60000))
    expect(api.get).toHaveBeenCalledTimes(2)
  } finally {
    vi.useRealTimers()
  }
})

it('updates a still-open manager at Beijing midnight using the server clock', async () => {
  vi.useFakeTimers()
  try {
    const data = renderSubscription(false, false, true, 1)
    const midnight = Date.parse('2027-01-01T00:00:00+08:00') / 1000
    data.freeze_policy = {
      allowed: false,
      calendar_available: true,
      date: '2026-12-31',
      server_time: midnight - 1,
    }
    await act(async () => vi.advanceTimersByTimeAsync(0))
    expect(screen.getByText('1 card per freeze')).toBeVisible()
    data.freeze_policy = {
      allowed: true,
      calendar_available: true,
      date: '2027-01-01',
      server_time: midnight,
    }
    await act(async () => vi.advanceTimersByTimeAsync(1300))
    expect(screen.getByText('Free to freeze today')).toBeVisible()
    expect(screen.getByText('Freeze for free')).toBeVisible()
    expect(api.get).toHaveBeenCalledTimes(2)
  } finally {
    vi.useRealTimers()
  }
})

it('refreshes the card balance after confirmed freezing and blocks duplicate confirmation while pending', async () => {
  const data = renderSubscription(false, false, true, 1)
  let resolve: (response: unknown) => void = () => {}
  const put = vi.spyOn(api, 'put').mockImplementation(
    () =>
      new Promise((done) => {
        resolve = done
      }) as ReturnType<typeof api.put>
  )
  await userEvent.click(
    await screen.findByRole('button', { name: 'Freeze Pro' })
  )
  const confirm = screen.getByRole('button', { name: 'Use 1 card and freeze' })
  await userEvent.click(confirm)
  expect(confirm).toBeDisabled()
  await userEvent.click(confirm)
  expect(put).toHaveBeenCalledOnce()
  data.freeze_cards = 0
  data.all_subscriptions[0].subscription.status = 'frozen'
  data.all_subscriptions[0].subscription.frozen_at =
    data.freeze_policy?.server_time
  data.subscriptions = []
  resolve({
    data: { success: true, data: data.all_subscriptions[0].subscription },
  })
  expect(
    await within(
      screen.getByRole('region', { name: 'Freeze cards' })
    ).findByText('0 cards')
  ).toBeVisible()
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Resume Pro' })).toBeEnabled()
})

it('cancels an inline card confirmation on tab change and keeps freeze rules inside the manager', async () => {
  renderSubscription(false, false, true, 2)
  const put = vi.spyOn(api, 'put')
  const user = userEvent.setup()
  const cards = await screen.findByRole('region', { name: 'Freeze cards' })
  await user.click(screen.getByRole('button', { name: 'Freeze Pro' }))
  expect(
    screen.getByRole('button', { name: 'Use 1 card and freeze' })
  ).toBeVisible()
  await user.click(screen.getByRole('tab', { name: 'Subscription History 0' }))
  expect(within(cards).getByText(/Free on mainland China/)).toBeVisible()
  expect(within(cards).getByText(/Resume anytime\./)).toBeVisible()
  await user.click(screen.getByRole('tab', { name: 'Available 1' }))
  expect(
    screen.queryByRole('button', { name: 'Use 1 card and freeze' })
  ).not.toBeInTheDocument()
  expect(put).not.toHaveBeenCalled()
})

it('returns to the freeze button when Escape dismisses the inline confirmation', async () => {
  renderSubscription(false, false, true, 1)
  const put = vi.spyOn(api, 'put')
  const user = userEvent.setup()
  const trigger = await screen.findByRole('button', { name: 'Freeze Pro' })
  await user.click(trigger)
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
  expect(
    screen.queryByRole('button', { name: 'Use 1 card and freeze' })
  ).not.toBeInTheDocument()
  expect(put).not.toHaveBeenCalled()
})
