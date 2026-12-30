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
import { Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Skeleton } from '@/components/ui/skeleton'
import {
  AlipayServiceFee,
  CheckoutConfirmButton,
} from '@/features/wallet/components/payment-checkout-controls'
import {
  USDTCreditDetails,
  BalanceCreditDetails,
} from '@/features/wallet/components/usdt-credit-details'
import { useChainCheckoutQuote } from '@/features/wallet/hooks/use-chain-checkout-quote'
import type {
  RechargeCredit,
  USDTCheckoutNetwork,
} from '@/features/wallet/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatCnyCurrencyAmount } from '@/lib/currency'
import { formatNumber, formatQuota } from '@/lib/format'
import { getServerErrorMessage } from '@/lib/server-error-message'

interface OnlineRechargePreviewProps {
  currentBalance?: number
  balanceLoading?: boolean
  topupAmount: number
  paymentAmount: number
  fiatQuote?: RechargeCredit
  calculating: boolean
  processing: boolean
  disabled: boolean
  onConfirm: () => void
  paymentMethodLabel?: string
  chainPayment?: boolean
  formId?: string
  network?: USDTCheckoutNetwork
  lotteryDraws?: number
}

export function OnlineRechargePreview(props: OnlineRechargePreviewProps) {
  if (props.chainPayment) return <ChainRechargePreview {...props} />
  return <RechargePreviewContent {...props} />
}

function ChainRechargePreview(props: OnlineRechargePreviewProps) {
  const quote = useChainCheckoutQuote(
    { network: props.network ?? 'bep20', amountCNY: props.topupAmount },
    !props.disabled && props.topupAmount > 0
  )
  return (
    <RechargePreviewContent
      {...props}
      credit={quote.isError ? undefined : quote.data}
      quoteError={
        quote.isError ? getServerErrorMessage(quote.error) : undefined
      }
      calculating={quote.isFetching || (!props.disabled && quote.isPending)}
      disabled={
        props.disabled || !quote.data || quote.isError || quote.isFetching
      }
    />
  )
}

function RechargePreviewContent(
  props: OnlineRechargePreviewProps & {
    credit?: { credit_usd: string; bonus_usd: string; amount_cny: string }
    quoteError?: string
  }
) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const moneyOptions = {
    digitsLarge: 2,
    digitsSmall: 2,
    minimumFractionDigits: 2,
    abbreviate: false,
    locale,
  }
  const payment = props.chainPayment
    ? Number(props.credit?.amount_cny)
    : props.paymentAmount
  const quoted = Number.isFinite(payment) && payment > 0
  const amountLabel = quoted
    ? formatCnyCurrencyAmount(payment, moneyOptions)
    : '—'
  const showFiatBonus =
    !props.chainPayment && !props.calculating && !!props.fiatQuote?.bonus_usd
  const pending = (!props.chainPayment && props.calculating) || props.processing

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
        <p className='text-muted-foreground text-xs'>
          {props.chainPayment ? t('Payment Amount') : t('Actual payment')}
        </p>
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
          <dd className='text-right font-medium'>
            {props.paymentMethodLabel ?? t('Alipay')}
          </dd>
          {props.chainPayment && <USDTCreditDetails credit={props.credit} />}
          {showFiatBonus && <BalanceCreditDetails credit={props.fiatQuote} />}
          {!props.chainPayment && !showFiatBonus && (
            <>
              <dt className='text-muted-foreground'>{t('Balance credit')}</dt>
              <dd className='text-right font-medium tabular-nums'>
                {!props.calculating && props.topupAmount > 0
                  ? `$${formatNumber(props.topupAmount, locale)}`
                  : '—'}
              </dd>
            </>
          )}
          {!props.chainPayment && (
            <>
              <dt className='text-muted-foreground'>{t('Payment Amount')}</dt>
              <dd className='text-right tabular-nums'>
                {props.calculating ? '—' : amountLabel}
              </dd>
            </>
          )}
          {props.lotteryDraws && props.lotteryDraws > 0 ? (
            <>
              <dt className='inline-flex items-center gap-1 text-amber-600 dark:text-amber-400'>
                <Sparkles className='size-3.5' aria-hidden='true' />
                {t('Bonus lottery draws')}
              </dt>
              <dd className='text-right font-medium text-amber-600 tabular-nums dark:text-amber-400'>
                +
                {t('{{count}} draws', {
                  count: formatNumber(props.lotteryDraws, locale),
                })}
              </dd>
            </>
          ) : null}
        </dl>
        {props.quoteError && (
          <p role='alert' className='text-destructive text-xs'>
            {props.quoteError}
          </p>
        )}
        {!props.chainPayment && (
          <AlipayServiceFee
            amount={props.paymentAmount}
            calculating={props.calculating}
          />
        )}
        <CheckoutConfirmButton
          formId={props.formId}
          onClick={props.onConfirm}
          loading={pending}
          disabled={props.disabled || !quoted}
          amountLabel={!props.calculating && quoted ? amountLabel : undefined}
        />
      </div>
    </aside>
  )
}
