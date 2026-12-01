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
import { Bell, Check, CheckCheck, Clock3 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter } from '@/components/ui/card'
import type { NotificationsController } from '@/hooks/use-notifications'
import { toIntlLocale } from '@/i18n/languages'
import type { SystemNotification } from '@/lib/notifications'
import { formatDateTimeObject } from '@/lib/time'
import { cn } from '@/lib/utils'

import { NotificationArticle } from './notification-article'

function TimelineEntry(props: {
  item: SystemNotification
  read: boolean
  onRead: () => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const parsedDate = props.item.publishDate
    ? new Date(props.item.publishDate)
    : null
  const date =
    parsedDate && Number.isFinite(parsedDate.getTime()) ? parsedDate : null
  return (
    <li className='relative grid min-w-0 gap-3 sm:grid-cols-[96px_minmax(0,1fr)] sm:gap-8'>
      <div
        className='text-muted-foreground relative hidden pt-6 text-right sm:block'
        data-slot='notification-date'
      >
        {date ? (
          <time
            dateTime={date.toISOString()}
            aria-label={formatDateTimeObject(date)}
          >
            <span className='text-foreground block text-3xl leading-none font-light tabular-nums'>
              {new Intl.DateTimeFormat(locale, { day: '2-digit' }).format(date)}
            </span>
            <span className='mt-2 block text-xs'>
              {new Intl.DateTimeFormat(locale, {
                month: 'short',
                year: 'numeric',
              }).format(date)}
            </span>
          </time>
        ) : (
          <span className='text-xs'>{t('System Notice')}</span>
        )}
        <span
          aria-hidden
          className={cn(
            'ring-background absolute top-8 -right-[21px] z-10 size-2.5 rounded-full ring-4',
            props.read ? 'bg-border' : 'bg-primary'
          )}
        />
      </div>
      <Card
        className={cn(
          'min-w-0 gap-0 rounded-xl border py-0 shadow-sm ring-0',
          !props.read && 'border-l-primary border-l-2'
        )}
      >
        <CardContent className='p-5 sm:p-7'>
          <NotificationArticle
            item={props.item}
            read={props.read}
            metadata={
              <div className='flex items-center justify-between gap-3'>
                <span className='text-muted-foreground flex items-center gap-1.5 text-xs'>
                  <Bell className='size-3.5' />
                  {props.item.kind === 'notice'
                    ? t('System Notice')
                    : t('Announcements')}
                </span>
                {!props.read && (
                  <Badge
                    variant='secondary'
                    className='bg-primary/10 text-primary border-0 px-2.5'
                  >
                    <span
                      className='bg-primary size-1.5 rounded-full'
                      aria-hidden
                    />
                    {t('Unread')}
                  </Badge>
                )}
              </div>
            }
          />
        </CardContent>
        <CardFooter className='bg-muted/20 min-h-14 flex-wrap justify-between gap-3 px-5 py-3 sm:px-7'>
          <span className='text-muted-foreground flex items-center gap-1.5 text-xs'>
            <Clock3 className='size-3.5' aria-hidden />
            {date ? formatDateTimeObject(date) : '—'}
          </span>
          {props.read ? (
            <span className='text-muted-foreground flex items-center gap-1 text-xs'>
              <CheckCheck className='size-3.5' />
              {t('Read')}
            </span>
          ) : (
            <Button
              variant='ghost'
              size='sm'
              className='text-primary h-8 rounded-lg px-2'
              onClick={props.onRead}
            >
              <Check className='size-3.5' />
              {t('Mark as read')}
            </Button>
          )}
        </CardFooter>
      </Card>
    </li>
  )
}

export function NotificationTimeline(props: {
  notifications: NotificationsController
  items: SystemNotification[]
  unreadOnly?: boolean
}) {
  const { t } = useTranslation()
  if (props.notifications.loading) return <LoadingState />
  if (!props.items.length) {
    return (
      <EmptyState
        icon={props.unreadOnly ? CheckCheck : Bell}
        title={
          props.unreadOnly
            ? t('No unread notifications')
            : t('No system announcements')
        }
        className='bg-background rounded-xl border py-16'
      />
    )
  }
  return (
    <ol
      aria-label={t('Timeline')}
      className='before:bg-border relative space-y-6 before:absolute before:top-8 before:bottom-8 before:left-[111px] before:hidden before:w-px sm:before:block'
    >
      {props.items.map((item) => (
        <TimelineEntry
          key={item.key}
          item={item}
          read={props.notifications.isRead(item.key)}
          onRead={() => props.notifications.markItemRead(item.key)}
        />
      ))}
    </ol>
  )
}
