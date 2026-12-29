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
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { ProfileDropdown } from '@/components/profile-dropdown'
import { SidebarProvider } from '@/components/ui/sidebar'
import { TooltipProvider } from '@/components/ui/tooltip'
import type { UserSubscriptionRecord } from '@/features/subscriptions/types'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { AppHeader } from '../components/app-header'
import { WalletMenu } from '../components/wallet-menu'

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => navigate,
}))

beforeEach(() => {
  useAuthStore.getState().auth.setUser({
    id: 7,
    username: 'wallet-user',
    email: 'wallet@example.test',
    role: 1,
  })
})

afterEach(() => {
  useAuthStore.getState().auth.reset()
  vi.unstubAllGlobals()
})

function renderMenus(
  options: {
    headerWidth?: number
    failBalance?: boolean
    hidden?: boolean
    subscriptions?: UserSubscriptionRecord[]
    failSubscriptions?: boolean
  } = {}
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(['status'], {
    SidebarModulesAdmin: options.hidden
      ? JSON.stringify({ personal: { enabled: true, topup: false } })
      : '',
  })
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/user/self' && options.failBalance) {
      return { data: { success: false, message: 'Balance unavailable' } }
    }
    let data: unknown = []
    if (url === '/api/notice') data = ''
    if (url === '/api/user/self') {
      data = {
        id: 7,
        username: 'wallet-user',
        quota: 12_500_000,
        balance_quota: 10_000_000,
        gift_quota: 2_500_000,
      }
    }
    if (url === '/api/subscription/self') {
      if (options.failSubscriptions) {
        return {
          data: { success: false, message: 'Subscriptions unavailable' },
        }
      }
      data = {
        subscriptions: options.subscriptions ?? [],
        all_subscriptions: options.subscriptions ?? [],
        freeze_cards: 3,
        billing_preference: 'subscription_first',
      }
    }
    return { data: { success: true, data } }
  })
  if (options.headerWidth !== undefined) {
    vi.stubGlobal('innerWidth', options.headerWidth)
    const router = createRouter({
      history: createMemoryHistory(),
      routeTree: createRootRoute({
        component: () => (
          <SidebarProvider>
            <AppHeader showTopNav={false} />
          </SidebarProvider>
        ),
      }),
    })
    return render(
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    )
  }
  return render(
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <WalletMenu />
        <ProfileDropdown placement='sidebar' />
      </TooltipProvider>
    </QueryClientProvider>
  )
}

it('opens balance details by hovering and distinguishes money from freeze cards', async () => {
  renderMenus()
  const user = userEvent.setup()
  const trigger = screen.getByRole('button', { name: 'Balance details' })
  await waitFor(() => expect(trigger).toHaveTextContent('$25'))
  await user.hover(trigger)
  const panel = await screen.findByRole('dialog', { name: 'Available Balance' })
  expect(await within(panel).findByText('Account balance')).toBeVisible()
  expect(within(panel).getByText('$20')).toBeVisible()
  expect(within(panel).getByText('$5')).toBeVisible()
  expect(await within(panel).findByText('3')).toBeVisible()
  expect(within(panel).getByText('Freeze cards')).toBeVisible()
  expect(within(panel).queryByText('Total Usage')).not.toBeInTheDocument()
})

it('shows the subscription count before opening and lists only active unexpired subscriptions with usage', async () => {
  const now = Math.floor(Date.now() / 1000)
  const records: UserSubscriptionRecord[] = [
    {
      plan_title: 'GPT monthly',
      subscription: {
        id: 1,
        user_id: 7,
        plan_id: 1,
        status: 'active',
        start_time: now - 3600,
        end_time: now + 86400,
        amount_total: 50_000_000,
        amount_used: 12_500_000,
      },
    },
    {
      plan_title: 'Unlimited plan',
      subscription: {
        id: 2,
        user_id: 7,
        plan_id: 2,
        status: 'active',
        start_time: now - 3600,
        end_time: now + 86400,
        amount_total: 0,
        amount_used: 500_000,
      },
    },
    {
      plan_title: 'Frozen plan',
      subscription: {
        id: 3,
        user_id: 7,
        plan_id: 3,
        status: 'frozen',
        start_time: now - 3600,
        end_time: now + 86400,
        amount_total: 500_000,
        amount_used: 0,
      },
    },
    {
      plan_title: 'Spent plan',
      subscription: {
        id: 5,
        user_id: 7,
        plan_id: 5,
        status: 'active',
        start_time: now - 3600,
        end_time: now + 86400,
        amount_total: 500_000,
        amount_used: 500_000,
      },
    },
    {
      plan_title: 'Expired plan',
      subscription: {
        id: 4,
        user_id: 7,
        plan_id: 4,
        status: 'active',
        start_time: now - 7200,
        end_time: now - 3600,
        amount_total: 500_000,
        amount_used: 0,
      },
    },
  ]
  renderMenus({ subscriptions: records })
  const trigger = screen.getByRole('button', { name: 'Balance details' })
  const shortcut = screen.getByRole('button', { name: 'My Subscriptions' })
  await waitFor(() => expect(shortcut).toHaveAccessibleDescription('2 active'))
  expect(within(shortcut).getByText('2')).toBeVisible()
  expect(trigger).not.toHaveTextContent('subscriptions')
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await userEvent.click(trigger)
  const panel = await screen.findByRole('dialog', { name: 'Available Balance' })
  expect(
    within(panel).getByRole('progressbar', { name: 'GPT monthly' })
  ).toHaveAttribute('aria-valuenow', '25')
  expect(within(panel).getByText('Remaining $75')).toBeVisible()
  expect(within(panel).getByText('Unlimited plan')).toBeVisible()
  expect(
    within(panel).queryByRole('progressbar', { name: 'Unlimited plan' })
  ).not.toBeInTheDocument()
  expect(within(panel).queryByText('Frozen plan')).not.toBeInTheDocument()
  expect(within(panel).queryByText('Spent plan')).not.toBeInTheDocument()
  expect(within(panel).queryByText('Expired plan')).not.toBeInTheDocument()
})

