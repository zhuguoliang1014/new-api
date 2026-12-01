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
import { Bell, Check, CheckCheck } from 'lucide-react'
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import type { NotificationsController } from '@/hooks/use-notifications'

import { NotificationArticle } from './notification-article'

export default function NotificationCenter(props: {
  notifications: NotificationsController
}) {
  const { t } = useTranslation()
  const notifications = props.notifications
  const selected = notifications.selected
  const bodyScrollRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (bodyScrollRef.current) bodyScrollRef.current.scrollTop = 0
  }, [selected?.key])
  let content = <EmptyState icon={Bell} title={t('No system announcements')} />
  if (notifications.loading) {
    content = <LoadingState />
  } else if (selected) {
    content = (
      <div className='space-y-4'>
        <div
          className='text-muted-foreground flex items-center justify-between border-b pb-3 text-xs'
          aria-live='polite'
        >
          <span>
            {t('Notification {{current}} of {{total}}', {
              current:
                notifications.items.findIndex(
                  (item) => item.key === selected.key
                ) + 1,
              total: notifications.items.length,
            })}
          </span>
          <span>
            {t('{{count}} unread notifications', {
              count: notifications.unreadCount,
            })}
          </span>
        </div>
        <NotificationArticle
          key={selected.key}
          item={selected}
          read={notifications.isRead(selected.key)}
        />
      </div>
    )
  }
  return (
    <Dialog
      open={notifications.popoverOpen}
      onOpenChange={notifications.setPopoverOpen}
      title={
        <span className='flex items-center gap-2'>
          <Bell className='size-5' />
          {t('System Announcements')}
        </span>
      }
      description={t('Latest platform updates and notices')}
      contentClassName='sm:max-w-3xl'
      bodyClassName='min-w-0'
      bodyScrollRef={bodyScrollRef}
      footer={
        <>
          <Button
            variant='outline'
            onClick={notifications.markAllRead}
            disabled={!notifications.unreadCount}
          >
            <CheckCheck className='size-4' />
            {t('Mark all as read')}
          </Button>
          <Button
            onClick={notifications.markCurrentRead}
            disabled={!selected || notifications.loading}
          >
            <Check className='size-4' />
            {t('Mark as read')}
          </Button>
        </>
      }
    >
      {content}
    </Dialog>
  )
}
