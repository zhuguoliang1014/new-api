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
import { CreditCard, Gift, Layers, Wallet, ChevronRight } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { HupijiaoPaymentDialog } from '@/components/payment/hupijiao-payment-dialog'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { PaymentConfirmDialog } from '@/features/wallet/components/dialogs/payment-confirm-dialog'
import { USDTRechargeCard } from '@/features/wallet/components/usdt-recharge-card'
import { PAYMENT_TYPES } from '@/features/wallet/constants'

import { RechargeTab } from './components/recharge-tab'
import { RedemptionTab } from './components/redemption-tab'
import { SubscriptionTab } from './components/subscription-tab'
import { type WalletTab, useMyWallet } from './hooks/use-my-wallet'
import { useSubscriptionSavings } from './hooks/use-subscription-savings'
import { getSavingsPercent } from './lib/subscription-savings'

interface MyWalletProps {
  previewUSDT?: boolean
  initialTab?: WalletTab
  onTabChange?: (tab: WalletTab) => void
}

export function MyWallet(props: MyWalletProps) {
  const { t } = useTranslation()
  const wallet = useMyWallet(props.initialTab)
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
      <SectionPageLayout>
        <SectionPageLayout.Title>{t('Wallet')}</SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <div className='mx-auto flex w-full max-w-7xl flex-col gap-4 sm:gap-5'>
            <Tabs
              value={wallet.activeTab}
              onValueChange={(value) => {
                const tab = value as WalletTab
                wallet.setActiveTab(tab)
                props.onTabChange?.(tab)
              }}
              className='min-w-0 gap-4'
            >
              <TabsList
                aria-label={t('Wallet')}
                className='bg-muted/40 grid h-auto! w-full grid-cols-2 items-stretch gap-1 rounded-lg border p-1 sm:grid-cols-4'
              >
                {[
                  {
                    value: 'recharge',
                    title: t('Online recharge'),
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
                    value: 'usdt',
                    title: t('USDT recharge'),
                    hint:
                      props.previewUSDT && import.meta.env.DEV
                        ? 'TRC20 · ERC20 · BEP20'
                        : 'BNB Smart Chain · BEP20',
                    icon: Wallet,
                  },
                  {
                    value: 'code',
                    title: t('Redemption Code'),
                    hint: t('Have a code? Redeem it for credit'),
                    icon: Gift,
                  },
                ].map(({ value, title, hint, icon: Icon }) => (
                  <TabsTrigger
                    key={value}
                    value={value}
                    aria-label={title}
                    className='group/wallet-tab data-active:border-border data-active:bg-background data-active:text-foreground dark:data-active:bg-background h-auto! min-h-16 min-w-0 justify-start gap-2.5 rounded-md px-2.5 py-3 text-left whitespace-normal sm:px-3'
                  >
                    <span className='bg-muted flex size-8 shrink-0 items-center justify-center rounded-md'>
                      <Icon className='size-4' aria-hidden='true' />
                    </span>
                    <span className='min-w-0 flex-1'>
                      <span className='flex flex-wrap items-center gap-1.5 text-sm font-semibold'>
                        {title}
                        {value === 'subscription' && savingsPercent > 0 && (
                          <Badge
                            data-slot='subscription-savings-badge'
                            variant='destructive'
                            className='h-4 rounded-sm px-1 text-[10px] leading-none'
                          >
                            {t('Save up to {{percent}}%', {
                              percent: savingsPercent,
                            })}
                          </Badge>
                        )}
                      </span>
                      <span className='text-muted-foreground mt-1 hidden text-[11px] leading-4 font-normal lg:block'>
                        {hint}
                      </span>
                    </span>
                    {wallet.activeTab !== value && (
                      <ChevronRight
                        className='text-muted-foreground hidden size-3.5 shrink-0 xl:block'
                        aria-hidden='true'
                      />
                    )}
                  </TabsTrigger>
                ))}
              </TabsList>

              <TabsContent value='subscription' className='mt-0'>
                <SubscriptionTab
                  topupInfo={wallet.topupInfo}
                  pricingContext={subscriptionSavings.pricingContext}
                  onPurchaseComplete={wallet.refreshUser}
                />
              </TabsContent>

              <TabsContent value='recharge' className='mt-0 space-y-4'>
                <RechargeTab
                  onlinePaymentEnabled={wallet.onlinePaymentEnabled}
                  presetAmounts={wallet.presetAmounts}
                  selectedPreset={wallet.selectedPreset}
                  onSelectPreset={wallet.handleSelectPreset}
                  topupAmount={wallet.topupAmount}
                  onTopupAmountChange={wallet.handleTopupAmountChange}
                  paymentAmount={wallet.paymentAmount}
                  calculating={wallet.calculating}
                  minTopup={wallet.minTopup}
                  amountStep={wallet.amountStep}
                  currentBalance={wallet.user?.quota}
                  balanceLoading={wallet.userLoading}
                  paymentLoading={wallet.paymentLoading}
                  onAlipayClick={wallet.handleAlipayClick}
                  loading={wallet.topupLoading}
                />
              </TabsContent>

              <TabsContent value='usdt' className='mt-0'>
                {wallet.user && (
                  <USDTRechargeCard
                    key={wallet.user.id}
                    userId={wallet.user.id}
                    preview={props.previewUSDT}
                    refreshBalance={wallet.refreshUser}
                  />
                )}
              </TabsContent>

              <TabsContent value='code' className='mt-0'>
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

      <PaymentConfirmDialog
        open={wallet.confirmDialogOpen}
        onOpenChange={wallet.setConfirmDialogOpen}
        onConfirm={wallet.handlePaymentConfirm}
        topupAmount={wallet.topupAmount}
        paymentAmount={wallet.paymentAmount}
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
