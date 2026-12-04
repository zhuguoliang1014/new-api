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
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  act,
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { CacheStatsDialog } from '@/features/system-settings/general/channel-affinity/cache-stats-dialog'
import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { LOG_TYPE_ENUM } from '../../constants'
import { usageLogSchema } from '../../data/schema'
import { UserInfoDialog } from '../dialogs/user-info-dialog'
import { UsageLogsProvider, useUsageLogsContext } from '../usage-logs-provider'
import { UsageLogsTable } from '../usage-logs-table'

const records = [
  usageLogSchema.parse({
    id: 2,
    user_id: 1,
    username: 'alice',
    token_name: 'alpha',
    group: 'team-a',
    channel: 77,
    channel_name: 'Stable pool',
    model_name: 'gpt-6.1-sol',
    created_at: 1796222628,
    type: 2,
    content: 'first record',
    quota: 5000,
    is_stream: true,
    other: JSON.stringify({
      billing_source: 'wallet',
      endpoint: 'api.aiproxycode.com',
      endpoint_ratio: 1,
      billing_group_ratio: 0.3,
      admin_info: {
        channel_affinity: {
          rule_name: 'Stable pool affinity',
          selected_group: 'team-a',
          key_hint: 'test-key',
          key_fp: 'test-key-fingerprint',
        },
      },
    }),
  }),
  usageLogSchema.parse({
    id: 1,
    user_id: 2,
    username: 'bob',
    token_name: 'beta',
    group: 'team-a',
    channel: 116,
    channel_name: 'Other pool',
    model_name: 'deepseek-v4.1-flash',
    created_at: 1796222619,
    type: 2,
    content: 'second record',
    quota: 6000,
    other: JSON.stringify({ billing_source: 'wallet' }),
  }),
]
function Fixture() {
  const context = useUsageLogsContext()
  return (
    <>
      <button
        type='button'
        onClick={() =>
          context.setViewScope(context.viewScope === 'all' ? 'self' : 'all')
        }
      >
        Switch scope
      </button>
      <UsageLogsTable logCategory='common' />
      <CacheStatsDialog
        open={context.affinityDialogOpen}
        onOpenChange={context.setAffinityDialogOpen}
        target={
          context.affinityTarget
            ? {
                rule_name: context.affinityTarget.rule_name ?? '',
                using_group:
                  context.affinityTarget.using_group ||
                  context.affinityTarget.selected_group ||
                  '',
                key_hint: context.affinityTarget.key_hint ?? '',
                key_fp: context.affinityTarget.key_fp ?? '',
              }
            : null
        }
      />
      <UserInfoDialog
        userId={context.selectedUserId}
        open={context.userInfoDialogOpen}
        onOpenChange={context.setUserInfoDialogOpen}
      />
    </>
  )
}
async function renderList(initialEntry = '/usage-logs/common') {
  useAuthStore
    .getState()
    .auth.setUser({ id: 9, username: 'admin', role: ROLE.ADMIN })
  let latest = records
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    let data: unknown = {}
    if (url.startsWith('/api/log?') || url.startsWith('/api/log/self?')) {
      data = { items: latest, total: 200 }
    } else if (url === '/api/log/channel_affinity_usage_cache') {
      data = { hit: 12, total: 15 }
    } else if (url === '/api/user/1') {
      data = {
        id: 1,
        username: 'alice',
        display_name: 'Alice account',
        quota: 25000000,
        used_quota: 12300000,
        request_count: 1280,
        group: 'team-a',
        remark: 'Full user information',
      }
    } else if (url === '/api/subscription/admin/users/1/subscriptions') {
      data = [
        {
          plan_title: 'Active example plan',
          subscription: {
            id: 146,
            user_id: 1,
            plan_id: 43,
            status: 'active',
            start_time: 1796169600,
            end_time: 1893456000,
            amount_total: 190000000,
            amount_used: 10000000,
          },
        },
      ]
    } else if (url === '/api/group/') data = ['team-a']
    else if (url.includes('/stat?')) data = { quota: 0, rpm: 0, tpm: 0 }
    return { data: { success: true, data } }
  })
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const logs = createRoute({
    getParentRoute: () => auth,
    path: '/usage-logs/$section',
    component: Fixture,
    validateSearch: (search: Record<string, unknown>) => search,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([logs])]),
    history: createMemoryHistory({ initialEntries: [initialEntry] }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const rendered = render(
    <QueryClientProvider client={client}>
      <UsageLogsProvider>
        <RouterProvider router={router} />
      </UsageLogsProvider>
    </QueryClientProvider>
  )
  await screen.findByText('$0.01')
  await waitFor(() => expect(client.isFetching()).toBe(0))
  return {
    ...rendered,
    router,
    client,
    get,
    setLatest: (value: typeof records) => {
      latest = value
    },
  }
}
afterEach(() => {
  cleanup()
  localStorage.clear()
  useAuthStore.setState(useAuthStore.getInitialState(), true)
  useSystemConfigStore.setState(useSystemConfigStore.getInitialState(), true)
})

