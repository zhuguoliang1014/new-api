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
import { beforeEach, expect, it, vi } from 'vitest'

import { NotificationPopover } from '@/components/notification-popover'
import { useNotifications } from '@/hooks/use-notifications'
import { useAuthStore } from '@/stores/auth-store'
import { useNotificationStore } from '@/stores/notification-store'

import { Notifications } from '..'
import NotificationCenter from '../notification-center'

const status = vi.hoisted(() => ({
  notice: '## Service update\n**Welcome** to the new release.',
  announcements: [] as { id: number; content: string; publishDate: string }[],
}))
vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({
    status: {
      announcements_enabled: true,
      announcements: status.announcements,
    },
    loading: false,
  }),
}))
vi.mock('@/lib/api', () => ({
  getNotice: async () => ({
    success: true,
    data: status.notice,
  }),
}))

beforeEach(() => {
  status.announcements = []
  status.notice = '## Service update\n**Welcome** to the new release.'
  useNotificationStore.setState({ readByAccount: {} })
  useAuthStore.getState().auth.setUser(null)
})

function mount(element: React.ReactNode) {
  return render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      {element}
    </QueryClientProvider>
  )
}
function Center() {
  return <NotificationCenter notifications={useNotifications()} />
}

it('automatically centers the unread dialog and acknowledges only on the read button', async () => {
  mount(<Center />)
  const dialog = await screen.findByRole('dialog', {
    name: 'System Announcements',
  })
  expect(
    await within(dialog).findByRole('heading', { name: 'Service update' })
  ).toBeVisible()
  expect(dialog).toHaveClass('sm:max-w-3xl')
  expect(
    within(dialog).getByRole('button', { name: 'Mark all as read' })
  ).toBeEnabled()
  await userEvent.click(
    within(dialog).getByRole('button', { name: 'Mark as read' })
  )
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
})

it('Escape closes the dialog without marking its content read', async () => {
  mount(<Center />)
  await screen.findByRole('dialog')
  await userEvent.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  expect(useNotificationStore.getState().readByAccount).toEqual({})
})

it('the timeline retains notices after marking everything read', async () => {
  mount(<Notifications />)
  expect(
    await screen.findByRole('heading', { name: 'Service update' })
  ).toBeVisible()
  expect(screen.getByRole('list', { name: 'Timeline' })).toHaveClass(
    'sm:before:block'
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Mark all as read' })
  )
  expect(screen.getByRole('heading', { name: 'Service update' })).toBeVisible()
  expect(
    screen.getByRole('button', { name: 'Mark all as read' })
  ).toBeDisabled()
  expect(screen.getByText('Read', { exact: true })).toBeVisible()
})

it('advancing to the next notice resets its reading position without hiding the footer', async () => {
  status.announcements = [
    { id: 2, content: '## Newest update', publishDate: '2026-01-01T00:00:00Z' },
  ]
  mount(<Center />)
  const dialog = await screen.findByRole('dialog')
  await within(dialog).findByRole('heading', { name: 'Newest update' })
  const body = dialog.querySelector<HTMLElement>('[data-slot=dialog-body]')
  if (!body) throw new Error('Missing scrollable dialog body')
  body.scrollTop = 600
  const footer = dialog.querySelector('[data-slot=dialog-footer]')
  expect(body.contains(footer)).toBe(false)
  await userEvent.click(
    within(dialog).getByRole('button', { name: 'Mark as read' })
  )
  await within(dialog).findByRole('heading', { name: 'Service update' })
  expect(body.scrollTop).toBe(0)
})

it('an empty inbox stays closed automatically and disables read actions when opened', async () => {
  status.notice = ''
  function Header() {
    return <NotificationPopover notifications={useNotifications()} />
  }
  mount(<Header />)
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
  const dialog = await screen.findByRole('dialog')
  expect(
    await within(dialog).findByText('No system announcements')
  ).toBeVisible()
  expect(
    within(dialog).getByRole('button', { name: 'Mark as read' })
  ).toBeDisabled()
  expect(
    within(dialog).getByRole('button', { name: 'Mark all as read' })
  ).toBeDisabled()
})

it('unread filtering removes acknowledged notices while keeping them in the full timeline', async () => {
  mount(<Notifications />)
  await screen.findByRole('heading', { name: 'Service update' })
  await userEvent.click(screen.getByRole('tab', { name: /^Unread/ }))
  expect(screen.getByRole('tab', { name: /^Unread/ })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  await userEvent.click(screen.getByRole('button', { name: 'Mark as read' }))
  expect(await screen.findByText('No unread notifications')).toBeVisible()
  expect(
    screen.queryByRole('heading', { name: 'Service update' })
  ).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('tab', { name: /^All/ }))
  expect(
    await screen.findByRole('heading', { name: 'Service update' })
  ).toBeVisible()
})

it('the timeline places dates beside the cards on desktop and stacks the reading area on mobile', async () => {
  status.announcements = [
    { id: 3, content: '## Dated update', publishDate: '2026-01-01T00:00:00Z' },
  ]
  mount(<Notifications />)
  const heading = await screen.findByRole('heading', { name: 'Dated update' })
  const entry = heading.closest('li')
  expect(entry).toHaveClass('sm:grid-cols-[96px_minmax(0,1fr)]', 'min-w-0')
  expect(entry?.querySelector('[data-slot=notification-date]')).toHaveClass(
    'hidden',
    'sm:block'
  )
  expect(entry?.querySelector('time')).toHaveAttribute(
    'datetime',
    '2026-01-01T00:00:00.000Z'
  )
})

it('keyboard navigation switches the timeline filter', async () => {
  mount(<Notifications />)
  await screen.findByRole('heading', { name: 'Service update' })
  const allTab = screen.getByRole('tab', { name: /^All/ })
  allTab.focus()
  await userEvent.keyboard('{ArrowRight}{Enter}')
  expect(screen.getByRole('tab', { name: /^Unread/ })).toHaveAttribute(
    'aria-selected',
    'true'
  )
})
