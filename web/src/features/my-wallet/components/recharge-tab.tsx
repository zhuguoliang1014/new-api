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
import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Skeleton } from '@/components/ui/skeleton'
import { TitledCard } from '@/components/ui/titled-card'
import {
  computeTopupLotteryDraws,
  useLotteryOrderBonus,
} from '@/features/lottery/lib/lottery-bonus'
import {
  CheckoutPaymentMethods,
  type CheckoutPaymentMethod,
} from '@/features/wallet/components/payment-checkout-controls'
import { getDiscountLabel } from '@/features/wallet/lib'
import { getUSDTNetworks } from '@/features/wallet/lib/usdt'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import type {
  PresetAmount,
  USDTCheckoutNetwork,
  RechargeCredit,
  TopupInfo,
} from '../types'
import { OnlineRechargePreview } from './online-recharge-preview'

const usdtPresets: PresetAmount[] = [10, 20, 50, 100, 200, 500, 1000].map(
  (value) => ({ value })
)

interface RechargeTabProps {
  onlinePaymentEnabled: boolean
  presetAmounts: PresetAmount[]
  selectedPreset: number | null
  onSelectPreset: (preset: PresetAmount) => void
  topupAmount: number
  onTopupAmountChange: (amount: number) => void
  paymentAmount: number
  campaign?: TopupInfo['recharge_campaign']
  fiatQuote?: RechargeCredit
  calculating: boolean
  minTopup: number
  amountStep?: number
  currentBalance?: number
  balanceLoading?: boolean
  paymentLoading: string | null
  onAlipayClick: () => void
  onChainClick?: (amount: number, network: USDTCheckoutNetwork) => void
  bonusPercent?: number
  networks?: USDTCheckoutNetwork[]
  chainPaymentEnabled?: boolean
  loading?: boolean
}

