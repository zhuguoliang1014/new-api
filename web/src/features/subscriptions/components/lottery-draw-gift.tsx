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
import { Gift, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

export function LotteryDrawGift(props: { count?: number }) {
  const { t, i18n } = useTranslation()
  const count = props.count ?? 0
  if (!Number.isFinite(count) || count <= 0) return null
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return (
    <section
      aria-label={t('Bonus lottery draws')}
      className='grid min-w-0 grid-cols-[minmax(0,1fr)_auto] rounded-md border border-amber-500/25 bg-amber-500/5'
    >
      <div className='flex min-w-0 items-center gap-3 px-3 py-3'>
        <div
          aria-hidden='true'
          className='bg-background relative flex h-10 w-14 shrink-0 items-center justify-center rounded-sm border border-amber-500/30 text-amber-600 dark:text-amber-400'
        >
          <span className='absolute top-1/2 -left-px h-3 w-1.5 -translate-y-1/2 rounded-r-full border-y border-r border-amber-500/30 bg-amber-500/5' />
          <Sparkles className='size-5' />
          <span className='absolute top-1/2 -right-px h-3 w-1.5 -translate-y-1/2 rounded-l-full border-y border-l border-amber-500/30 bg-amber-500/5' />
        </div>
        <div className='flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1.5'>
          <span className='text-sm font-medium'>
            {t('Bonus lottery draws')}
          </span>
          <Badge
            variant='outline'
            className='bg-background h-5 gap-1 rounded-sm border-amber-500/25 px-1.5 text-[10px] text-amber-600 dark:text-amber-400'
          >
            <Gift className='size-3' aria-hidden='true' />
            {t('Complimentary')}
          </Badge>
        </div>
      </div>
      <div className='flex items-center border-l border-dashed border-amber-500/30 px-3 sm:px-4'>
        <span className='text-lg font-semibold whitespace-nowrap text-amber-600 tabular-nums dark:text-amber-400'>
          {t('{{count}} draws', { count: formatNumber(count, locale) })}
        </span>
      </div>
    </section>
  )
}
