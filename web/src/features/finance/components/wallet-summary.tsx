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

import { toIntlLocale } from '@/i18n/languages'

import { financeMoney } from '../lib'
import type { FinanceSummary } from '../types'

export function FinanceWalletSummary({
  summary,
  children,
}: {
  summary: FinanceSummary
  children?: ReactNode
}): React.JSX.Element {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)

  return (
    <section
      aria-label={t('Period-end balances')}
      className='bg-card flex flex-wrap items-center justify-between gap-4 rounded-xl border px-4 py-4 sm:px-5'
    >
      <dl className='grid min-w-0 flex-1 grid-cols-2 gap-3 sm:gap-8 lg:grid-cols-4'>
        <div className='min-w-0'>
          <dt className='text-muted-foreground text-sm font-medium'>
            {t('CNY balance at period end')}
          </dt>
          <dd className='mt-1 text-2xl font-semibold break-words tabular-nums'>
            {financeMoney(summary.cny_balance_cents ?? 0, locale)}
          </dd>
        </div>
        {(['USDT', 'USDC'] as const).map((asset) => (
          <div key={asset} className='min-w-0 border-l pl-3 sm:pl-8'>
            <dt className='text-muted-foreground text-sm font-medium'>
              {asset === 'USDT'
                ? t('USDT balance at period end')
                : t('{{asset}} balance at period end', { asset })}
            </dt>
            <dd className='mt-1 text-2xl font-semibold break-all tabular-nums'>
              {summary.crypto_balances?.[asset] ??
                (asset === 'USDT' ? summary.wallet?.balance : undefined) ??
                '0'}{' '}
              <span className='text-muted-foreground text-sm font-medium'>
                {asset}
              </span>
            </dd>
          </div>
        ))}
      </dl>
      {children}
    </section>
  )
}
