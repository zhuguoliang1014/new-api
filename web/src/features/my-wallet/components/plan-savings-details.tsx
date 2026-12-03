import { BadgeCheck, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  getSavingsPercent,
  type PlanGroupPrice,
  type PlanSavings,
} from '../lib/subscription-savings'

export function PlanSavingsDetails(props: {
  savings?: PlanSavings
  groupPrices: PlanGroupPrice[]
  planTitle: string
  comparisonGroup?: string
  showComparisonGroup?: boolean
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const title = t('Pricing details')
  const summary = props.savings
    ? t('Save about {{percent}}% vs wallet payment', {
        percent: getSavingsPercent(props.savings.savings),
      })
    : undefined

  function formatRatio(ratio: number | undefined) {
    if (ratio == null) {
      return <span aria-label={t('Unavailable')}>—</span>
    }
    const value =
      ratio > 0 && ratio < 0.01
        ? new Intl.NumberFormat(locale, { maximumSignificantDigits: 2 }).format(
            ratio
          )
        : formatNumber(ratio, locale)
    return `${value}x`
  }

  return (
    <Dialog
      title={title}
      description={props.planTitle}
      contentClassName='max-sm:w-[calc(100vw-1.5rem)] sm:max-w-md'
      trigger={
        <Button
          variant='ghost'
          aria-label={title}
          className={cn(
            'h-auto min-h-9 w-full justify-between gap-2 px-0 py-1 text-left text-xs font-semibold whitespace-normal hover:bg-transparent',
            summary &&
              'text-green-700 hover:text-green-800 dark:text-green-400 dark:hover:text-green-300'
          )}
        >
          <span className='flex min-w-0 items-start gap-1.5'>
            {summary && (
              <BadgeCheck
                className='mt-0.5 size-3.5 shrink-0'
                aria-hidden='true'
              />
            )}
            <span className='min-w-0 break-words'>
              {summary &&
                props.showComparisonGroup &&
                props.comparisonGroup && (
                  <span className='block'>{props.comparisonGroup}</span>
                )}
              {summary ?? title}
            </span>
          </span>
          <ChevronRight className='size-3.5 shrink-0' aria-hidden='true' />
        </Button>
      }
    >
      <div className='space-y-4'>
        {summary && (
          <div className='flex items-start gap-2 rounded-lg bg-green-50 p-3 text-sm font-semibold text-green-800 dark:bg-green-950/30 dark:text-green-300'>
            <BadgeCheck className='mt-0.5 size-4 shrink-0' aria-hidden='true' />
            <p className='min-w-0 break-words'>
              {props.comparisonGroup && props.groupPrices.length > 1 && (
                <span className='block'>{props.comparisonGroup}</span>
              )}
              {summary}
            </p>
          </div>
        )}
        <div className='overflow-hidden rounded-lg border'>
          <table className='w-full table-fixed text-xs sm:text-sm'>
            <thead className='bg-muted/50 text-muted-foreground'>
              <tr>
                <th
                  scope='col'
                  className='w-[46%] px-3 py-2.5 text-left font-medium'
                >
                  {t('Group')}
                </th>
                <th
                  scope='col'
                  className='w-[23%] px-2 py-2.5 text-right font-medium break-words'
                >
                  {t('Balance')}
                </th>
                <th
                  scope='col'
                  className='px-3 py-2.5 text-right font-medium break-words'
                >
                  {t('Subscription equivalent')}
                </th>
              </tr>
            </thead>
            <tbody className='divide-y border-t'>
              {props.groupPrices.map((price) => (
                <tr key={price.group}>
                  <th
                    scope='row'
                    className='px-3 py-3 text-left font-medium break-words'
                  >
                    {price.group}
                  </th>
                  <td className='px-2 py-3 text-right break-all tabular-nums'>
                    {formatRatio(price.walletRatio)}
                  </td>
                  <td className='px-3 py-3 text-right font-semibold break-all text-[#1762c2] tabular-nums dark:text-blue-300'>
                    {formatRatio(price.planRatio)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <div className='text-muted-foreground space-y-1 text-xs leading-relaxed'>
          <p>
            {t(
              'Rates use the current plan price and your group prices, including any special rates.'
            )}
          </p>
          <p>{t('Assumes quota is used before expiry or reset')}</p>
        </div>
      </div>
    </Dialog>
  )
}
