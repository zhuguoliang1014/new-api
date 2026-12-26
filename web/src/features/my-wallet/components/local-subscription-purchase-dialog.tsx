import { Crown } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { HupijiaoPaymentDialog } from '@/components/payment/hupijiao-payment-dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  paySubscriptionEpay,
  paySubscriptionHupijiao,
} from '@/features/subscriptions/api'
import { PlanSalesStatus } from '@/features/subscriptions/components/plan-sales-status'
import { SubscriptionOrderResult } from '@/features/subscriptions/components/subscription-order-result'
import { SubscriptionOrderSummary } from '@/features/subscriptions/components/subscription-order-summary'
import { useSubscriptionCheckout } from '@/features/subscriptions/hooks/use-subscription-checkout'
import type { PlanRecord } from '@/features/subscriptions/types'
import {
  AlipayServiceFee,
  CheckoutConfirmButton,
  CheckoutPaymentMethods,
} from '@/features/wallet/components/payment-checkout-controls'
import { submitPaymentForm } from '@/features/wallet/lib/payment'
import { handleServerError } from '@/lib/handle-server-error'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  plan: PlanRecord | null
  selectableGroups?: Record<string, unknown>
  enableHupijiao?: boolean
  enableEpay?: boolean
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
  hupijiaoPaymentMethodName,
  purchaseLimit,
  purchaseCount,
}: Props) {
  const { t } = useTranslation()
  const [paying, setPaying] = useState(false)
  const submitting = useRef(false)
  const [hupijiaoPaymentOpen, setHupijiaoPaymentOpen] = useState(false)
  const [hupijiaoPayment, setHupijiaoPayment] = useState<{
    order_id?: string
    qrcode_url?: string
    pay_url?: string
    trade_no: string
    amount: number
    create_time?: number
  } | null>(null)

  const checkout = useSubscriptionCheckout(planRecord, open)
  const { plan, sales, unitCny, totalCny, totalLabel } = checkout
  if (!plan) return null
  const hasOnlinePayment = (!!enableEpay || !!enableHupijiao) && unitCny > 0
  const limitReached =
    (purchaseLimit || 0) > 0 && (purchaseCount || 0) >= (purchaseLimit || 0)
  const disabled = limitReached || sales.unavailable || !checkout.valid

  const handleOnlinePayment = async () => {
    if (disabled || submitting.current) return
    submitting.current = true
    setPaying(true)
    try {
      if (enableEpay) {
        const res = await paySubscriptionEpay({
          ...checkout.request,
          expected_price_cny: unitCny,
          payment_method: 'alipay',
        })
        if (res.message !== 'success' || !res.url) {
          handleServerError(res, t('Payment request failed'))
          return
        }
        submitPaymentForm(res.url, res.data || {}, '_self')
        toast.success(t('Payment initiated'))
        onOpenChange(false)
        return
      }
      const res = await paySubscriptionHupijiao({
        ...checkout.request,
        expected_price_cny: unitCny,
      })
      if (res.success && res.data?.pay_url && res.data.trade_no) {
        setHupijiaoPayment({
          order_id: res.data.order_id,
          qrcode_url: res.data.qrcode_url,
          pay_url: res.data.pay_url,
          trade_no: res.data.trade_no,
          amount: totalCny,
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
      submitting.current = false
      setPaying(false)
    }
  }

  return (
    <>
      <Dialog
        open={open && !hupijiaoPayment}
        onOpenChange={(next) => {
          if (!paying) onOpenChange(next)
        }}
        title={
          <>
            <Crown className='text-primary size-5' aria-hidden='true' />
            {t('Purchase Subscription')}
          </>
        }
        titleClassName='flex items-center gap-2'
        contentClassName='max-sm:w-[calc(100vw-1.5rem)] sm:max-w-md'
        bodyClassName='space-y-3.5'
        footer={
          hasOnlinePayment ? (
            <CheckoutConfirmButton
              onClick={() => void handleOnlinePayment()}
              loading={paying}
              disabled={disabled}
              amountLabel={checkout.valid ? totalLabel : undefined}
            />
          ) : undefined
        }
      >
        <SubscriptionOrderSummary
          checkout={checkout}
          paying={paying}
          selectableGroups={selectableGroups}
        />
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
              {t('Purchase limit reached')} ({purchaseCount}/{purchaseLimit})
            </AlertDescription>
          </Alert>
        )}

        {hasOnlinePayment && (
          <div className='space-y-4 border-t pt-4'>
            <CheckoutPaymentMethods
              value='alipay'
              alipayEnabled={hasOnlinePayment}
              chainEnabled={false}
              alipayLabel={hupijiaoPaymentMethodName}
              disabled={paying || disabled}
            />
            <AlipayServiceFee amount={totalCny} />
          </div>
        )}
        {!hasOnlinePayment && (
          <Alert>
            <AlertDescription>
              {t(
                'Online payment is not enabled. Please contact the administrator.'
              )}
            </AlertDescription>
          </Alert>
        )}
      </Dialog>

      <HupijiaoPaymentDialog
        open={hupijiaoPaymentOpen}
        onOpenChange={(o) => {
          setHupijiaoPaymentOpen(o)
          if (!o) {
            setHupijiaoPayment(null)
            onOpenChange(false)
          }
        }}
        payment={hupijiaoPayment}
        amount={hupijiaoPayment?.amount}
        onExpired={() => {
          setHupijiaoPaymentOpen(false)
          setHupijiaoPayment(null)
          toast.error(t('Order expired, please order again'))
        }}
      />
      {hupijiaoPayment && (
        <SubscriptionOrderResult
          key={hupijiaoPayment.trade_no}
          tradeNo={hupijiaoPayment.trade_no}
          qrCheckout
          onPaid={() => setHupijiaoPaymentOpen(false)}
          onClose={() => {
            setHupijiaoPayment(null)
            setHupijiaoPaymentOpen(false)
            if (open) onOpenChange(false)
          }}
        />
      )}
    </>
  )
}
