// Local fork subscription purchase dialog. Independent of new-api's upstream
// SubscriptionPurchaseDialog; composes the shared native payment form behavior.
// Balance redemption is not offered in this view.

import { Crown, CalendarClock, Package } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { GroupBadge } from '@/components/group-badge'
import { HupijiaoPaymentDialog } from '@/components/payment/hupijiao-payment-dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Separator } from '@/components/ui/separator'
import {
  paySubscriptionEpay,
  paySubscriptionHupijiao,
} from '@/features/subscriptions/api'
import { FreezeCardGift } from '@/features/subscriptions/components/freeze-card-gift'
import { PlanSalesStatus } from '@/features/subscriptions/components/plan-sales-status'
import { SubscriptionAllowedGroups } from '@/features/subscriptions/components/subscription-allowed-groups'
import { usePromotionClock } from '@/features/subscriptions/hooks/use-promotion-clock'
import { formatDuration, formatResetPeriod } from '@/features/subscriptions/lib'
import { getPromotionQuote } from '@/features/subscriptions/lib/promotion'
import { getPlanSalesState } from '@/features/subscriptions/lib/sales'
import type { PlanRecord } from '@/features/subscriptions/types'
import { ChainPaymentDialog } from '@/features/wallet/components/chain-payment-dialog'
import {
  AlipayServiceFee,
  CheckoutConfirmButton,
  CheckoutPaymentMethods,
  type CheckoutPaymentMethod,
} from '@/features/wallet/components/payment-checkout-controls'
import { submitPaymentForm } from '@/features/wallet/lib'
import { formatCnyCurrencyAmount } from '@/lib/currency'
import { formatQuota } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  plan: PlanRecord | null
  selectableGroups?: Record<string, unknown>
  enableHupijiao?: boolean
  enableEpay?: boolean
  enableChain?: boolean
  previewChain?: boolean
  onChainPaid?: () => void
  hupijiaoPaymentMethodName?: string
  purchaseLimit?: number
  purchaseCount?: number
}

