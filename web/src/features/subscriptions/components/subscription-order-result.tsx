import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Loader2, Snowflake } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import {
  getServerErrorMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'

import { freezeSubscriptionOrder, getSubscriptionOrderStatus } from '../api'
import { isValidSubscriptionQuantity } from '../lib/sales'
import type { PaidSubscriptionOrder } from '../types'
import { SubscriptionQuantity } from './subscription-quantity'

interface ResultProps {
  tradeNo: string
  qrCheckout?: boolean
  onPaid?: () => void
  onClose: () => void
}

// A browser redirect can arrive before the verified webhook. Only the
// authenticated order receipt may identify subscriptions for quick freeze.
export function SubscriptionOrderResult({
  tradeNo,
  qrCheckout,
  onPaid,
  onClose,
}: ResultProps) {
  const { t } = useTranslation()
  const notified = useRef(false)
  const closed = useRef(false)
  const query = useQuery({
    queryKey: ['subscription', 'order', tradeNo],
    queryFn: async () => {
      const response = requireServerSuccess(
        await getSubscriptionOrderStatus(tradeNo)
      )
      if (!response.data) throw new Error(t('Unable to verify payment'))
      return response.data
    },
    retry: 2,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchInterval: (query) => {
      const { data, dataUpdateCount, status } = query.state
      if (data?.paid || (data && data.status !== 'pending')) return false
      if (qrCheckout) return 3000
      if (status === 'error') return false
      // A slow webhook can still confirm this order before its server-side expiry.
      return dataUpdateCount < 20 ? 2500 : 15000
    },
    meta: { errorToast: false },
  })
  const receipt = query.data
  useEffect(() => {
    if (!receipt) return
    if (!receipt.paid) {
      if (receipt.status !== 'pending' && !notified.current) {
        notified.current = true
        toast.error(t('Order closed'))
        onClose()
      }
      return
    }
    if (!notified.current) {
      notified.current = true
      onPaid?.()
      if (!receipt.quick_freeze) {
        toast.success(t('Subscription purchased successfully'))
      }
    }
    if (!receipt.quick_freeze && !closed.current) {
      closed.current = true
      onClose()
    }
  }, [receipt, onClose, onPaid, t])

  if (receipt?.paid && receipt.quick_freeze) {
    return (
      <QuickFreezeDialog
        key={`${receipt.subscription_ids.join(',')}-${receipt.quick_freeze.max_quantity}-${receipt.quick_freeze.use_freeze_card}`}
        receipt={receipt}
        offer={receipt.quick_freeze}
        tradeNo={tradeNo}
        onClose={onClose}
        onRefresh={() => void query.refetch()}
      />
    )
  }
  if (qrCheckout || receipt?.paid) return null
  return (
    <div
      role='status'
      className='bg-muted/50 flex flex-wrap items-center gap-2 rounded-xl border px-3 py-2 text-sm'
    >
      {query.isFetching && (
        <Loader2 className='size-4 animate-spin' aria-hidden='true' />
      )}
      <span className='flex-1'>
        {query.isError
          ? getServerErrorMessage(query.error, t('Unable to verify payment'))
          : t('Waiting for payment confirmation')}
      </span>
      <Button
        variant='outline'
        disabled={query.isFetching}
        onClick={() => void query.refetch()}
      >
        {t('Refresh')}
      </Button>
      <Button variant='ghost' onClick={onClose}>
        {t('Close')}
      </Button>
    </div>
  )
}

function QuickFreezeDialog(props: {
  receipt: PaidSubscriptionOrder
  offer: NonNullable<PaidSubscriptionOrder['quick_freeze']>
  tradeNo: string
  onClose: () => void
  onRefresh: () => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const queryClient = useQueryClient()
  const receipt = props.receipt
  const { max_quantity: max, use_freeze_card: useCard } = props.offer
  const available = receipt.subscription_ids.length
  const [input, setInput] = useState(String(max))
  const quantity = Number(input)
  const valid = isValidSubscriptionQuantity(input, max)
  const freeze = useMutation({
    mutationFn: async () => {
      const ids = receipt.subscription_ids.slice(0, quantity)
      requireServerSuccess(
        await freezeSubscriptionOrder(props.tradeNo, ids, useCard)
      )
    },
    retry: false,
    onSuccess: () => {
      toast.success(t('Subscription frozen'))
      void queryClient.invalidateQueries({
        queryKey: ['wallet', 'subscriptions'],
      })
      props.onClose()
    },
    onError: (error) => {
      handleServerError(error)
      props.onRefresh()
    },
  })
  let action = t('Freeze for free')
  if (useCard) {
    action =
      quantity > 1
        ? t('Use {{count}} cards and freeze', {
            count: formatNumber(quantity, locale),
          })
        : t('Use 1 card and freeze')
  }
  return (
    <ConfirmDialog
      open
      className='data-[size=default]:max-w-[min(27rem,calc(100vw-2rem))] data-[size=default]:sm:max-w-md [&_[data-slot=alert-dialog-footer]_button]:h-10 [&_[data-slot=alert-dialog-header]]:place-items-start'
      onOpenChange={(open) => {
        if (!open && !freeze.isPending) props.onClose()
      }}
      title={
        <span className='flex flex-col items-start gap-3'>
          <span className='flex items-center gap-1.5 text-sm font-medium text-emerald-700 dark:text-emerald-400'>
            <CheckCircle2 aria-hidden='true' className='size-4' />{' '}
            {t('Payment successful')}
          </span>
          <span className='text-xl font-semibold tracking-tight'>
            {t('Freeze now?')}
          </span>
        </span>
      }
      desc={
        <>
          {t('You still have quota on this plan.')}{' '}
          {t(
            'Resume anytime in My Subscriptions. Expiry and quota reset dates shift by the time frozen.'
          )}
        </>
      }
      isLoading={freeze.isPending}
      disabled={!valid}
      cancelBtnText={t('Keep active')}
      confirmText={
        <>
          {freeze.isPending ? (
            <Loader2 className='size-4 animate-spin' aria-hidden='true' />
          ) : (
            <Snowflake className='size-4' aria-hidden='true' />
          )}
          {valid ? action : t('Freeze subscription')}
        </>
      }
      handleConfirm={() => {
        if (valid && !freeze.isPending) freeze.mutate()
      }}
    >
      <div className='space-y-3 text-sm'>
        <div className='rounded-xl border border-sky-200 bg-sky-50/70 p-3.5 dark:border-sky-800 dark:bg-sky-950/35'>
          <div className='flex items-center gap-3'>
            <span className='flex size-10 shrink-0 items-center justify-center rounded-xl border border-sky-200 bg-white text-sky-700 dark:border-sky-800 dark:bg-sky-900 dark:text-sky-200'>
              <Snowflake aria-hidden='true' className='size-5' />
            </span>
            <div className='min-w-0 space-y-1'>
              <p className='font-semibold wrap-anywhere'>
                {receipt.plan_title} × {formatNumber(receipt.quantity, locale)}
              </p>
              <p className='text-xs text-sky-800 dark:text-sky-200'>
                {t('Includes {{count}} freeze cards', {
                  count: formatNumber(receipt.freeze_cards_granted, locale),
                })}
              </p>
            </div>
          </div>
        </div>
        {available > 1 && (
          <SubscriptionQuantity
            label={t('Quantity to freeze')}
            value={input}
            onChange={setInput}
            max={max}
            disabled={freeze.isPending}
            hint={
              valid && quantity < available
                ? t('{{count}} will stay active', {
                    count: formatNumber(available - quantity, locale),
                  })
                : undefined
            }
          />
        )}
        {!useCard && (
          <p className='font-medium text-emerald-700 dark:text-emerald-400'>
            {t('Free to freeze today')}
          </p>
        )}
        {useCard && (
          <div className='text-muted-foreground space-y-1 text-xs leading-relaxed'>
            {!receipt.freeze_policy.calendar_available && (
              <p>
                {t(
                  'The holiday calendar is unavailable. Freezing requires 1 freeze card; resuming remains free.'
                )}
              </p>
            )}
            <p>
              {t(
                'Each freeze costs one card. You have {{count}}. Cards are not returned when you resume.',
                { count: formatNumber(receipt.freeze_cards, locale) }
              )}
            </p>
          </div>
        )}
      </div>
    </ConfirmDialog>
  )
}
