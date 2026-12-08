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
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { TitledCard } from '@/components/ui/titled-card'
import {
  CheckoutPaymentMethods,
  type CheckoutPaymentMethod,
} from '@/features/wallet/components/payment-checkout-controls'
import { getDiscountLabel } from '@/features/wallet/lib'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import type { PresetAmount } from '../types'
import { OnlineRechargePreview } from './online-recharge-preview'

interface RechargeTabProps {
  onlinePaymentEnabled: boolean
  presetAmounts: PresetAmount[]
  selectedPreset: number | null
  onSelectPreset: (preset: PresetAmount) => void
  topupAmount: number
  onTopupAmountChange: (amount: number) => void
  paymentAmount: number
  calculating: boolean
  minTopup: number
  amountStep?: number
  currentBalance?: number
  balanceLoading?: boolean
  paymentLoading: string | null
  onAlipayClick: () => void
  onChainClick?: () => void
  chainPaymentEnabled?: boolean
  loading?: boolean
}

export function RechargeTab(props: RechargeTabProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [selectedPaymentMethod, setPaymentMethod] =
    useState<CheckoutPaymentMethod | null>(null)
  const selectedAvailable =
    (selectedPaymentMethod === 'alipay' && props.onlinePaymentEnabled) ||
    (selectedPaymentMethod === 'chain' && props.chainPaymentEnabled)
  const defaultPaymentMethod: CheckoutPaymentMethod = props.onlinePaymentEnabled
    ? 'alipay'
    : 'chain'
  const paymentMethod: CheckoutPaymentMethod =
    selectedAvailable && selectedPaymentMethod
      ? selectedPaymentMethod
      : defaultPaymentMethod
  const onConfirm = () =>
    paymentMethod === 'chain' ? props.onChainClick?.() : props.onAlipayClick()
  const [localAmount, setLocalAmount] = useState(
    props.topupAmount > 0 ? String(props.topupAmount) : ''
  )
  const step = paymentMethod === 'chain' ? 0.01 : (props.amountStep ?? 1)
  const belowMin = props.topupAmount > 0 && props.topupAmount < props.minTopup
  const invalidFraction = step === 1 && !Number.isInteger(props.topupAmount)
  const disabled =
    belowMin ||
    invalidFraction ||
    props.topupAmount <= 0 ||
    !!props.paymentLoading

  useEffect(() => {
    setLocalAmount(props.topupAmount > 0 ? String(props.topupAmount) : '')
  }, [props.topupAmount])

  if (props.loading) {
    return (
      <div className='grid gap-4 lg:grid-cols-[minmax(0,1fr)_20rem]'>
        <Skeleton className='h-80' />
        <Skeleton className='h-72' />
      </div>
    )
  }
  if (!props.onlinePaymentEnabled && !props.chainPaymentEnabled) {
    return (
      <Alert>
        <AlertDescription>
          {t(
            'Online topup is not enabled. Please use redemption code or contact administrator.'
          )}
        </AlertDescription>
      </Alert>
    )
  }

  return (
    <div className='grid min-w-0 items-start gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(260px,0.44fr)]'>
      <TitledCard
        title={t('Topup Amount')}
        description={
          paymentMethod === 'chain'
            ? t('U payment')
            : t('Pay in CNY (¥), receive USD ($) credit')
        }
        disableHoverEffect
      >
        <form
          onSubmit={(event) => {
            event.preventDefault()
            if (
              !disabled &&
              (!props.calculating || paymentMethod === 'chain') &&
              (props.paymentAmount > 0 || paymentMethod === 'chain')
            ) {
              onConfirm()
            }
          }}
          className='flex min-w-0 flex-col gap-5'
        >
          <div className='flex flex-col gap-2'>
            <Label htmlFor='topup-amount' className='text-xs'>
              {t('Custom Amount (USD)')}
            </Label>
            <div className='relative'>
              <span className='text-muted-foreground pointer-events-none absolute inset-y-0 left-3 flex items-center text-xs font-medium'>
                USD
              </span>
              <Input
                id='topup-amount'
                type='number'
                inputMode='decimal'
                step={step}
                min={props.minTopup}
                value={localAmount}
                disabled={!!props.paymentLoading}
                onChange={(event) => {
                  const value = event.target.value
                  setLocalAmount(value)
                  const amount = Number(value)
                  props.onTopupAmountChange(
                    Number.isFinite(amount) && amount >= 0 ? amount : 0
                  )
                }}
                placeholder={String(props.minTopup)}
                aria-invalid={belowMin || invalidFraction}
                className='h-12 pl-12 text-xl font-semibold tabular-nums md:text-xl'
              />
            </div>
            {belowMin && (
              <p className='text-destructive text-xs'>
                {t('Minimum topup amount: {{amount}}', {
                  amount: `$${formatNumber(props.minTopup, locale)}`,
                })}
              </p>
            )}
            {invalidFraction && (
              <p className='text-destructive text-xs'>
                {t('Enter a whole USD amount.')}
              </p>
            )}
          </div>

          {props.presetAmounts.length > 0 && (
            <div className='flex flex-col gap-2.5'>
              <span className='text-muted-foreground text-xs font-medium'>
                {t('Quick amounts')}
              </span>
              <div className='grid grid-cols-2 gap-2 sm:grid-cols-3'>
                {props.presetAmounts.map((preset) => {
                  const selected = props.selectedPreset === preset.value
                  return (
                    <Button
                      key={preset.value}
                      type='button'
                      variant='outline'
                      aria-pressed={selected}
                      disabled={!!props.paymentLoading}
                      onClick={() => props.onSelectPreset(preset)}
                      className={cn(
                        'h-12 min-w-0 gap-1.5 rounded-md px-2 text-sm font-semibold tabular-nums',
                        selected &&
                          'border-primary bg-primary/5 hover:bg-primary/5 dark:border-primary dark:bg-primary/10 dark:hover:bg-primary/10'
                      )}
                    >
                      ${formatNumber(preset.value, locale)}
                      {(preset.discount ?? 1) < 1 && (
                        <Badge
                          variant='secondary'
                          className='h-4 rounded-sm px-1 text-[10px]'
                        >
                          {getDiscountLabel(preset.discount ?? 1, t)}
                        </Badge>
                      )}
                    </Button>
                  )
                })}
              </div>
            </div>
          )}

          <div className='border-t pt-4'>
            <CheckoutPaymentMethods
              value={paymentMethod}
              onChange={setPaymentMethod}
              alipayEnabled={props.onlinePaymentEnabled}
              chainEnabled={!!props.chainPaymentEnabled}
              disabled={!!props.paymentLoading}
            />
          </div>
        </form>
      </TitledCard>
      <OnlineRechargePreview
        currentBalance={props.currentBalance}
        balanceLoading={props.balanceLoading}
        topupAmount={props.topupAmount}
        paymentAmount={props.paymentAmount}
        calculating={props.calculating}
        processing={!!props.paymentLoading}
        disabled={disabled}
        onConfirm={onConfirm}
        paymentMethodLabel={
          paymentMethod === 'chain' ? t('U payment') : t('Alipay')
        }
        chainPayment={paymentMethod === 'chain'}
      />
    </div>
  )
}
