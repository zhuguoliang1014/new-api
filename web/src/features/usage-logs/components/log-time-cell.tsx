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
import type { LogOtherData } from '../types'

export function LogTimeCell(props: {
  timestamp: number
  type: number
  other?: LogOtherData | null
}) {
  const { t } = useTranslation()
  const time = dayjs.unix(props.timestamp)
  const config = getLogTypeConfig(props.type, props.other)
  return (
    <div className='flex min-w-0 items-center gap-2.5 whitespace-nowrap'>
      <div className='flex flex-col gap-0.5'>
        <time
          dateTime={time.toISOString()}
          title={`${formatTimestampToDate(props.timestamp)} ${time.format('Z')}`}
          className='text-foreground leading-5 font-medium! tabular-nums'
        >
          {time.format('HH:mm:ss')}
        </time>
        <span className='text-muted-foreground text-[11px]! leading-4 font-normal! tabular-nums'>
          {time.format('YYYY-MM-DD')}
        </span>
      </div>
      <span
        className={cn(
          'text-[11px]! font-normal! leading-4',
          textColorMap[config.color === 'default' ? 'neutral' : config.color]
        )}
      >
        {t(config.label)}
      </span>
    </div>
  )
}
