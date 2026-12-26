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
import { CreditCard, Gift, Layers } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { HupijiaoPaymentDialog } from '@/components/payment/hupijiao-payment-dialog'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { SubscriptionOrderResult } from '@/features/subscriptions/components/subscription-order-result'
import { ChainPaymentDialog } from '@/features/wallet/components/chain-payment-dialog'
import { PaymentConfirmDialog } from '@/features/wallet/components/dialogs/payment-confirm-dialog'
import { PAYMENT_TYPES } from '@/features/wallet/constants'
import { useUSDTCheckout } from '@/features/wallet/hooks/use-usdt-checkout'
import { getServerErrorMessage } from '@/lib/server-error-message'

import { RechargeTab } from './components/recharge-tab'
import { RedemptionTab } from './components/redemption-tab'
import { SubscriptionTab } from './components/subscription-tab'
import { type WalletTab, useMyWallet } from './hooks/use-my-wallet'
import { useSubscriptionSavings } from './hooks/use-subscription-savings'
import { getSavingsPercent } from './lib/subscription-savings'

interface MyWalletProps {
  subscriptionOrder?: string
  onOrderClose?: () => void
  previewUSDT?: boolean
  initialTab?: WalletTab
  onTabChange?: (tab: WalletTab) => void
}

export function MyWallet(props: MyWalletProps) {
  const { t } = useTranslation()
  const wallet = useMyWallet(
    props.subscriptionOrder ? 'subscription' : props.initialTab
  )
  const checkout = useUSDTCheckout(props.previewUSDT)
  const subscriptionSavings = useSubscriptionSavings()
  const savingsPercent = getSavingsPercent(subscriptionSavings.maxSavings)

  const alipayMethod = useMemo(
    () => ({
      type: PAYMENT_TYPES.ALIPAY,
      name: t('Alipay'),
      color: '#1677FF',
    }),
    [t]
  )

  return (
    <>
      <SectionPageLayout fixedContent hideHeader>
        <SectionPageLayout.Content>
          <div className='mx-auto flex h-full min-h-0 w-full max-w-7xl flex-col'>
            <Tabs
              value={wallet.activeTab}
              onValueChange={(value) => {
                const tab = value as WalletTab
                wallet.setActiveTab(tab)
                props.onTabChange?.(tab)
              }}
              className='min-h-0 min-w-0 flex-1 gap-4'
            >
              <header className='shrink-0 border-b pt-2 sm:flex sm:flex-wrap sm:items-center sm:gap-x-3 sm:pt-1 lg:gap-x-6'>
                <h2 className='text-base font-bold tracking-tight sm:border-r sm:pr-3 sm:text-lg lg:pr-6'>
                  {t('Wallet')}
                </h2>
                <TabsList
                  aria-label={t('Wallet')}
                  variant='line'
                  className='grid h-auto! w-full shrink-0 grid-cols-3 gap-0 px-0 py-1 sm:flex sm:w-auto sm:justify-start sm:gap-2 lg:gap-4'
                >
                  {[
                    {
                      value: 'recharge',
                      title: t('Recharge'),
                      hint: t('Pay in CNY (¥), receive USD ($) credit'),
                      icon: CreditCard,
                    },
                    {
                      value: 'subscription',
                      title: t('Subscription'),
                      hint: t('Specified groups · plan quota'),
                      icon: Layers,
                    },
                    {
                      value: 'code',
                      title: t('Redeem code'),
                      hint: t('Have a code? Redeem it for credit'),
                      icon: Gift,
                    },
                  ].map(({ value, title, hint, icon: Icon }) => (
                    <TabsTrigger
                      key={value}
                      value={value}
                      aria-label={title}
                      title={hint}
                      aria-description={hint}
                      className='h-auto min-h-11 min-w-0 gap-2 px-1 text-[13px] after:bg-[#216bd1] data-active:font-semibold data-active:text-blue-700 sm:flex-none sm:px-2 sm:text-sm lg:px-3 dark:after:bg-blue-400 dark:data-active:text-blue-300'
                    >
                      <Icon
                        className='hidden size-4 lg:block'
                        aria-hidden='true'
                      />
                      <span className='truncate'>{title}</span>
                      {value === 'subscription' && savingsPercent > 0 && (
                        <Badge
                          data-slot='subscription-savings-badge'
                          variant='secondary'
                          className='hidden rounded-md bg-emerald-50 px-1.5 text-[11px] font-medium text-emerald-800 sm:inline-flex dark:bg-emerald-950 dark:text-emerald-300'
                        >
                          {t('Save up to {{percent}}%', {
                            percent: savingsPercent,
                          })}
                        </Badge>
                      )}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </header>

              <TabsContent
                value='subscription'
                className='mt-0 min-h-0 overflow-y-auto overscroll-contain sm:pr-1.5'
              >
                {props.subscriptionOrder && props.onOrderClose && (
                  <SubscriptionOrderResult
                    key={`result-${props.subscriptionOrder}`}
                    tradeNo={props.subscriptionOrder}
                    onPaid={wallet.refreshUser}
                    onClose={props.onOrderClose}
                  />
                )}
                <SubscriptionTab
                  key={props.subscriptionOrder}
                  topupInfo={wallet.topupInfo}
                  pricingContext={subscriptionSavings.pricingContext}
                  onPurchaseComplete={wallet.refreshUser}
                />
              </TabsContent>

              <TabsContent
                value='recharge'
                className='mt-0 min-h-0 space-y-4 overflow-y-auto overscroll-contain'
              >
                <RechargeTab
                  onlinePaymentEnabled={wallet.onlinePaymentEnabled}
                  presetAmounts={wallet.presetAmounts}
                  selectedPreset={wallet.selectedPreset}
                  onSelectPreset={wallet.handleSelectPreset}
                  topupAmount={wallet.topupAmount}
                  onTopupAmountChange={wallet.handleTopupAmountChange}
                  paymentAmount={wallet.paymentAmount}
                  fiatQuote={wallet.fiatQuote}
                  campaign={wallet.topupInfo?.recharge_campaign}
                  calculating={wallet.calculating}
                  minTopup={wallet.minTopup}
                  amountStep={wallet.amountStep}
                  currentBalance={wallet.user?.quota}
                  balanceLoading={wallet.userLoading}
                  paymentLoading={
                    checkout.pending ? 'usdt' : wallet.paymentLoading
                  }
                  onAlipayClick={wallet.handleAlipayClick}
                  chainPaymentEnabled={
                    !!wallet.topupInfo?.enable_usdt_topup || checkout.preview
                  }
                  onChainClick={checkout.start}
                  bonusPercent={wallet.topupInfo?.usdt_recharge_bonus_percent}
                  networks={wallet.topupInfo?.usdt_networks}
                  loading={wallet.topupLoading}
                />
                {checkout.error && (
                  <p role='alert' className='text-destructive text-xs'>
                    {getServerErrorMessage(
                      checkout.error,
                      t('USDT recharge is unavailable')
                    )}
                  </p>
                )}
              </TabsContent>

              <TabsContent
                value='code'
                className='mt-0 min-h-0 overflow-y-auto overscroll-contain'
              >
                <RedemptionTab
                  code={wallet.redemptionCode}
                  onCodeChange={wallet.setRedemptionCode}
                  onRedeem={wallet.handleRedeem}
                  redeeming={wallet.redeeming}
                  enabled={wallet.redemptionEnabled}
                />
              </TabsContent>
            </Tabs>
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>

      {checkout.order && (
        <ChainPaymentDialog
          order={checkout.order}
          onClose={checkout.reset}
          onPaid={wallet.refreshUser}
          preview={checkout.preview}
        />
      )}
      <PaymentConfirmDialog
        open={wallet.confirmDialogOpen}
        onOpenChange={wallet.setConfirmDialogOpen}
        onConfirm={wallet.handlePaymentConfirm}
        topupAmount={wallet.topupAmount}
        paymentAmount={wallet.paymentAmount}
        fiatQuote={wallet.fiatQuote}
        paymentMethod={alipayMethod}
        calculating={wallet.calculating}
        processing={wallet.paymentProcessing}
        discountRate={wallet.discountRate}
        usdExchangeRate={1}
      />

      <HupijiaoPaymentDialog
        open={wallet.hupijiaoDialogOpen}
        onOpenChange={wallet.setHupijiaoDialogOpen}
        payment={wallet.hupijiaoPayment}
        amount={wallet.paymentAmount}
        onExpired={() => {
          wallet.setHupijiaoDialogOpen(false)
          wallet.setHupijiaoPayment(null)
        }}
      />
    </>
  )
}
