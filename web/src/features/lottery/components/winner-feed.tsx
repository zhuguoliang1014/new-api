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
import { History, Trophy } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { toIntlLocale } from '@/i18n/languages'

import type { LotteryDrawRecord, MaskedWinnerFeedItem } from '../types'

interface WinnerFeedProps {
  myRecords: LotteryDrawRecord[]
  recentWinners: MaskedWinnerFeedItem[]
}

export function WinnerFeed(props: WinnerFeedProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)

  return (
    <div className='grid gap-4 lg:grid-cols-2'>
      <Card>
        <CardHeader>
          <CardTitle className='flex items-center gap-2 text-base'>
            <History className='text-primary size-4' aria-hidden='true' />
            {t('My Draw History')}
          </CardTitle>
        </CardHeader>
        <CardContent>
          {props.myRecords.length === 0 ? (
            <EmptyState
              title={t('No draw records yet')}
              description={t('Your lottery attempts will appear here.')}
            />
          ) : (
            <div className='space-y-2'>
              {props.myRecords.map((rec) => (
                <div
                  key={rec.id}
                  className='hover:bg-muted/40 flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm transition-colors'
                >
                  <div className='min-w-0'>
                    <div className='truncate font-medium'>
                      {rec.won ? rec.prize_name : t('No prize')}
                    </div>
                    <div className='text-muted-foreground text-xs tabular-nums'>
                      {new Date(rec.created_at * 1000).toLocaleString(locale)}
                    </div>
                  </div>
                  <Badge variant={rec.won ? 'default' : 'secondary'}>
                    {rec.won ? t('Won') : t('Try again')}
                  </Badge>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className='flex items-center gap-2 text-base'>
            <Trophy className='size-4 text-amber-500' aria-hidden='true' />
            {t('Recent Winners')}
          </CardTitle>
        </CardHeader>
        <CardContent>
          {props.recentWinners.length === 0 ? (
            <EmptyState
              title={t('No winners yet')}
              description={t('Be the first winner today.')}
            />
          ) : (
            <div className='space-y-2'>
              {props.recentWinners.map((item) => (
                <div
                  key={`${item.masked_username}-${item.prize_name}-${item.created_at}`}
                  className='hover:bg-muted/40 flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm transition-colors'
                >
                  <span className='truncate font-medium'>
                    {item.masked_username}
                  </span>
                  <div className='flex shrink-0 items-center gap-2'>
                    {item.created_at > 0 ? (
                      <span className='text-muted-foreground text-xs tabular-nums'>
                        {new Date(item.created_at * 1000).toLocaleTimeString(
                          locale,
                          { hour: '2-digit', minute: '2-digit' }
                        )}
                      </span>
                    ) : null}
                    <Badge
                      variant={
                        item.prize_category === 'DYNAMIC'
                          ? 'default'
                          : 'outline'
                      }
                    >
                      {item.prize_name}
                    </Badge>
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