export function LocalSubscriptionPurchaseDialog({
  open,
  onOpenChange,
  plan: planRecord,
  selectableGroups,
  enableHupijiao,
  enableEpay,
  enableChain,
  previewChain,
  onChainPaid,
  hupijiaoPaymentMethodName,
  purchaseLimit,
  purchaseCount,
}: Props) {
  const { t } = useTranslation()
  const [chainOpen, setChainOpen] = useState(false)
  const [paying, setPaying] = useState(false)
  const [selectedPaymentMethod, setPaymentMethod] =
    useState<CheckoutPaymentMethod | null>(null)
  const [hupijiaoPaymentOpen, setHupijiaoPaymentOpen] = useState(false)
  const [hupijiaoPayment, setHupijiaoPayment] = useState<{
    order_id?: string
    qrcode_url?: string
    pay_url?: string
    trade_no?: string
    create_time?: number
  } | null>(null)

  const now = usePromotionClock(!!planRecord?.plan.discount_ends_at)
  const quotedRecord = planRecord ? getPromotionQuote(planRecord, now) : null
  const plan = quotedRecord?.plan
  if (!plan) return null

  const sales = getPlanSalesState(planRecord)
  const priceCNY = Number(plan.price_cny || 0)
  const totalAmount = Number(plan.total_amount || 0)
  const hasOnlinePayment = (!!enableEpay || !!enableHupijiao) && priceCNY > 0
  const selectedAvailable =
    (selectedPaymentMethod === 'alipay' && hasOnlinePayment) ||
    (selectedPaymentMethod === 'chain' && enableChain)
  const defaultPaymentMethod: CheckoutPaymentMethod = hasOnlinePayment
    ? 'alipay'
    : 'chain'
  const paymentMethod: CheckoutPaymentMethod =
    selectedAvailable && selectedPaymentMethod
      ? selectedPaymentMethod
      : defaultPaymentMethod
  const limitReached =
    (purchaseLimit || 0) > 0 && (purchaseCount || 0) >= (purchaseLimit || 0)

  const displayPriceCNY = formatCnyCurrencyAmount(priceCNY, {
    digitsLarge: 2,
    digitsSmall: 2,
    abbreviate: false,
  })

  const handleOnlinePayment = async () => {
    if (sales.unavailable) return
    setPaying(true)
    try {
      if (enableEpay) {
        const res = await paySubscriptionEpay({
          plan_id: plan.id,
          expected_price_cny: priceCNY,
          payment_method: 'alipay',
        })
        if (res.message !== 'success' || !res.url) {
          handleServerError(res, t('Payment request failed'))
          return
        }
        submitPaymentForm(res.url, res.data || {})
        toast.success(t('Payment initiated'))
        onOpenChange(false)
        return
      }
      const res = await paySubscriptionHupijiao({
        plan_id: plan.id,
        expected_price_cny: priceCNY,
      })
      if (res.success && res.data?.pay_url) {
        setHupijiaoPayment({
          order_id: res.data.order_id,
          qrcode_url: res.data.qrcode_url,
          pay_url: res.data.pay_url,
          trade_no: res.data.trade_no,
          create_time: Math.floor(Date.now() / 1000),
        })
        setHupijiaoPaymentOpen(true)
        toast.success(t('Payment initiated'))
      } else {
        handleServerError(res, t('Payment request failed'))
      }
    } catch (error) {
      handleServerError(error, t('Payment request failed'))
    } finally {
      setPaying(false)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className='max-sm:w-[calc(100vw-1.5rem)] sm:max-w-md'>
          <DialogHeader>
            <DialogTitle className='flex items-center gap-2'>
              <Crown className='h-5 w-5' />
              {t('Purchase Subscription')}
            </DialogTitle>
          </DialogHeader>

          <div className='space-y-3 sm:space-y-4'>
            <div className='bg-muted/50 space-y-2.5 rounded-lg border p-3 sm:space-y-3 sm:p-4'>
              <div className='flex justify-between'>
                <span className='text-muted-foreground text-sm'>
                  {t('Plan Name')}
                </span>
                <span className='max-w-[200px] truncate text-sm font-medium'>
                  {plan.title}
                </span>
              </div>
              <div className='flex items-center justify-between'>
                <span className='text-muted-foreground text-sm'>
                  {t('Validity Period')}
                </span>
                <span className='flex items-center gap-1 text-sm'>
                  <CalendarClock className='h-3.5 w-3.5' />
                  {formatDuration(plan, t)}
                </span>
              </div>
              {formatResetPeriod(plan, t) !== t('No Reset') && (
                <div className='flex justify-between'>
                  <span className='text-muted-foreground text-sm'>
                    {t('Reset Period')}
                  </span>
                  <span className='text-sm'>{formatResetPeriod(plan, t)}</span>
                </div>
              )}
              <div className='flex items-center justify-between'>
                <span className='text-muted-foreground text-sm'>
                  {t('Received amount')}
                </span>
                <span className='flex items-center gap-1 text-sm'>
                  <Package className='h-3.5 w-3.5' />
                  {totalAmount > 0 ? formatQuota(totalAmount) : t('Unlimited')}
                </span>
              </div>
              {plan.upgrade_group && (
                <div className='flex items-center justify-between'>
                  <span className='text-muted-foreground text-sm'>
                    {t('Upgrade Group')}
                  </span>
                  <GroupBadge group={plan.upgrade_group} />
                </div>
              )}
              <Separator />
              <SubscriptionAllowedGroups
                groups={plan.allowed_groups}
                selectableGroups={selectableGroups}
                showInstructions
              />
              <Separator />
              <div className='flex items-center justify-between'>
                <span className='text-sm font-medium'>{t('Amount Due')}</span>
                <span className='text-primary text-lg font-bold'>
                  {displayPriceCNY}
                </span>
              </div>
            </div>

            <FreezeCardGift count={plan.freeze_cards} />
            <PlanSalesStatus record={planRecord} />
            {sales.unavailable && (
              <Alert>
                <AlertDescription>
                  {sales.soldOut ? t('Sold Out') : t('Places reserved')}
                </AlertDescription>
              </Alert>
            )}
            {limitReached && (
              <Alert variant='destructive'>
                <AlertDescription>
                  {t('Purchase limit reached')} ({purchaseCount}/{purchaseLimit}
                  )
                </AlertDescription>
              </Alert>
            )}

            {(hasOnlinePayment || (enableChain && priceCNY > 0)) && (
              <div className='space-y-4 border-t pt-4'>
                <CheckoutPaymentMethods
                  value={paymentMethod}
                  onChange={setPaymentMethod}
                  alipayEnabled={hasOnlinePayment}
                  chainEnabled={!!enableChain && priceCNY > 0}
                  alipayLabel={hupijiaoPaymentMethodName}
                  disabled={paying || limitReached || sales.unavailable}
                />
                {paymentMethod === 'alipay' && (
                  <AlipayServiceFee amount={priceCNY} />
                )}
                <CheckoutConfirmButton
                  onClick={() => {
                    if (paymentMethod === 'chain') {
                      setChainOpen(true)
                    } else {
                      void handleOnlinePayment()
                    }
                  }}
                  loading={paying}
                  disabled={limitReached || sales.unavailable}
                  amountLabel={
                    paymentMethod === 'alipay' ? displayPriceCNY : undefined
                  }
                />
              </div>
            )}
            {!hasOnlinePayment && !enableChain && (
              <Alert>
                <AlertDescription>
                  {t(
                    'Online payment is not enabled. Please contact the administrator.'
                  )}
                </AlertDescription>
              </Alert>
            )}
          </div>
        </DialogContent>
      </Dialog>

      {enableChain && (
        <ChainPaymentDialog
          open={chainOpen}
          preview={previewChain}
          onOpenChange={setChainOpen}
          planId={plan.id}
          expectedPriceCNY={priceCNY}
          onPaid={() => {
            onChainPaid?.()
            setChainOpen(false)
            onOpenChange(false)
          }}
        />
      )}
      <HupijiaoPaymentDialog
        open={hupijiaoPaymentOpen}
        onOpenChange={(o) => {
          setHupijiaoPaymentOpen(o)
          if (!o) {
            onOpenChange(false)
          }
        }}
        payment={hupijiaoPayment}
        amount={priceCNY}
        onExpired={() => {
          setHupijiaoPaymentOpen(false)
          setHupijiaoPayment(null)
          toast.error(t('Order expired, please order again'))
        }}
      />
    </>
  )
}
