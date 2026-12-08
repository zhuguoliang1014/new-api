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
import { render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { SummaryCards } from '../summary-cards'

const originalConfig = useSystemConfigStore.getState().config

afterEach(() => {
  useAuthStore.getState().auth.reset()
  useSystemConfigStore.setState({ config: originalConfig })
})

it.each([
  { usedQuota: 61_500_000, requests: 2048, spent: '$123', count: '2,048' },
  { usedQuota: 0, requests: 0, spent: '$0', count: '0' },
])(
  'shows lifetime spending and request totals separately from the last 24 hours: %j',
  async ({ usedQuota, requests, spent, count }) => {
    useSystemConfigStore.setState({
      config: {
        ...originalConfig,
        currency: { ...DEFAULT_CURRENCY_CONFIG, quotaDisplayType: 'USD' },
      },
    })
    useAuthStore.getState().auth.setUser({
      id: 7,
      username: 'usage-user',
      role: 1,
      quota: 5_000_000,
      used_quota: usedQuota,
      request_count: requests,
    })
    vi.spyOn(api, 'get').mockResolvedValue({
      data: {
        success: true,
        data: [
          {
            created_at: Math.floor(Date.now() / 1000),
            quota: 500_000,
            count: 9,
          },
        ],
      },
    })
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    client.setQueryData(['status'], { display_in_currency: true })
    const router = createRouter({
      routeTree: createRootRoute({ component: SummaryCards }),
      history: createMemoryHistory({ initialEntries: ['/'] }),
    })
    await router.load()
    render(
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    )

    const spending = await screen.findByRole('group', { name: 'Total spent' })
    expect(within(spending).getByText(spent)).toBeVisible()
    expect(
      within(screen.getByRole('group', { name: 'Total requests' })).getByText(
        count
      )
    ).toBeVisible()
    expect(
      await within(
        screen.getByRole('group', { name: 'Last 24h usage' })
      ).findByText('$1')
    ).toBeVisible()
  }
)
