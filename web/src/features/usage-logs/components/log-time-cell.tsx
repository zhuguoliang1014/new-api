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
import { useTranslation } from 'react-i18next'

import { textColorMap } from '@/components/status-badge'
import dayjs from '@/lib/dayjs'
import { formatTimestampToDate } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getLogTypeConfig } from '../lib/utils'

export function LogTimeCell(props: {
  timestamp: number
  type: number
  description?: string
}) {
  const { t } = useTranslation()
  const time = dayjs.unix(props.timestamp)
  const config = getLogTypeConfig(props.type)
  return (
    <div className='flex min-w-0 flex-col gap-1 whitespace-nowrap'>
      <time
        dateTime={time.toISOString()}
        title={`${formatTimestampToDate(props.timestamp)} ${time.format('Z')}`}
        className='text-foreground font-medium! tabular-nums'
      >
        {time.format('HH:mm:ss')}
      </time>
      <div className='text-muted-foreground flex items-center gap-1.5 text-[11px]! leading-4'>
        <span className='text-[11px]! font-normal! tabular-nums'>
          {time.format('YYYY-MM-DD')}
        </span>
        <span
          aria-hidden='true'
          className='text-muted-foreground/50 text-[11px]!'
        >
          ·
        </span>
        <span
          className={cn(
            'text-[11px]! font-normal!',
            textColorMap[config.color === 'default' ? 'neutral' : config.color]
          )}
        >
          {t(config.label)}
        </span>
      </div>
      {props.description && (
        <span
          data-table-text='secondary'
          className='text-muted-foreground max-w-32 truncate'
          title={props.description}
        >
          {props.description}
        </span>
      )}
    </div>
  )
}