export function RechargeTab(props: RechargeTabProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const lotteryBonus = useLotteryOrderBonus()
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
  const isUSDT = paymentMethod === 'chain'
  const tiers = (isUSDT ? props.campaign?.usdt : props.campaign?.fiat)
    ? props.campaign?.tiers
    : undefined
  const formId = useId()
  const networks = getUSDTNetworks(props.networks ?? ['bep20'])
  const [selectedNetwork, setSelectedNetwork] = useState<string>()
  const network =
    networks.find((n) => n.id === selectedNetwork)?.id ?? networks[0]?.id
  const [localAmount, setLocalAmount] = useState(
    props.topupAmount > 0 ? String(props.topupAmount) : ''
  )
  // The CNY input must not request a discounted Alipay quote or overwrite
  // the amount when the buyer switches payment methods.
  const [cnyInput, setCnyInput] = useState<string | null>(null)
  const cnyText = cnyInput ?? String(props.topupAmount || usdtPresets[0].value)
  const amount = isUSDT ? Number(cnyText) : props.topupAmount
  const fiatCny = props.calculating ? 0 : props.paymentAmount
  const paidCny = isUSDT ? amount : fiatCny
  const topupLottery = lotteryBonus.visible
    ? computeTopupLotteryDraws(paidCny, lotteryBonus.rules)
    : { enabled: false, minCNY: 0, draws: 0, qualified: false }
  const presets = isUSDT ? usdtPresets : props.presetAmounts
  const currency = isUSDT ? '¥' : '$'
  const minTopup = isUSDT ? 1 : props.minTopup
  const step = isUSDT ? 0.01 : (props.amountStep ?? 1)
  const belowMin = amount > 0 && amount < minTopup
  const invalidFraction = isUSDT
    ? amount > 0 && !/^\d{1,6}(?:\.\d{1,2})?$/.test(cnyText)
    : step === 1 && !Number.isInteger(amount)
  const disabled =
    (isUSDT && !network) ||
    belowMin ||
    invalidFraction ||
    !Number.isFinite(amount) ||
    amount <= 0 ||
    !!props.paymentLoading
  const onConfirm = () => {
    if (disabled) return
    if (!isUSDT) props.onAlipayClick()
    else if (network) props.onChainClick?.(amount, network)
  }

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
          isUSDT ? undefined : t('Pay in CNY (¥), receive USD ($) credit')
        }
        disableHoverEffect
      >
        <form
          id={formId}
          onSubmit={(event) => {
            event.preventDefault()
            if (isUSDT) {
              const submitter = (event.nativeEvent as SubmitEvent).submitter
              if (
                submitter instanceof HTMLButtonElement &&
                !submitter.disabled
              ) {
                onConfirm()
              }
              return
            }
            if (!disabled && !props.calculating && props.paymentAmount > 0) {
              onConfirm()
            }
          }}
          className='flex min-w-0 flex-col gap-5'
        >
          <div className='flex flex-col gap-2'>
            <Label htmlFor='topup-amount' className='text-xs'>
              {isUSDT ? t('Custom amount (CNY)') : t('Custom Amount (USD)')}
            </Label>
            <div className='relative'>
              <span className='text-muted-foreground pointer-events-none absolute inset-y-0 left-3 flex items-center text-xs font-medium'>
                {isUSDT ? 'CNY' : 'USD'}
              </span>
              <Input
                id='topup-amount'
                type='number'
                inputMode='decimal'
                step={step}
                min={minTopup}
                max={isUSDT ? 999999.99 : undefined}
                value={isUSDT ? cnyText : localAmount}
                disabled={!!props.paymentLoading}
                onChange={(event) => {
                  const value = event.target.value
                  if (isUSDT) {
                    setCnyInput(value)
                    return
                  }
                  setLocalAmount(value)
                  const amount = Number(value)
                  props.onTopupAmountChange(
                    Number.isFinite(amount) && amount >= 0 ? amount : 0
                  )
                }}
                placeholder={String(minTopup)}
                aria-invalid={belowMin || invalidFraction}
                className='h-12 pl-12 text-xl font-semibold tabular-nums md:text-xl'
              />
            </div>
            {belowMin && (
              <p className='text-destructive text-xs'>
                {t('Minimum topup amount: {{amount}}', {
                  amount: `${currency}${formatNumber(minTopup, locale)}`,
                })}
              </p>
            )}
            {invalidFraction && (
              <p className='text-destructive text-xs'>
                {isUSDT
                  ? t(
                      'Enter a CNY amount from 1 to 999999.99 with up to two decimal places.'
                    )
                  : t('Enter a whole USD amount.')}
              </p>
            )}
          </div>

          {!!tiers?.length && (
            <div className='space-y-2'>
              <p className='text-muted-foreground text-xs font-medium'>
                {t('Recharge bonus')}
              </p>
              <div className='flex flex-wrap gap-2'>
                {tiers.map((tier, index) => {
                  const next = tiers[index + 1]
                  const active =
                    paidCny > 0 &&
                    paidCny >= tier.min_amount &&
                    (!next || paidCny < next.min_amount)
                  const minimum = `¥${formatNumber(tier.min_amount, locale)}`
                  let range = `≥ ${minimum}`
                  if (next) {
                    const lastCent = Math.round(next.min_amount * 100) - 1
                    const maximum = `¥${formatNumber(lastCent / 100, locale)}`
                    range =
                      tier.min_amount === 0
                        ? `≤ ${maximum}`
                        : `${minimum} – ${maximum}`
                  }
                  return (
                    <Badge
                      key={tier.min_amount}
                      variant={active ? 'default' : 'secondary'}
                      className='tabular-nums'
                    >
                      {range} · +{formatNumber(tier.bonus_percent, locale)}%
                    </Badge>
                  )
                })}
              </div>
            </div>
          )}
          {topupLottery.enabled ? (
            <div
              className={cn(
                'flex items-center gap-2 rounded-lg border px-3 py-2 text-xs',
                topupLottery.qualified
                  ? 'border-amber-500/35 bg-amber-500/10 font-medium text-amber-700 dark:text-amber-300'
                  : 'bg-muted/40 text-muted-foreground'
              )}
            >
              <Sparkles className='size-4 shrink-0' aria-hidden='true' />
              <span>
                {topupLottery.qualified
                  ? t('This top-up earns {{count}} bonus lottery draws', {
                      count: formatNumber(topupLottery.draws, locale),
                    })
                  : t(
                      'Top up {{amount}} or more to get {{count}} bonus lottery draws',
                      {
                        amount: `¥${formatNumber(topupLottery.minCNY, locale)}`,
                        count: formatNumber(topupLottery.draws, locale),
                      }
                    )}
              </span>
            </div>
          ) : null}
          {presets.length > 0 && (
            <div className='flex flex-col gap-2.5'>
              <span className='text-muted-foreground text-xs font-medium'>
                {t('Quick amounts')}
              </span>
              <div className='grid grid-cols-2 gap-2 sm:grid-cols-3'>
                {presets.map((preset) => {
                  const selected =
                    (isUSDT ? amount : props.selectedPreset) === preset.value
                  return (
                    <Button
                      key={preset.value}
                      type='button'
                      variant='outline'
                      aria-pressed={selected}
                      disabled={!!props.paymentLoading}
                      onClick={() =>
                        isUSDT
                          ? setCnyInput(String(preset.value))
                          : props.onSelectPreset(preset)
                      }
                      className={cn(
                        'h-12 min-w-0 gap-1.5 rounded-md px-2 text-sm font-semibold tabular-nums',
                        selected &&
                          'border-primary bg-primary/5 hover:bg-primary/5 dark:border-primary dark:bg-primary/10 dark:hover:bg-primary/10'
                      )}
                    >
                      {currency}
                      {formatNumber(preset.value, locale)}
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
              bonusPercent={props.campaign?.usdt ? 0 : props.bonusPercent}
              disabled={!!props.paymentLoading}
            />
          </div>
          {isUSDT && (
            <div className='space-y-3 border-t pt-4'>
              <Label>{t('Transfer network')}</Label>
              <RadioGroup
                value={network ?? ''}
                onValueChange={setSelectedNetwork}
                disabled={!!props.paymentLoading}
                aria-label={t('Transfer network')}
                className='grid grid-cols-2 gap-2 lg:grid-cols-2 xl:grid-cols-4'
              >
                {networks.map((n) => (
                  <Label
                    key={n.id}
                    className={cn(
                      'flex min-h-11 cursor-pointer items-center gap-2 rounded-md border px-2.5 py-2 text-xs',
                      network === n.id &&
                        'border-primary bg-primary/5 text-primary'
                    )}
                  >
                    <RadioGroupItem value={n.id} />
                    <span>
                      {n.name}
                      {(n.id === 'bep20' || n.id === 'erc20') &&
                        ` (${n.label})`}
                    </span>
                  </Label>
                ))}
              </RadioGroup>
              <p className='text-muted-foreground text-xs leading-relaxed'>
                {network
                  ? t(
                      'Pay in USDT at the current exchange rate. Use the selected network and send the exact amount shown at checkout.'
                    )
                  : t('Recharge paused')}
              </p>
            </div>
          )}
        </form>
      </TitledCard>
      <OnlineRechargePreview
        currentBalance={props.currentBalance}
        balanceLoading={props.balanceLoading}
        topupAmount={amount}
        network={network}
        formId={isUSDT ? formId : undefined}
        paymentAmount={props.paymentAmount}
        fiatQuote={props.fiatQuote}
        calculating={props.calculating}
        processing={!!props.paymentLoading}
        disabled={disabled}
        onConfirm={onConfirm}
        paymentMethodLabel={
          paymentMethod === 'chain' ? t('U payment') : t('Alipay')
        }
        chainPayment={paymentMethod === 'chain'}
        lotteryDraws={topupLottery.qualified ? topupLottery.draws : 0}
      />
    </div>
  )
}