function setViewportWidth(width: number) {
  const original = window.matchMedia
  vi.spyOn(window, 'matchMedia').mockImplementation((query) => {
    const maximum = query.match(/max-width:\s*(\d+)px/)
    return {
      ...original(query),
      matches: !!maximum && width <= Number(maximum[1]),
    }
  })
}

test('gives a system event its own summary spanning the visible request columns', async () => {
  setViewportWidth(1280)
  const user = userEvent.setup()
  const fixture = await renderList()
  const content = 'A long system event message recorded for troubleshooting.'
  fixture.setLatest([
    ...records,
    {
      ...records[0],
      id: 3,
      type: LOG_TYPE_ENUM.SYSTEM,
      content,
      other: '{}',
    },
  ])
  await act(async () => {
    await fixture.client.invalidateQueries({ queryKey: ['logs'] })
  })

  const row = await screen.findByRole('row', { name: /System/ })
  const cells = within(row).getAllByRole('cell')
  const summaryCell = within(row).getByText(content).closest('td')
  expect(
    screen.getAllByRole('columnheader').map((header) => header.dataset.columnId)
  ).toEqual([
    'created_at',
    'channel',
    'user',
    'token_name',
    'model_name',
    'is_stream',
    'prompt_tokens',
    'quota',
    'use_time',
    'content',
  ])
  expect(cells[1]).toHaveAttribute('data-column-id', 'channel')
  expect(summaryCell).toBe(cells[3])
  expect(summaryCell?.colSpan).toBe(
    screen.getAllByRole('columnheader').length - 4
  )
  expect(
    within(cells[2]).getByRole('button', { name: 'User: alice' })
  ).toBeVisible()
  const detailsButton = within(row).getByRole('button', {
    name: 'View details',
  })
  expect(detailsButton.closest('td')).toBe(cells.at(-1))
  expect(cells.at(-1)).not.toHaveTextContent(content)
  await user.click(detailsButton)
  const dialog = await screen.findByRole('dialog')
  expect(within(dialog).getByText(content)).toBeVisible()
})

test('shows a localized account event directly on a mobile card', async () => {
  setViewportWidth(390)
  const fixture = await renderList()
  fixture.setLatest([
    ...records,
    {
      ...records[0],
      id: 3,
      type: LOG_TYPE_ENUM.TOPUP,
      content: 'legacy fallback',
      other: JSON.stringify({
        content_parts: [
          { key: 'Credit received: {{amount}}', params: { amount: '$5.00' } },
        ],
      }),
    },
  ])
  await act(async () => {
    await fixture.client.invalidateQueries({ queryKey: ['logs'] })
  })
  expect(await screen.findByText('Credit received: $5.00')).toBeVisible()
  expect(screen.queryByText('legacy fallback')).not.toBeInTheDocument()
})

test.each([320, 1280])(
  'shows an orange affinity star only for the matching channel and opens its cache details at %dpx',
  async (width) => {
    setViewportWidth(width)
    const user = userEvent.setup()
    const { get } = await renderList()
    const star = screen.getByRole('button', { name: 'Channel Affinity' })
    expect(star).toBeVisible()
    expect(star).toHaveClass('text-amber-500')
    await user.click(star)
    const dialog = await screen.findByRole('dialog', {
      name: 'Channel Affinity: Upstream Cache Hit',
    })
    expect(await within(dialog).findByText('12/15 (80.00%)')).toBeVisible()
    expect(get).toHaveBeenCalledWith(
      '/api/log/channel_affinity_usage_cache',
      expect.objectContaining({
        params: {
          rule_name: 'Stable pool affinity',
          using_group: 'team-a',
          key_hint: 'test-key',
          key_fp: 'test-key-fingerprint',
        },
      })
    )
  }
)

test.each([320, 1280])(
  'keeps consume and streaming labels visually distinct at %dpx',
  async (width) => {
    setViewportWidth(width)
    await renderList()
    for (const label of screen.getAllByText('Consume')) {
      expect(label.closest('.text-success')).not.toBeNull()
    }
    expect(screen.getByText('Stream')).toHaveClass('text-info')
  }
)

