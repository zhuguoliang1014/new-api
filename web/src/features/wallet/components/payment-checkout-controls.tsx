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
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { toIntlLocale } from '@/i18n/languages'
import { formatCnyCurrencyAmount } from '@/lib/currency'
import { cn } from '@/lib/utils'

import { getPaymentIcon } from '../lib'

export type CheckoutPaymentMethod = 'alipay' | 'chain'

export function CheckoutPaymentMethods(props: {
  value: CheckoutPaymentMethod
  onChange?: (method: CheckoutPaymentMethod) => void
  alipayEnabled: boolean
  chainEnabled: boolean
  bonusPercent?: number
  disabled?: boolean
  alipayLabel?: string
}) {
  const { t } = useTranslation()
  const id = useId()
  return (
    <div className='flex flex-col gap-2.5' data-slot='checkout-payment-methods'>
      <span className='text-xs font-medium'>{t('Payment Method')}</span>
      <RadioGroup
        aria-label={t('Payment Method')}
        value={props.value}
        disabled={props.disabled}
        onValueChange={(value) =>
          props.onChange?.(value as CheckoutPaymentMethod)
        }
        className='grid grid-cols-1 gap-2'
      >
        {(['alipay', 'chain'] as const)
          .filter((method) =>
            method === 'alipay' ? props.alipayEnabled : props.chainEnabled
          )
          .map((method) => (
            <Label
              key={method}
              htmlFor={`${id}-${method}`}
              className={cn(
                'flex min-h-16 cursor-pointer items-center gap-3 rounded-md border px-3 py-2.5',
                props.value === method && 'border-primary/30 bg-primary/5',
                props.disabled && 'cursor-not-allowed opacity-60'
              )}
            >
              <span className='flex size-7 shrink-0 items-center justify-center'>
                {method === 'alipay' ? (
                  getPaymentIcon('alipay', 'size-6')
                ) : (
                  <span className='text-xl font-semibold' aria-hidden='true'>
                    ₮
                  </span>
                )}
              </span>
              <span className='min-w-0 flex-1'>
                <span className='block text-sm font-medium'>
                  {method === 'alipay'
                    ? props.alipayLabel || t('Alipay')
                    : t('U payment')}
                </span>
                <span className='text-muted-foreground mt-1 block text-[11px] font-normal'>
                  {method === 'alipay'
                    ? `${t('Service fee (1.6%)')} · ${t('Temporarily waived')}`
                    : 'USDT'}
                </span>
              </span>
              {method === 'chain' && !!props.bonusPercent && (
                <Badge variant='secondary' className='text-success'>
                  {t('{{percent}}% bonus', { percent: props.bonusPercent })}
                </Badge>
              )}
              <RadioGroupItem
                value={method}
                id={`${id}-${method}`}
                aria-label={method === 'alipay' ? t('Alipay') : t('U payment')}
              />
            </Label>
          ))}
      </RadioGroup>
    </div>
  )
}

export function AlipayServiceFee(props: {
  amount: number
  calculating?: boolean
}) {
  const { t, i18n } = useTranslation()
  const options = {
    digitsLarge: 2,
    digitsSmall: 2,
    minimumFractionDigits: 2,
    abbreviate: false,
    locale: toIntlLocale(i18n.resolvedLanguage || i18n.language),
  }
  const amountValid = Number.isFinite(props.amount) && props.amount > 0
  return (
    <div className='space-y-2' data-slot='alipay-service-fee'>
      <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
        <span className='text-muted-foreground'>{t('Service fee (1.6%)')}</span>
        <span className='flex items-center gap-1.5 tabular-nums'>
          {amountValid && !props.calculating && (
            <del className='text-muted-foreground/70'>
              {formatCnyCurrencyAmount(props.amount * 0.016, options)}
            </del>
          )}
          <span className='font-medium'>
            {formatCnyCurrencyAmount(0, options)}
          </span>
          <Badge
            variant='secondary'
            className='h-4 rounded-sm px-1 text-[10px]'
          >
            {t('Temporarily waived')}
          </Badge>
        </span>
      </div>
      <p className='text-muted-foreground text-[11px] leading-5'>
        {t(
          'The platform covers the 1.6% service fee. You pay no additional fee for now.'
        )}
      </p>
    </div>
  )
}

export function CheckoutConfirmButton(props: {
  formId?: string
  onClick: () => void
  disabled?: boolean
  loading?: boolean
  amountLabel?: string
}) {
  const { t } = useTranslation()
  return (
    <Button
      type={props.formId ? 'submit' : 'button'}
      form={props.formId}
      className='h-10 w-full gap-2 text-sm'
      onClick={props.formId ? undefined : props.onClick}
      disabled={props.disabled || props.loading}
    >
      {props.loading ? (
        <Loader2 className='size-4 animate-spin' aria-hidden='true' />
      ) : (
        <ArrowRight className='size-4' aria-hidden='true' />
      )}
      {t('Confirm Payment')}
      {props.amountLabel && (
        <span className='tabular-nums'>{props.amountLabel}</span>
      )}
    </Button>
  )
}