it('keeps a frozen subscription discoverable when none are active', async () => {
  renderMenus({
    subscriptions: [
      {
        plan_title: 'Spent while paused',
        subscription: {
          id: 2,
          plan_id: 2,
          user_id: 7,
          status: 'frozen',
          start_time: 100,
          frozen_at: 120,
          end_time: 150,
          amount_total: 1000,
          amount_used: 1000,
        },
      },
      {
        plan_title: 'Paused',
        subscription: {
          id: 1,
          plan_id: 1,
          user_id: 7,
          status: 'frozen',
          start_time: 100,
          frozen_at: 120,
          end_time: 150,
          amount_total: 0,
          amount_used: 0,
        },
      },
    ],
  })
  const shortcut = screen.getByRole('button', { name: 'My Subscriptions' })
  await waitFor(() => expect(shortcut).toHaveAccessibleDescription('1 frozen'))
  await userEvent.click(screen.getByRole('button', { name: 'Balance details' }))
  const balance = await screen.findByRole('dialog', {
    name: 'Available Balance',
  })
  expect(within(balance).getByText('1 frozen')).toBeVisible()
  expect(
    within(balance).queryByText('No subscription records')
  ).not.toBeInTheDocument()
})

it('shows an unavailable count and retry when subscriptions fail instead of claiming no subscriptions', async () => {
  renderMenus({ failSubscriptions: true })
  const trigger = screen.getByRole('button', { name: 'Balance details' })
  await userEvent.click(trigger)
  expect(
    await screen.findByText('Unable to load subscription details.')
  ).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'My Subscriptions' })
  ).not.toHaveTextContent('0')
  expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible()
})

it('opens the subscription manager directly from the header and restores keyboard focus', async () => {
  renderMenus()
  const user = userEvent.setup()
  const shortcut = screen.getByRole('button', { name: 'My Subscriptions' })
  expect(shortcut).toHaveAttribute('aria-haspopup', 'dialog')
  expect(shortcut).toHaveAttribute('aria-expanded', 'false')
  shortcut.focus()
  await user.keyboard('{Enter}')
  const panel = await screen.findByRole('dialog', { name: 'My Subscriptions' })
  expect(
    await within(panel).findByRole('region', { name: 'Freeze cards' })
  ).toHaveTextContent('3')
  expect(shortcut).toHaveAttribute('aria-expanded', 'true')
  expect(
    screen.queryByRole('dialog', { name: 'Available Balance' })
  ).not.toBeInTheDocument()
  await user.keyboard('{Escape}')
  await waitFor(() => expect(shortcut).toHaveFocus())
})

it('shows retry instead of a false empty subscription and card balance on initial failure', async () => {
  renderMenus({ failSubscriptions: true })
  await userEvent.click(
    screen.getByRole('button', { name: 'My Subscriptions' })
  )
  const panel = await screen.findByRole('dialog', { name: 'My Subscriptions' })
  expect(
    await within(panel).findByRole('button', { name: 'Retry' })
  ).toBeEnabled()
  expect(
    within(panel).queryByRole('region', { name: 'Freeze cards' })
  ).not.toBeInTheDocument()
  expect(
    within(panel).queryByText('No subscription records')
  ).not.toBeInTheDocument()
})

it('opens subscriptions from balance details and restores focus to the balance button', async () => {
  renderMenus()
  const user = userEvent.setup()
  const trigger = screen.getByRole('button', { name: 'Balance details' })
  trigger.focus()
  await user.keyboard('{Enter}')
  await user.click(
    await screen.findByRole('button', { name: 'Manage Subscriptions' })
  )
  const panel = await screen.findByRole('dialog', { name: 'My Subscriptions' })
  expect(
    await within(panel).findByText('No subscription records')
  ).toBeVisible()
  await user.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  await waitFor(() => expect(trigger).toHaveFocus())
})

