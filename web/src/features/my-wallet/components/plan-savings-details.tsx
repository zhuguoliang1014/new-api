import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import {
  getBestPlanSavings,
  getSavingsPercent,
  type PlanGroupPrice,
} from '../lib/subscription-savings'

export function PlanSavingsDetails(props: {
  groupPrices: PlanGroupPrice[]
  selectableGroups?: Record<string, unknown>
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { selectableGroups } = props
  const noSelectableGroup =
    selectableGroups &&
    !props.groupPrices.some(({ group }) =>
      Object.hasOwn(selectableGroups, group)
    )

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
    <div className='flex min-w-0 flex-col gap-2'>
      <table
        aria-label={t('Pricing details')}
        className='w-full table-fixed text-xs'
      >
        <thead className='text-muted-foreground'>
          <tr>
            <th scope='col' className='w-[52%] pb-2 text-left font-medium'>
              {t('Applicable groups')}
            </th>
            <th
              scope='col'
              className='w-[23%] pb-2 pl-2 text-right font-medium wrap-anywhere'
            >
              {t('Wallet rate')}
            </th>
            <th
              scope='col'
              className='pb-2 pl-2 text-right font-medium wrap-anywhere'
            >
              {t('Plan equivalent rate')}
            </th>
          </tr>
        </thead>
        <tbody className='divide-border/60 divide-y'>
          {props.groupPrices.map((price) => {
            const savings = getBestPlanSavings([price])
            const unavailable =
              selectableGroups && !Object.hasOwn(selectableGroups, price.group)

            return (
              <tr key={price.group}>
                <th
                  scope='row'
                  className='py-2.5 text-left align-top font-medium'
                >
                  <Badge
                    variant={unavailable ? 'warning' : 'outline'}
                    className='h-auto max-w-full justify-start rounded-[4px] px-1.5 py-0.5 wrap-anywhere whitespace-normal'
                  >
                    {price.group}
                  </Badge>
                  {unavailable && (
                    <span className='text-warning mt-1 block text-[11px] font-normal'>
                      {t('Unavailable in key settings')}
                    </span>
                  )}
                </th>
                <td className='py-3 pl-2 text-right align-top wrap-anywhere tabular-nums'>
                  {formatRatio(price.walletRatio)}
                </td>
                <td className='py-3 pl-2 text-right align-top wrap-anywhere tabular-nums'>
                  <span className='text-primary font-semibold'>
                    {formatRatio(price.planRatio)}
                  </span>
                  {savings && (
                    <span className='text-success mt-0.5 block text-[11px]'>
                      {t('Save ≈{{percent}}%', {
                        percent: getSavingsPercent(savings.savings),
                      })}
                    </span>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
      {noSelectableGroup && (
        <p className='text-warning text-xs'>
          {t(
            'None of these groups appear in your API key settings. Check access before paying.'
          )}
        </p>
      )}
      <p className='text-muted-foreground text-[11px] leading-relaxed'>
        {t('Assumes quota is used before expiry or reset')}
      </p>
    </div>
  )
}
