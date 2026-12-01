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
import { useQuery } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'

import { useStatus } from '@/hooks/use-status'
import { getNotice } from '@/lib/api'
import { buildNotifications } from '@/lib/notifications'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'
import { useNotificationStore } from '@/stores/notification-store'

const EMPTY_KEYS: string[] = []
const EMPTY_ANNOUNCEMENTS: unknown[] = []

export function useNotifications() {
  const userId = useAuthStore((state) => state.auth.user?.id)
  const account = userId ? `user:${userId}` : 'guest'
  const readKeys = useNotificationStore(
    (state) => state.readByAccount[account] ?? EMPTY_KEYS
  )
  const markRead = useNotificationStore((state) => state.markRead)
  const [view, setView] = useState<{
    account: string
    open: boolean
    selectedKey?: string
  } | null>(null)
  const [now, setNow] = useState(Date.now)
  const {
    data,
    isLoading: noticeLoading,
    refetch: refetchNotice,
  } = useQuery({
    queryKey: ['notice'],
    queryFn: async () => requireServerSuccess(await getNotice()),
    staleTime: 60_000,
  })
  const { status, loading: statusLoading } = useStatus()
  const announcements =
    status?.announcements_enabled && Array.isArray(status.announcements)
      ? status.announcements
      : EMPTY_ANNOUNCEMENTS
  const notice = data?.success ? (data.data || '').trim() : ''
  // Wake at the next scheduled publication, including on a page left open.
  useEffect(() => {
    const future = announcements
      .flatMap((item: unknown) => {
        if (
          !item ||
          typeof item !== 'object' ||
          !('publishDate' in item) ||
          typeof item.publishDate !== 'string'
        ) {
          return []
        }
        return [Date.parse(item.publishDate)]
      })
      .filter((time) => Number.isFinite(time) && time > Date.now())
    if (!future.length) return
    const timer = window.setTimeout(
      () => setNow(Date.now()),
      Math.min(
        Math.max(1, Math.min(...future) - Date.now() + 10),
        2_147_483_647
      )
    )
    return () => window.clearTimeout(timer)
  }, [announcements, now])
  const items = useMemo(
    () => buildNotifications(notice, announcements, Math.max(now, Date.now())),
    [notice, announcements, now]
  )
  const readSet = useMemo(() => new Set(readKeys), [readKeys])
  const unreadItems = useMemo(
    () => items.filter((item) => !readSet.has(item.key)),
    [items, readSet]
  )
  const currentView = view?.account === account ? view : null
  const selected =
    items.find((item) => item.key === currentView?.selectedKey) ??
    unreadItems[0] ??
    items[0]
  const loading = noticeLoading || statusLoading
  const popoverOpen = currentView?.open ?? (!loading && unreadItems.length > 0)

  const setPopoverOpen = (open: boolean) =>
    setView({
      account,
      open,
      selectedKey: open ? (unreadItems[0]?.key ?? items[0]?.key) : undefined,
    })
  const markCurrentRead = () => {
    if (!selected) return
    markRead(account, [selected.key])
    const next = unreadItems.find((item) => item.key !== selected.key)
    setView({ account, open: !!next, selectedKey: next?.key })
  }
  const markAllRead = () => {
    markRead(
      account,
      items.map((item) => item.key)
    )
    setView({ account, open: false })
  }

  return {
    items,
    unreadItems,
    selected,
    loading,
    popoverOpen,
    unreadCount: unreadItems.length,
    isRead: (key: string) => readSet.has(key),
    setPopoverOpen,
    openPopover: () => setPopoverOpen(true),
    selectItem: (key: string) =>
      setView({ account, open: true, selectedKey: key }),
    markItemRead: (key: string) => markRead(account, [key]),
    markCurrentRead,
    markAllRead,
    refetchNotice,
  }
}

export type NotificationsController = ReturnType<typeof useNotifications>