test('quick filters preserve other criteria, reset the page, and can be removed individually', async () => {
  const user = userEvent.setup()
  const fixture = await renderList(
    '/usage-logs/common?page=2&group=team-a&startTime=1796169600000&endTime=1796256000000'
  )
  await user.click(
    screen.getByRole('button', { name: 'Filter: Model · gpt-6.1-sol' })
  )
  await waitFor(() =>
    expect(fixture.router.state.location.search).toMatchObject({
      page: 1,
      group: 'team-a',
      model: 'gpt-6.1-sol',
      startTime: 1796169600000,
      endTime: 1796256000000,
    })
  )
  await user.click(
    screen.getByRole('button', { name: 'Remove filter: Model: gpt-6.1-sol' })
  )
  await waitFor(() =>
    expect(fixture.router.state.location.search.model).toBeUndefined()
  )
  expect(fixture.router.state.location.search.group).toBe('team-a')
})

test.each([
  ['Model', 'gpt-6.1-sol', 'model'],
  ['Channel', '77', 'channel'],
  ['Token', 'alpha', 'token'],
  ['User', 'alice', 'username'],
])(
  'tapping the %s shortcut on a mobile card applies the filter immediately',
  async (label, value, field) => {
    setViewportWidth(320)
    const user = userEvent.setup()
    const { router } = await renderList(
      '/usage-logs/common?page=2&group=team-a'
    )
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Filter · #2' }))
    const shortcut = screen.getByRole('button', {
      name: `Filter: ${label} · ${value}`,
    })
    expect(shortcut).toBeVisible()
    await user.click(shortcut)
    await waitFor(() =>
      expect(router.state.location.search).toMatchObject({
        [field]: value,
        group: 'team-a',
        page: 1,
      })
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  }
)

test('opens adjacent log details in a drawer and keeps the page and filters intact', async () => {
  const user = userEvent.setup()
  const fixture = await renderList('/usage-logs/common?group=team-a')
  const initialLocation = fixture.router.state.location.href
  await user.click(screen.getAllByRole('button', { name: 'View details' })[0])
  const drawer = screen.getByRole('dialog', { name: /Log Details/ })
  expect(within(drawer).getByText('first record')).toBeVisible()
  expect(
    within(drawer).getByRole('button', { name: 'Previous log' })
  ).toBeDisabled()
  await user.click(within(drawer).getByRole('button', { name: 'Next log' }))
  expect(within(drawer).getByText('second record')).toBeVisible()
  expect(
    within(drawer).getByRole('button', { name: 'Next log' })
  ).toBeDisabled()
  await user.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  expect(fixture.router.state.location.href).toBe(initialLocation)
})

test.each([320, 1280])(
  'masks active sensitive filters and hides their shortcuts in privacy mode at %dpx',
  async (width) => {
    setViewportWidth(width)
    const user = userEvent.setup()
    await renderList(
      '/usage-logs/common?group=team-a&username=alice&token=alpha'
    )
    const sensitiveShortcuts = [
      'Filter: User · alice',
      'Filter: Token · alpha',
      'Filter: Channel · 77',
    ]
    if (width === 320) {
      await user.click(screen.getByRole('button', { name: 'Filter · #2' }))
    }
    for (const name of sensitiveShortcuts) {
      expect(screen.getByRole('button', { name })).toBeInTheDocument()
    }
    if (width === 320) await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'Hide' }))
    if (width === 320) {
      await user.click(screen.getByRole('button', { name: 'Filter · #2' }))
    }
    for (const name of [...sensitiveShortcuts, 'Channel Affinity']) {
      expect(screen.queryByRole('button', { name })).not.toBeInTheDocument()
    }
    expect(
      screen.getByRole('button', { name: 'Filter: Model · gpt-6.1-sol' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Remove filter: User: ••••' })
    ).toBeVisible()
    expect(
      screen.queryByRole('button', { name: /Remove filter:.*alice/ })
    ).not.toBeInTheDocument()
  }
)

test('persists density separately for admin and personal views', async () => {
  const user = userEvent.setup()
  await renderList()
  const compact = screen.getByRole('button', { name: 'Compact' })
  await user.click(compact)
  expect(compact).toHaveAttribute('aria-pressed', 'true')
  expect(localStorage.getItem('usage-logs:9:admin:density')).toBe('compact')
  await user.click(screen.getByRole('button', { name: 'Switch scope' }))
  await waitFor(() => expect(compact).toHaveAttribute('aria-pressed', 'false'))
  await user.click(screen.getByRole('button', { name: 'Switch scope' }))
  expect(compact).toHaveAttribute('aria-pressed', 'true')
})

