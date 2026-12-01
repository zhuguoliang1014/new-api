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
import type { PropsWithChildren } from 'react'
import { beforeEach, expect, it, vi } from 'vitest'

import { useAuthStore } from '@/stores/auth-store'
import { useNotificationStore } from '@/stores/notification-store'

import { useNotifications } from '../use-notifications'

const sources = vi.hoisted(() => ({
  announcements: [
    { id: 1, content: 'First update', publishDate: '2026-01-01T00:00:00Z' },
  ],
}))
vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({
    status: {
      announcements_enabled: true,
      announcements: sources.announcements,
    },
    loading: false,
  }),
}))
vi.mock('@/lib/api', () => ({
  getNotice: async () => ({ success: true, data: 'System notice' }),
}))

function wrapper(props: PropsWithChildren) {
  return (
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      {props.children}
    </QueryClientProvider>
  )
}

beforeEach(() => {
  useNotificationStore.setState({ readByAccount: {} })
  useAuthStore.getState().auth.setUser(null)
  sources.announcements = [
    { id: 1, content: 'First update', publishDate: '2026-01-01T00:00:00Z' },
  ]
})

it('opening notifications does not acknowledge unread content', async () => {
  const { result } = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(result.current.loading).toBe(false))
  expect(result.current.popoverOpen).toBe(true)
  expect(result.current.unreadCount).toBe(2)
  act(() => result.current.openPopover())
  expect(result.current.unreadCount).toBe(2)
})

it('acknowledging one notice advances to the next and closes after the last', async () => {
  const { result } = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(result.current.loading).toBe(false))
  const first = result.current.selected?.key
  act(() => result.current.markCurrentRead())
  expect(result.current.unreadCount).toBe(1)
  expect(result.current.selected?.key).not.toBe(first)
  expect(result.current.popoverOpen).toBe(true)
  act(() => result.current.markCurrentRead())
  expect(result.current.unreadCount).toBe(0)
  expect(result.current.popoverOpen).toBe(false)
})

it('marking all read keeps the entire timeline available after remount', async () => {
  const first = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(first.result.current.loading).toBe(false))
  act(() => first.result.current.markAllRead())
  first.unmount()
  const next = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(next.result.current.loading).toBe(false))
  expect(next.result.current.unreadCount).toBe(0)
  expect(next.result.current.items).toHaveLength(2)
  expect(next.result.current.popoverOpen).toBe(false)
  expect(localStorage.getItem('notification-storage-v2')).toContain(
    'announcement:'
  )
})

it('closing without reading leaves content unread and reopens after remount', async () => {
  const first = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(first.result.current.loading).toBe(false))
  act(() => first.result.current.setPopoverOpen(false))
  expect(first.result.current.unreadCount).toBe(2)
  expect(first.result.current.popoverOpen).toBe(false)
  first.unmount()
  const next = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(next.result.current.loading).toBe(false))
  expect(next.result.current.popoverOpen).toBe(true)
})

it('switching accounts does not inherit another account acknowledgements', async () => {
  const { result } = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(result.current.loading).toBe(false))
  act(() => result.current.markAllRead())
  act(() =>
    useAuthStore
      .getState()
      .auth.setUser({ id: 42, username: 'reader', role: 1 })
  )
  expect(result.current.unreadCount).toBe(2)
  expect(result.current.popoverOpen).toBe(true)
  act(() => result.current.markAllRead())
  act(() => useAuthStore.getState().auth.setUser(null))
  expect(result.current.unreadCount).toBe(0)
})

it('editing content under an existing id makes that revision unread', async () => {
  const { result, rerender } = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(result.current.loading).toBe(false))
  act(() => result.current.markAllRead())
  sources.announcements = [
    { ...sources.announcements[0], content: 'Updated content' },
  ]
  rerender()
  expect(result.current.unreadCount).toBe(1)
})

it('selecting a historical notice does not mark unread content read', async () => {
  const { result } = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(result.current.loading).toBe(false))
  const last = result.current.items.at(-1)
  if (!last) throw new Error('Expected a notice')
  act(() => result.current.selectItem(last.key))
  expect(result.current.selected?.key).toBe(last.key)
  expect(result.current.unreadCount).toBe(2)
})

it('scheduled notices become unread when publication time arrives on an open page', async () => {
  const { result, rerender } = renderHook(() => useNotifications(), { wrapper })
  await waitFor(() => expect(result.current.loading).toBe(false))
  vi.useFakeTimers()
  try {
    sources.announcements = [
      {
        id: 2,
        content: 'Scheduled update',
        publishDate: new Date(Date.now() + 1000).toISOString(),
      },
    ]
    rerender()
    expect(result.current.unreadCount).toBe(1)
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1010)
    })
    expect(result.current.unreadCount).toBe(2)
  } finally {
    vi.useRealTimers()
  }
})
