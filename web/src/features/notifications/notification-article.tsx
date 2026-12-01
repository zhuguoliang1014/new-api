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
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { RichContent } from '@/components/rich-content'
import { Badge } from '@/components/ui/badge'
import type { SystemNotification } from '@/lib/notifications'
import { formatDateTimeObject } from '@/lib/time'

export function NotificationArticle(props: {
  item: SystemNotification
  read: boolean
  metadata?: ReactNode
}) {
  const { t } = useTranslation()
  const date = props.item.publishDate ? new Date(props.item.publishDate) : null
  return (
    <article
      className='min-w-0 space-y-5'
      aria-label={t('Announcement Details')}
    >
      {props.metadata ?? (
        <div className='flex flex-wrap items-center gap-2 text-xs'>
          <Badge variant={props.read ? 'secondary' : 'default'}>
            {props.read ? t('Read') : t('Unread')}
          </Badge>
          <span className='text-muted-foreground'>
            {date && Number.isFinite(date.getTime())
              ? formatDateTimeObject(date)
              : t('System Notice')}
          </span>
        </div>
      )}
      <RichContent
        breaks
        content={props.item.content}
        className='[&_h1]:tracking-tight [&_h2]:text-xl [&_h2]:tracking-tight [&_img]:h-auto [&_img]:max-w-full [&_img]:rounded-xl [&_p]:leading-7 [&_table]:block [&_table]:overflow-x-auto'
      />
      {props.item.extra && (
        <div className='bg-muted/50 rounded-xl border p-4'>
          <RichContent breaks content={props.item.extra} />
        </div>
      )}
    </article>
  )
}
