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
import { Bell } from 'lucide-react'
import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import type { NotificationsController } from '@/hooks/use-notifications'

const NotificationCenter = lazy(
  () => import('@/features/notifications/notification-center')
)

export function NotificationTrigger(props: {
  notifications: NotificationsController
}) {
  const { t } = useTranslation()
  const notifications = props.notifications
  return (
    <Button
      variant='ghost'
      size='icon'
      className='relative size-9'
      aria-label={t('Notifications')}
      onClick={notifications.openPopover}
    >
      <Bell className='size-[1.2rem]' />
      {notifications.unreadCount > 0 && (
        <Badge
          variant='destructive'
          className='absolute -top-1 -right-1 h-5 min-w-5 justify-center px-1 text-[10px]'
        >
          {notifications.unreadCount > 99 ? '99+' : notifications.unreadCount}
        </Badge>
      )}
    </Button>
  )
}

// Retain the existing header integration; the content is now a centered dialog.
export function NotificationPopover(props: {
  notifications: NotificationsController
}) {
  return (
    <>
      <NotificationTrigger notifications={props.notifications} />
      {props.notifications.popoverOpen && (
        <Suspense fallback={null}>
          <NotificationCenter notifications={props.notifications} />
        </Suspense>
      )}
    </>
  )
}
