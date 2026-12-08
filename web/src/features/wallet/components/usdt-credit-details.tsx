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
import { Clock3, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'
import { formatCurrencyFromUSD } from '@/lib/currency'

export function USDTCreditDetails(props: {
  asset?: string
  precision?: number
  rate: number | null
  min?: number
  max?: number
  estimate: number | null
  updatedAt: number
  locked: boolean
  preview: boolean
  cnyRate?: string
  cnyPerCredit?: string
  source?: string
  quoteError?: boolean
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return (
    <aside
      aria-label={t('Credit details')}
      className='bg-card flex min-w-0 flex-col overflow-hidden rounded-lg border lg:sticky lg:top-0'
    >
      <header className='border-b p-4 sm:p-5'>
        <h2 className='text-sm font-semibold'>{t('Credit details')}</h2>
        <p className='text-muted-foreground mt-1.5 text-xs leading-5'>
          {t('Check the network, amount and credit rules before transferring.')}
        </p>
      </header>
      <dl className='divide-y px-4 sm:px-5'>
        <div className='py-4'>
          <dt className='text-muted-foreground text-xs'>{t('Credit rate')}</dt>
          <dd className='mt-2 flex flex-wrap items-baseline gap-x-1.5 gap-y-1 tabular-nums'>
            <span className='text-xl font-semibold'>
              1 <span className='text-sm'>{props.asset ?? 'USDT'}</span>
            </span>
            <span className='text-muted-foreground text-xs'>=</span>
            <span className='text-xl font-semibold'>
              {props.rate !== null
                ? props.rate.toLocaleString(locale, {
                    maximumFractionDigits: 6,
                  })
                : '—'}
            </span>
            <span className='text-muted-foreground text-xs'>
              {t('wallet credit')}
            </span>
          </dd>
          {props.cnyRate && !props.locked && (
            <p className='text-muted-foreground mt-2 text-[11px] leading-5'>
              {props.asset ?? 'USDT'}/CNY · {props.cnyRate}
            </p>
          )}
          {props.cnyPerCredit && !props.locked && (
            <p className='text-muted-foreground mt-1 text-[11px] leading-5'>
              {t('CNY per wallet credit')}: ¥{props.cnyPerCredit}
            </p>
          )}
          <p className='text-muted-foreground mt-2 text-[11px] leading-5'>
            {props.locked
              ? t('This order uses its locked rate until it expires.')
              : t(
                  'New orders use the latest server quote. Existing orders keep their locked credit.'
                )}
          </p>
        </div>
        <div className='py-4'>
          <dt className='text-muted-foreground text-xs'>
            {t('Minimum deposit')}
          </dt>
          <dd className='mt-2 text-xl font-semibold tabular-nums'>
            {props.min === undefined
              ? '—'
              : props.min.toLocaleString(locale, {
                  maximumFractionDigits: props.precision ?? 3,
                })}{' '}
            <span className='text-xs font-normal'>{props.asset ?? 'USDT'}</span>
          </dd>
        </div>
        <div className='py-4'>
          <dt className='text-muted-foreground text-xs'>
            {t('Maximum per order')}
          </dt>
          <dd className='mt-2 text-xl font-semibold tabular-nums'>
            {props.max === undefined
              ? '—'
              : props.max.toLocaleString(locale, {
                  maximumFractionDigits: props.precision ?? 3,
                })}{' '}
            <span className='text-xs font-normal'>{props.asset ?? 'USDT'}</span>
          </dd>
        </div>
        <div className='py-4'>
          <dt className='text-muted-foreground text-xs'>
            {t('Balance credit')}
          </dt>
          <dd
            aria-live='polite'
            className='mt-2 text-xl font-semibold tabular-nums'
          >
            {props.estimate !== null
              ? formatCurrencyFromUSD(props.estimate, {
                  digitsLarge: 6,
                  digitsSmall: 6,
                  minimumNonZero: 0.000001,
                  locale,
                })
              : '—'}
          </dd>
        </div>
      </dl>
      <div className='flex flex-col gap-3 px-4 pb-4 sm:px-5 sm:pb-5'>
        {props.quoteError && (
          <p role='status' className='text-destructive text-xs'>
            {t('Could not load exchange rate')}
          </p>
        )}
        <p className='text-muted-foreground flex items-start gap-1.5 text-[11px] leading-5'>
          <Clock3 className='mt-0.5 size-3.5 shrink-0' aria-hidden='true' />
          <span>
            {props.locked
              ? t('Credit rate')
              : props.source ||
                (props.preview ? t('Simulated quote') : t('Server quote'))}
            {!props.locked &&
              props.updatedAt > 0 &&
              ` · ${new Date(props.updatedAt).toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit', second: '2-digit' })}`}
          </span>
        </p>
        <div className='bg-primary/5 flex items-start gap-2 rounded-md p-3'>
          <ShieldCheck
            className='text-primary mt-0.5 size-4 shrink-0'
            aria-hidden='true'
          />
          <div className='min-w-0'>
            <p className='text-xs font-medium'>
              {t('Credited after chain confirmation')}
            </p>
            <p className='text-muted-foreground mt-1 text-[11px] leading-5'>
              {t(
                'Send one exact payment to the address for this order. Your balance updates after chain confirmation.'
              )}
            </p>
          </div>
        </div>
      </div>
    </aside>
  )
}
