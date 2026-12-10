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
import {
  ArrowDownLeft,
  ArrowUpRight,
  ReceiptText,
  Wallet,
  ChartNoAxesCombined,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { financeCategories, financeMoney } from '../lib'
import type { FinanceCryptoCash, FinanceReport, FinanceSummary } from '../types'

function CashAmounts(props: {
  cny: string
  crypto: FinanceSummary['crypto_cash']
  metric: keyof FinanceCryptoCash
}): React.JSX.Element {
  return (
    <span className='flex min-w-0 flex-col gap-1 break-all whitespace-normal tabular-nums'>
      <span>{props.cny}</span>
      {(['USDT', 'USDC'] as const).map((asset) => {
        const amounts = props.crypto?.[asset]
        if (asset === 'USDC' && !amounts) return null
        return (
          <span key={asset}>
            {amounts?.[props.metric] ?? '0'} {asset}
          </span>
        )
      })}
    </span>
  )
}

export function FinanceOverview(props: {
  report: FinanceReport
  onMonth: (month: string) => void
  onExpenseCategory?: (category: string) => void
}): React.JSX.Element {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const money = (cents: number): string => financeMoney(cents, locale)
  const s = props.report.summary
  const categories = financeCategories(
    t,
    props.report.categories.length ? props.report.categories : undefined
  )
  const categoryAmounts = Object.entries(s.categories).sort(
    (a, b) => b[1] - a[1]
  )
  const categoryTotal = categoryAmounts.reduce(
    (total, [, amount]) => total + Math.max(0, amount),
    0
  )
  const historicalFees = s.historical_net && s.gross_income_cents === 0
  const stats = [
    {
      label: t('Cash surplus'),
      cents: s.balance_cents,
      metric: 'surplus' as const,
      icon: Wallet,
      hint: t('After expenses and refunds'),
      featured: true,
    },
    {
      label: t('Net cash income'),
      cents: s.net_income_cents,
      metric: 'net_income' as const,
      icon: ArrowDownLeft,
      hint: t('After payment fees'),
    },
    {
      label: t('Operating expenses'),
      cents: s.expense_cents,
      metric: 'expense' as const,
      icon: ArrowUpRight,
      hint: t('Actual supplier payments'),
    },
  ]

  return (
    <div className='flex min-w-0 flex-col gap-5'>
      {s.unresolved > 0 && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t(
              '{{count}} payments need currency or fee reconciliation and are excluded from totals.',
              { count: s.unresolved }
            )}
          </AlertDescription>
        </Alert>
      )}
      <div className='flex flex-wrap items-end justify-between gap-2'>
        <div>
          <h3 className='font-semibold'>{t('Cash overview')}</h3>
          <p className='text-muted-foreground mt-1 text-xs'>
            {t(
              'Amounts are shown in their original currencies; no conversion is applied.'
            )}
          </p>
        </div>
        <Badge variant='outline' className='rounded-md'>
          {t('{{count}} ledger entries', { count: s.count })}
        </Badge>
      </div>
      <div className='grid grid-cols-2 gap-3 lg:grid-cols-4'>
        {stats.map((stat) => (
          <section
            key={stat.label}
            aria-label={stat.label}
            className={cn(
              'relative flex min-w-0 flex-col overflow-hidden rounded-lg border p-3 sm:p-5',
              stat.featured ? 'border-primary/20 bg-primary/5' : 'bg-card'
            )}
          >
            {stat.featured && (
              <span
                aria-hidden
                className='bg-primary absolute inset-y-0 left-0 w-1'
              />
            )}
            <div className='flex items-center justify-between gap-2'>
              <p className='text-muted-foreground text-xs font-medium'>
                {stat.label}
              </p>
              <stat.icon
                aria-hidden
                className={cn(
                  'size-4 shrink-0',
                  stat.featured ? 'text-primary' : 'text-muted-foreground'
                )}
              />
            </div>
            <div
              className={cn(
                'my-4 text-xl leading-tight font-semibold tracking-tight tabular-nums sm:text-2xl',
                stat.featured && 'text-primary'
              )}
            >
              <CashAmounts
                cny={money(stat.cents)}
                crypto={s.crypto_cash}
                metric={stat.metric}
              />
            </div>
            <p className='text-muted-foreground mt-auto text-xs leading-relaxed'>
              {stat.hint}
            </p>
          </section>
        ))}
        <section
          aria-label={t('Payment fees')}
          className='bg-card flex min-w-0 flex-col rounded-lg border p-3 sm:p-5'
        >
          <div className='flex items-center justify-between gap-2'>
            <p className='text-muted-foreground text-xs font-medium'>
              {t('Payment fees')}
            </p>
            <ReceiptText
              className='text-muted-foreground size-4 shrink-0'
              aria-hidden
            />
          </div>
          <p
            className={cn(
              'my-4 font-semibold break-all tabular-nums',
              historicalFees
                ? 'text-sm'
                : 'text-xl leading-tight tracking-tight sm:text-2xl'
            )}
          >
            {historicalFees
              ? t('Included in historical net income')
              : money(s.fee_cents)}
          </p>
          <div className='mt-auto flex flex-col items-start gap-2'>
            {!!s.estimated_fees && (
              <Badge variant='warning' className='rounded-md'>
                {t('Estimated')}
              </Badge>
            )}
            <p className='text-muted-foreground text-xs leading-relaxed'>
              {s.estimated_fees
                ? t('Estimated; reconcile against payment statements')
                : t('Recorded fees')}
            </p>
          </div>
        </section>
      </div>

      <div className='grid min-w-0 gap-4 lg:grid-cols-2'>
        <section
          aria-label={t('Cash calculation')}
          className='bg-card min-w-0 rounded-lg border'
        >
          <div className='flex items-center justify-between gap-3 border-b px-4 py-4 sm:px-5'>
            <h3 className='text-sm font-semibold'>{t('Cash calculation')}</h3>
            <span className='text-muted-foreground text-xs'>
              {t('Income, refunds and expenses')}
            </span>
          </div>
          <dl className='divide-border/60 divide-y px-4 sm:px-5'>
            {[
              {
                label: t('Net cash income'),
                sign: '+',
                value: (
                  <CashAmounts
                    cny={money(s.net_income_cents)}
                    crypto={s.crypto_cash}
                    metric='net_income'
                  />
                ),
              },
              {
                label: t('Customer refund'),
                sign: '−',
                value: money(s.customer_refund_cents),
              },
              {
                label: t('Operating expenses'),
                sign: '−',
                value: (
                  <CashAmounts
                    cny={money(s.expense_cents)}
                    crypto={s.crypto_cash}
                    metric='expense'
                  />
                ),
              },
              {
                label: t('Supplier refund'),
                sign: '+',
                value: money(s.supplier_refund_cents),
              },
              {
                label: t('Payment fee refund'),
                sign: '+',
                value: money(s.fee_refund_cents),
              },
            ].map(({ label, sign, value }) => (
              <div
                key={label}
                className='grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] items-start gap-3 py-3 text-sm'
              >
                <dt className='text-muted-foreground flex min-w-0 items-start gap-2'>
                  <span
                    aria-hidden
                    className='bg-muted text-muted-foreground inline-flex size-5 shrink-0 items-center justify-center rounded-sm text-xs'
                  >
                    {sign}
                  </span>
                  <span>{label}</span>
                </dt>
                <dd className='min-w-0 text-right font-medium break-all tabular-nums'>
                  {value}
                </dd>
              </div>
            ))}
          </dl>
          <dl className='bg-muted/30 grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] items-start gap-3 rounded-b-lg border-t px-4 py-4 text-sm sm:px-5'>
            <dt className='font-semibold'>{t('Cash surplus')}</dt>
            <dd className='min-w-0 text-right font-semibold tabular-nums'>
              <CashAmounts
                cny={money(s.balance_cents)}
                crypto={s.crypto_cash}
                metric='surplus'
              />
            </dd>
          </dl>
        </section>

        <section
          aria-label={t('Expense categories')}
          className='bg-card flex min-w-0 flex-col rounded-lg border'
        >
          <div className='flex items-center justify-between gap-3 border-b px-4 py-4 sm:px-5'>
            <h3 className='text-sm font-semibold'>{t('Expense categories')}</h3>
            <Badge variant='outline' className='rounded-md'>
              CNY
            </Badge>
          </div>
          <div className='flex flex-1 flex-col gap-5 p-4 sm:p-5'>
            <div className='flex flex-wrap items-baseline justify-between gap-2'>
              <p className='text-muted-foreground text-xs'>
                {t('CNY expenses only')}
              </p>
              <p className='text-xl font-semibold break-all tabular-nums'>
                {money(categoryTotal)}
              </p>
            </div>
            {categoryAmounts.map(([category, amount], index) => {
              const label =
                categories.find((item) => item.value === category)?.label ??
                category
              const share =
                categoryTotal > 0
                  ? (Math.max(0, amount) / categoryTotal) * 100
                  : 0
              return (
                <div key={category} className='flex min-w-0 flex-col gap-2'>
                  <div className='flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 text-sm'>
                    {props.onExpenseCategory ? (
                      <Button
                        variant='link'
                        className='h-auto min-w-0 justify-start p-0 text-left text-sm whitespace-normal'
                        onClick={() => props.onExpenseCategory?.(category)}
                      >
                        {label}
                      </Button>
                    ) : (
                      <p className='min-w-0 break-words'>{label}</p>
                    )}
                    <p className='font-medium tabular-nums'>
                      {money(amount)}{' '}
                      <span className='text-muted-foreground ml-2 text-xs'>
                        {formatNumber(share, locale)}%
                      </span>
                    </p>
                  </div>
                  <Progress
                    aria-label={label}
                    value={share}
                    className={cn(
                      '[&_[data-slot=progress-track]]:h-1.5 [&_[data-slot=progress-track]]:rounded-sm',
                      index > 0 &&
                        '[&_[data-slot=progress-indicator]]:opacity-55'
                    )}
                  />
                </div>
              )
            })}
            {!categoryAmounts.length && (
              <div className='text-muted-foreground flex flex-1 flex-col items-center justify-center gap-3 py-8 text-center text-sm'>
                <ChartNoAxesCombined
                  className='size-7 opacity-50'
                  aria-hidden
                />
                {t('No expenses recorded in this period')}
              </div>
            )}
            <p className='text-muted-foreground mt-auto border-t pt-3 text-xs leading-relaxed'>
              {t('Crypto expenses are listed separately in the crypto wallet.')}
            </p>
          </div>
        </section>
      </div>

      <section
        aria-label={t('Monthly cash report')}
        className='bg-card min-w-0 overflow-hidden rounded-lg border'
      >
        <div className='flex flex-wrap items-center justify-between gap-2 px-4 py-4 sm:px-5'>
          <h3 className='text-sm font-semibold'>{t('Monthly cash report')}</h3>
          <p className='text-muted-foreground text-xs'>
            {t('Select a month to view its records')}
          </p>
        </div>
        <StaticDataTable
          className='rounded-none border-x-0 border-b-0'
          tableProps={{ 'aria-label': t('Monthly cash report') }}
          data={props.report.months}
          getRowKey={(row) => row.month}
          emptyContent={t('No data')}
          columns={[
            {
              id: 'month',
              header: t('Accounting month'),
              cell: (row) => (
                <Button
                  variant='link'
                  size='sm'
                  onClick={() => props.onMonth(row.month)}
                >
                  {row.month}
                </Button>
              ),
            },
            {
              id: 'income',
              header: t('Net cash income'),
              className: 'text-right',
              cellClassName: 'text-right',
              cell: (row) => (
                <CashAmounts
                  cny={money(row.net_income_cents)}
                  crypto={row.crypto_cash}
                  metric='net_income'
                />
              ),
            },
            {
              id: 'fees',
              header: t('Payment fees'),
              className: 'text-right',
              cellClassName: 'text-right',
              cell: (row) =>
                row.historical_net
                  ? t('Included in historical net income')
                  : money(row.fee_cents),
            },
            {
              id: 'expenses',
              header: t('Operating expenses'),
              className: 'text-right',
              cellClassName: 'text-right',
              cell: (row) => (
                <CashAmounts
                  cny={money(row.expense_cents)}
                  crypto={row.crypto_cash}
                  metric='expense'
                />
              ),
            },
            {
              id: 'surplus',
              header: t('Cash surplus'),
              className: 'text-right',
              cellClassName: 'text-right font-semibold',
              cell: (row) => (
                <CashAmounts
                  cny={money(row.balance_cents)}
                  crypto={row.crypto_cash}
                  metric='surplus'
                />
              ),
            },
          ]}
        />
      </section>
      <p className='text-muted-foreground text-xs leading-relaxed'>
        {t(
          'Cash accounting by currency in Beijing time. Upstream credit is an expense when paid.'
        )}
      </p>
    </div>
  )
}
