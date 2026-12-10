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
import { CreditCard, Gift, Layers, ChevronRight } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { HupijiaoPaymentDialog } from '@/components/payment/hupijiao-payment-dialog'
import { Badge } from '@/components/ui/badge'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ChainPaymentDialog } from '@/features/wallet/components/chain-payment-dialog'
import { PaymentConfirmDialog } from '@/features/wallet/components/dialogs/payment-confirm-dialog'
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
  const [chainOpen, setChainOpen] = useState(false)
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
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>{t('Wallet')}</SectionPageLayout.Title>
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
              <TabsList
                aria-label={t('Wallet')}
                className='bg-muted grid h-auto! w-full shrink-0 grid-cols-3 items-stretch gap-1 rounded-lg border p-1'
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
                    title={title}
                    className='data-active:border-border data-active:bg-background data-active:text-foreground dark:data-active:bg-background h-auto! min-h-11 min-w-0 rounded-md px-1 py-1.5 sm:min-h-16 sm:justify-start sm:gap-2.5 sm:px-3 sm:py-3 sm:text-left'
                  >
                    <span className='bg-muted hidden size-8 shrink-0 items-center justify-center rounded-md sm:flex'>
                      <Icon className='size-4' aria-hidden='true' />
                    </span>
                    <span className='min-w-0 sm:flex-1'>
                      <span className='flex items-center gap-1.5 text-xs font-semibold sm:flex-wrap sm:text-sm'>
                        <span className='truncate sm:whitespace-normal'>
                          {title}
                        </span>
                        {value === 'subscription' && savingsPercent > 0 && (
                          <Badge
                            data-slot='subscription-savings-badge'
                            variant='destructive'
                            className='hidden h-4 rounded-sm px-1 text-[10px] leading-none sm:inline-flex'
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

              <TabsContent
                value='subscription'
                className='mt-0 min-h-0 overflow-y-auto overscroll-contain'
              >
                <SubscriptionTab
                  topupInfo={wallet.topupInfo}
                  previewChain={props.previewUSDT}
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
                  calculating={wallet.calculating}
                  minTopup={wallet.minTopup}
                  amountStep={wallet.amountStep}
                  currentBalance={wallet.user?.quota}
                  balanceLoading={wallet.userLoading}
                  paymentLoading={wallet.paymentLoading}
                  onAlipayClick={wallet.handleAlipayClick}
                  chainPaymentEnabled={
                    !!wallet.topupInfo?.enable_usdt_topup || !!props.previewUSDT
                  }
                  onChainClick={() => setChainOpen(true)}
                  loading={wallet.topupLoading}
                />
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

      {(!!wallet.topupInfo?.enable_usdt_topup || !!props.previewUSDT) && (
        <ChainPaymentDialog
          open={chainOpen}
          onOpenChange={setChainOpen}
          creditAmount={wallet.topupAmount}
          onPaid={wallet.refreshUser}
          preview={props.previewUSDT}
        />
      )}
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
