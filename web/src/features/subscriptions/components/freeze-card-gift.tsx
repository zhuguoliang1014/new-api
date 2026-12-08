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
import { Gift, Snowflake } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

export function FreezeCardGift(props: { count?: number }) {
  const { t, i18n } = useTranslation()
  const count = props.count ?? 0
  if (!Number.isFinite(count) || count <= 0) return null
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return (
    <section
      aria-label={t('Bonus freeze cards')}
      className='border-primary/20 bg-primary/5 grid min-w-0 grid-cols-[minmax(0,1fr)_auto] rounded-md border'
    >
      <div className='flex min-w-0 items-center gap-3 px-3 py-3'>
        <div
          aria-hidden='true'
          className='border-primary/25 bg-background text-primary relative flex h-10 w-14 shrink-0 items-center justify-center rounded-sm border'
        >
          <span className='bg-primary/5 border-primary/25 absolute top-1/2 -left-px h-3 w-1.5 -translate-y-1/2 rounded-r-full border-y border-r' />
          <Snowflake className='size-5' />
          <span className='bg-primary/5 border-primary/25 absolute top-1/2 -right-px h-3 w-1.5 -translate-y-1/2 rounded-l-full border-y border-l' />
        </div>
        <div className='flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1.5'>
          <span className='text-sm font-medium'>{t('Freeze cards')}</span>
          <Badge
            variant='outline'
            className='border-primary/20 bg-background text-primary h-5 gap-1 rounded-sm px-1.5 text-[10px]'
          >
            <Gift className='size-3' aria-hidden='true' />
            {t('Complimentary')}
          </Badge>
        </div>
      </div>
      <div className='border-primary/25 flex items-center border-l border-dashed px-3 sm:px-4'>
        <span className='text-primary text-lg font-semibold whitespace-nowrap tabular-nums'>
          {t('{{count}} cards', { count: formatNumber(count, locale) })}
        </span>
      </div>
    </section>
  )
}
