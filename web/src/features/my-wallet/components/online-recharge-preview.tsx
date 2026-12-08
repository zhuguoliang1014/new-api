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
import { ArrowRight, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { toIntlLocale } from '@/i18n/languages'
import { formatCnyCurrencyAmount } from '@/lib/currency'
import { formatNumber, formatQuota } from '@/lib/format'

interface OnlineRechargePreviewProps {
  currentBalance?: number
  balanceLoading?: boolean
  topupAmount: number
  paymentAmount: number
  calculating: boolean
  processing: boolean
  disabled: boolean
  onConfirm: () => void
}

export function OnlineRechargePreview(props: OnlineRechargePreviewProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const moneyOptions = {
    digitsLarge: 2,
    digitsSmall: 2,
    minimumFractionDigits: 2,
    abbreviate: false,
    locale,
  }
  const quoted = Number.isFinite(props.paymentAmount) && props.paymentAmount > 0
  const amountLabel = quoted
    ? formatCnyCurrencyAmount(props.paymentAmount, moneyOptions)
    : '—'
  const standardFee = quoted
    ? formatCnyCurrencyAmount(props.paymentAmount * 0.016, moneyOptions)
    : '—'
  const pending = props.calculating || props.processing

  return (
    <aside
      aria-label={t('Recharge preview')}
      className='bg-card min-w-0 overflow-hidden rounded-lg border lg:sticky lg:top-0'
    >
      <div className='flex items-center justify-between gap-3 border-b px-4 py-3'>
        <span className='text-muted-foreground text-xs'>
          {t('Recharge preview')}
        </span>
        <div className='min-w-0 text-right'>
          <p className='text-muted-foreground text-[11px]'>
            {t('Current Balance')}
          </p>
          {props.balanceLoading ? (
            <Skeleton className='mt-1 h-5 w-20' />
          ) : (
            <p className='mt-0.5 text-sm font-semibold break-all tabular-nums'>
              {props.currentBalance === undefined
                ? '—'
                : formatQuota(props.currentBalance)}
            </p>
          )}
        </div>
      </div>
      <div className='bg-muted/25 border-b p-4'>
        <p className='text-muted-foreground text-xs'>{t('Actual payment')}</p>
        {props.calculating ? (
          <Skeleton
            aria-label={t('Calculating...')}
            className='mt-3 h-9 w-32'
          />
        ) : (
          <p
            aria-live='polite'
            className='mt-2 text-3xl font-semibold tracking-tight break-all tabular-nums'
          >
            {amountLabel}
          </p>
        )}
      </div>
      <div className='flex flex-col gap-4 p-4'>
        <dl className='grid grid-cols-[1fr_auto] gap-x-3 gap-y-3 text-xs'>
          <dt className='text-muted-foreground'>{t('Payment Method')}</dt>
          <dd className='text-right font-medium'>{t('Alipay')}</dd>
          <dt className='text-muted-foreground'>{t('Balance credit')}</dt>
          <dd className='text-right font-medium tabular-nums'>
            {props.topupAmount > 0
              ? `$${formatNumber(props.topupAmount, locale)}`
              : '—'}
          </dd>
          <dt className='text-muted-foreground'>{t('Payment Amount')}</dt>
          <dd className='text-right tabular-nums'>
            {props.calculating ? '—' : amountLabel}
          </dd>
          <dt className='text-muted-foreground'>{t('Service fee (1.6%)')}</dt>
          <dd className='flex flex-wrap items-center justify-end gap-1.5 text-right tabular-nums'>
            {quoted && !props.calculating && (
              <del className='text-muted-foreground/70'>{standardFee}</del>
            )}
            <span className='font-medium'>
              {formatCnyCurrencyAmount(0, moneyOptions)}
            </span>
            <Badge
              variant='secondary'
              className='h-4 rounded-sm px-1 text-[10px]'
            >
              {t('Temporarily waived')}
            </Badge>
          </dd>
        </dl>
        <p className='text-muted-foreground text-[11px] leading-5'>
          {t(
            'The platform covers the 1.6% service fee. You pay no additional fee for now.'
          )}
        </p>
        <Button
          onClick={props.onConfirm}
          disabled={props.disabled || pending || !quoted}
          className='h-10 w-full gap-2 text-sm'
        >
          {pending ? (
            <Loader2 className='size-4 animate-spin' aria-hidden='true' />
          ) : (
            <ArrowRight className='size-4' aria-hidden='true' />
          )}
          {t('Confirm Payment')}
          {!props.calculating && quoted && (
            <span className='tabular-nums'>{amountLabel}</span>
          )}
        </Button>
      </div>
    </aside>
  )
}