it('keeps balance details focused on account data without duplicating wallet navigation', async () => {
  renderMenus()
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Balance details' }))
  const panel = await screen.findByRole('dialog', { name: 'Available Balance' })
  expect(
    within(panel).queryByRole('button', { name: 'USDT recharge' })
  ).not.toBeInTheDocument()
  expect(
    within(panel).queryByRole('button', { name: 'Online recharge' })
  ).not.toBeInTheDocument()
  expect(
    within(panel).queryByRole('button', { name: 'My Orders' })
  ).not.toBeInTheDocument()
  expect(
    within(panel).getByRole('button', { name: 'Manage Subscriptions' })
  ).toBeVisible()
})

it('shows unavailable amounts on a failed balance request instead of a zero balance', async () => {
  renderMenus({ failBalance: true })
  await userEvent.click(screen.getByRole('button', { name: 'Balance details' }))
  expect(await screen.findByText('Unable to refresh balance.')).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Balance details' })
  ).toHaveTextContent('—')
  expect(screen.queryByText('$0')).not.toBeInTheDocument()
})

it('hides balance and recharge entries when the wallet module is disabled', async () => {
  renderMenus({ hidden: true })
  expect(
    screen.queryByRole('button', { name: 'Balance details' })
  ).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Account menu' }))
  expect(
    screen.queryByRole('menuitem', { name: 'Wallet' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('menuitem', { name: 'Referral Program' })
  ).not.toBeInTheDocument()
})

it('keeps the sidebar account menu compact without repeating sidebar links or the header theme switch', async () => {
  renderMenus()
  const user = userEvent.setup()
  const trigger = screen.getByRole('button', { name: 'Account menu' })
  trigger.focus()
  await user.keyboard('{Enter}')
  const menu = screen.getByRole('menu')
  expect(menu).toHaveAttribute('data-side', 'top')
  expect(within(menu).getByText('wallet@example.test')).toBeVisible()
  for (const name of [
    'Profile',
    'API Keys',
    'Security & Access',
    'Wallet',
    'System Settings',
    'Theme',
    'Contact support',
    'Referral Program',
  ]) {
    expect(
      within(menu).queryByRole('menuitem', { name })
    ).not.toBeInTheDocument()
  }
  await user.click(
    within(menu).getByRole('menuitem', { name: 'Interface Language' })
  )
  expect(await screen.findByRole('menuitem', { name: 'English' })).toBeVisible()
  await user.keyboard('{Escape}')
  expect(
    screen.queryByRole('menuitem', { name: 'Referral Program' })
  ).not.toBeInTheDocument()
})

it('keeps the sign-out confirmation available above the sidebar and restores focus when canceled', async () => {
  renderMenus()
  const user = userEvent.setup()
  const trigger = screen.getByRole('button', { name: 'Account menu' })
  await user.click(trigger)
  await user.click(screen.getByRole('menuitem', { name: 'Sign out' }))
  const confirmation = await screen.findByRole('alertdialog', {
    name: 'Sign out',
  })
  expect(confirmation).toHaveClass('z-80')
  await user.click(within(confirmation).getByRole('button', { name: 'Cancel' }))
  await waitFor(() =>
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  )
  await waitFor(() => expect(trigger).toHaveFocus())
})

it.each([false, true])(
  'offers sign-out in the mobile header when the wallet is hidden: %s',
  async (hidden) => {
    renderMenus({ headerWidth: 390, hidden })
    const user = userEvent.setup()
    const header = await screen.findByRole('banner')
    const trigger = await within(header).findByRole('button', {
      name: 'Account menu',
    })
    const balance = within(header).queryByRole('button', {
      name: 'Balance details',
    })
    const subscriptions = within(header).queryByRole('button', {
      name: 'My Subscriptions',
    })
    if (hidden) {
      expect(subscriptions).not.toBeInTheDocument()
      expect(balance).not.toBeInTheDocument()
    } else {
      expect(subscriptions).toBeVisible()
      expect(within(header).getByText('Plans')).toHaveClass('md:hidden')
      expect(within(header).getByText('My Subscriptions')).toHaveClass(
        'hidden',
        'md:inline'
      )
      expect(
        within(header).getByRole('link', { name: 'Go to home' })
      ).toBeVisible()
      expect(balance).toBeVisible()
    }
    await user.click(trigger)
    await user.click(screen.getByRole('menuitem', { name: 'Sign out' }))
    const confirmation = await screen.findByRole('alertdialog', {
      name: 'Sign out',
    })
    await user.click(
      within(confirmation).getByRole('button', { name: 'Cancel' })
    )
    await waitFor(() => expect(trigger).toHaveFocus())
  }
)

it('keeps the desktop header focused on the balance menu', async () => {
  renderMenus({ headerWidth: 1280 })
  const header = await screen.findByRole('banner')
  expect(
    within(header).getByRole('button', { name: 'Balance details' })
  ).toBeVisible()
  expect(
    within(header).queryByRole('button', { name: 'Account menu' })
  ).not.toBeInTheDocument()
})