test('holds incoming logs until explicitly accepted and pauses fetching in an open drawer', async () => {
  const user = userEvent.setup()
  const fixture = await renderList()
  const incoming = {
    ...records[0],
    id: 3,
    content: 'new record',
    model_name: 'new-model',
  }
  fixture.setLatest([incoming, ...records])
  await user.click(screen.getByRole('button', { name: 'Live updates' }))
  expect(await screen.findByText('New logs available')).toBeVisible()
  expect(screen.queryByText('new-model')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Show new logs' }))
  expect(await screen.findByText('new-model')).toBeVisible()
  expect(screen.queryByText('New logs available')).not.toBeInTheDocument()
  await user.click(screen.getAllByRole('button', { name: 'View details' })[0])
  const callsBefore = fixture.get.mock.calls.filter(([url]) =>
    url.startsWith('/api/log?')
  ).length
  await act(async () => {
    await fixture.client.invalidateQueries({ queryKey: ['usage-log-updates'] })
  })
  expect(
    fixture.get.mock.calls.filter(([url]) => url.startsWith('/api/log?'))
  ).toHaveLength(callsBefore)
  await user.keyboard('{Escape}')
  await waitFor(() =>
    expect(
      fixture.get.mock.calls.filter(([url]) => url.startsWith('/api/log?'))
        .length
    ).toBeGreaterThan(callsBefore)
  )
})

test('closes global details when access changes to personal scope', async () => {
  const user = userEvent.setup()
  const fixture = await renderList()
  await user.click(screen.getAllByRole('button', { name: 'View details' })[0])
  expect(screen.getByRole('dialog')).toBeVisible()
  await act(async () => {
    useAuthStore
      .getState()
      .auth.setUser({ id: 9, username: 'admin', role: ROLE.USER })
  })
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  await waitFor(() =>
    expect(
      fixture.get.mock.calls.some(([url]) => url.startsWith('/api/log/self?'))
    ).toBe(true)
  )
})

test('pauses live requests while selecting text and resumes after the selection clears', async () => {
  const user = userEvent.setup()
  const fixture = await renderList()
  await user.click(screen.getByRole('button', { name: 'Live updates' }))
  await waitFor(() => expect(fixture.client.isFetching()).toBe(0))
  const selection = window.getSelection()
  if (!selection) {
    throw new Error('Text selection is unavailable')
  }
  const range = document.createRange()
  range.selectNodeContents(screen.getByText('$0.01'))
  await act(async () => {
    selection.removeAllRanges()
    selection.addRange(range)
    document.dispatchEvent(new Event('selectionchange'))
  })
  expect(selection.isCollapsed).toBe(false)
  expect(screen.getByRole('button', { name: 'Live updates' })).toHaveAttribute(
    'title',
    'Live updates paused while reading'
  )
  const callsBefore = fixture.get.mock.calls.filter(([url]) =>
    url.startsWith('/api/log?')
  ).length
  await act(async () => {
    await fixture.client.invalidateQueries({ queryKey: ['usage-log-updates'] })
  })
  expect(
    fixture.get.mock.calls.filter(([url]) => url.startsWith('/api/log?'))
  ).toHaveLength(callsBefore)
  await act(async () => {
    selection.removeAllRanges()
    document.dispatchEvent(new Event('selectionchange'))
  })
  await waitFor(() =>
    expect(
      fixture.get.mock.calls.filter(([url]) => url.startsWith('/api/log?'))
        .length
    ).toBeGreaterThan(callsBefore)
  )
})

test.each([390, 844, 1024])(
  'uses one record per card rather than a horizontal table at %dpx',
  async (width) => {
    setViewportWidth(width)
    await renderList()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
    expect(screen.queryByRole('columnheader')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Compact' })
    ).not.toBeInTheDocument()
    expect(
      screen.getAllByRole('button', { name: 'View details' })
    ).toHaveLength(2)
    expect(
      screen.getByRole('button', { name: 'Model: gpt-6.1-sol' })
    ).toBeVisible()
    expect(screen.getByRole('button', { name: 'Filter' })).toBeVisible()
  }
)

test.each([false, true])(
  'clicking a nickname opens complete user information directly: mobile=%s',
  async (mobile) => {
    setViewportWidth(mobile ? 390 : 1280)
    const user = userEvent.setup()
    const fixture = await renderList()
    await user.click(screen.getByRole('button', { name: 'User: alice' }))
    const dialog = await screen.findByRole('dialog', {
      name: 'User Information',
    })
    expect(await within(dialog).findByText('Alice account')).toBeVisible()
    for (const label of [
      'Balance',
      'Used Quota',
      'Request Count',
      'User Group',
      'Active example plan',
      'Full user information',
    ]) {
      expect(within(dialog).getByText(label)).toBeVisible()
    }
    expect(fixture.get.mock.calls.some(([url]) => url === '/api/user/1')).toBe(
      true
    )
    expect(
      fixture.get.mock.calls.some(
        ([url]) => url === '/api/subscription/admin/users/1/subscriptions'
      )
    ).toBe(true)
  }
)
