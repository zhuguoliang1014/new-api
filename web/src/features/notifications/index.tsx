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
import { Bell, CheckCheck, History } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Main } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useNotifications } from '@/hooks/use-notifications'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import { NotificationTimeline } from './notification-timeline'

export function Notifications() {
  const { t, i18n } = useTranslation()
  const notifications = useNotifications()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return (
    <Main>
      <div className='bg-muted/20 min-h-0 flex-1 overflow-y-auto'>
        <div className='mx-auto w-full max-w-5xl px-4 py-7 sm:px-8 sm:py-10'>
          <header className='mb-8 flex flex-wrap items-end justify-between gap-5 sm:mb-10'>
            <div className='flex items-start gap-4'>
              <div className='bg-background flex size-12 shrink-0 items-center justify-center rounded-2xl border shadow-sm sm:size-14'>
                <Bell className='size-5 sm:size-6' strokeWidth={1.5} />
              </div>
              <div>
                <h1 className='text-2xl font-semibold tracking-tight sm:text-3xl'>
                  {t('System Announcements')}
                </h1>
                <p className='text-muted-foreground mt-2 text-sm leading-relaxed'>
                  {t('Latest platform updates and notices')}
                </p>
              </div>
            </div>
            <Button
              variant='outline'
              className='bg-background h-10 rounded-lg'
              disabled={!notifications.unreadCount}
              onClick={notifications.markAllRead}
            >
              <CheckCheck className='size-4' />
              {t('Mark all as read')}
            </Button>
          </header>
          <Tabs defaultValue='all' className='gap-7'>
            <div className='flex items-center justify-between gap-3 border-b pb-1'>
              <TabsList variant='line' className='h-11 gap-6 p-0'>
                <TabsTrigger value='all' className='flex-none gap-2 px-0'>
                  {t('All')}
                  <span className='bg-muted text-muted-foreground min-w-5 rounded-md px-1.5 py-0.5 text-[11px] tabular-nums'>
                    {formatNumber(notifications.items.length, locale)}
                  </span>
                </TabsTrigger>
                <TabsTrigger value='unread' className='flex-none gap-2 px-0'>
                  {t('Unread')}
                  <span className='bg-primary/10 text-primary min-w-5 rounded-md px-1.5 py-0.5 text-[11px] tabular-nums'>
                    {formatNumber(notifications.unreadCount, locale)}
                  </span>
                </TabsTrigger>
              </TabsList>
              <span className='text-muted-foreground hidden items-center gap-1.5 text-xs sm:flex'>
                <History className='size-3.5' />
                {t('Timeline')}
              </span>
            </div>
            <TabsContent value='all'>
              <NotificationTimeline
                notifications={notifications}
                items={notifications.items}
              />
            </TabsContent>
            <TabsContent value='unread'>
              <NotificationTimeline
                notifications={notifications}
                items={notifications.unreadItems}
                unreadOnly
              />
            </TabsContent>
          </Tabs>
        </div>
      </div>
    </Main>
  )
}
