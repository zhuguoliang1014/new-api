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
import { CheckCircle2, Clock3 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { buttonVariants } from '@/components/ui/button'
import { formatTimestampToDate } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getUSDTTransactionURL, isCheckoutURL } from '../lib/usdt'
import type { USDTOrder, USDTNetwork } from '../types'
import { USDTCreditDetails } from './usdt-credit-details'

export function USDTRechargeCard(props: {
  order: USDTOrder
  networks: USDTNetwork[]
  preview: boolean
}) {
  const { t } = useTranslation()
  const [now, setNow] = useState(() => Math.floor(Date.now() / 1000))
  const expiry = props.order.expires_at
  const pending = props.order.status === 'pending'
  const remaining = Math.max(0, expiry - now)
  const expired =
    props.order.status === 'expired' || (pending && remaining === 0)
  const canPay =
    pending &&
    !expired &&
    !props.order.review_required &&
    props.order.asset === 'USDT' &&
    props.order.network !== 'trc20' &&
    !props.preview &&
    isCheckoutURL(props.order.pay_url)
  const hash = props.order.review_tx || props.order.tx_hash
  const successful = props.order.status === 'success'
  const asset = props.order.asset ?? 'USDT'
  const network = props.order.network ?? 'bep20'
  const networkLabel = props.networks.find((n) => n.id === network)
  const timeLabel = `${Math.floor(remaining / 60)
    .toString()
    .padStart(2, '0')}:${(remaining % 60).toString().padStart(2, '0')}`
  useEffect(() => {
    if (!pending) return
    const update = () => setNow(Math.floor(Date.now() / 1000))
    update()
    const timer = window.setInterval(update, 1000)
    window.addEventListener('focus', update)
    return () => {
      window.clearInterval(timer)
      window.removeEventListener('focus', update)
    }
  }, [pending, expiry])
  let statusLabel = t('Awaiting payment')
  if (successful) statusLabel = t('Payment successful')
  else if (props.order.status === 'canceled') statusLabel = t('Cancelled')
  else if (props.order.status === 'failed') statusLabel = t('Failed')
  else if (expired) statusLabel = t('Order expired, please order again')
  return (
    <div className='space-y-4'>
      <section
        aria-label={t('Payment details')}
        className='overflow-hidden rounded-md border'
      >
        <div className='bg-muted/25 flex items-center justify-between gap-3 border-b px-4 py-2.5 text-xs'>
          <span className='font-medium'>
            {asset}{' '}
            <span className='text-muted-foreground font-normal'>
              · {networkLabel?.name ?? network} (
              {networkLabel?.label ?? network})
            </span>
          </span>
          <span
            role='status'
            className={cn(
              'flex shrink-0 items-center gap-1.5',
              successful ? 'text-success' : 'text-muted-foreground'
            )}
          >
            {successful && (
              <CheckCircle2 className='size-3.5' aria-hidden='true' />
            )}
            {statusLabel}
          </span>
        </div>
        <div className='flex flex-wrap items-center justify-between gap-2 px-4'>
          {pending && !props.order.review_required && (
            <div
              className={cn(
                'my-3 flex w-full items-center justify-between rounded-md px-3 py-2',
                remaining <= 300
                  ? 'border-destructive/20 bg-destructive/5 text-destructive'
                  : 'bg-muted/30'
              )}
            >
              <p className='flex items-center justify-end gap-1.5 text-[11px]'>
                <Clock3 className='size-3' aria-hidden='true' />
                {t('Time remaining')}
              </p>
              <p
                role='timer'
                aria-label={t('Time remaining')}
                aria-live='off'
                className='mt-1 font-mono text-2xl font-semibold tabular-nums'
              >
                {timeLabel}
              </p>
            </div>
          )}
        </div>
        <dl className='grid grid-cols-[1fr_auto] gap-2 border-t p-4 text-xs'>
          <USDTCreditDetails credit={props.order} />
        </dl>
      </section>
      {canPay && (
        <>
          <a
            className={cn(buttonVariants(), 'w-full')}
            href={props.order.pay_url}
            target='_blank'
            rel='noopener noreferrer'
          >
            {t('Pay now')}
          </a>
          <p className='text-muted-foreground border-t pt-3 text-[11px] leading-5'>
            {t(
              'Pay before {{time}}. The order updates automatically after chain confirmation.',
              { time: formatTimestampToDate(expiry) }
            )}
          </p>
        </>
      )}
      {props.order.review_required && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t(
              'A crypto transfer needs review. Contact support with the order number and transaction hash.'
            )}
          </AlertDescription>
        </Alert>
      )}
      {hash && (
        <a
          className='text-primary text-xs underline'
          href={getUSDTTransactionURL(network, hash)}
          target='_blank'
          rel='noreferrer'
        >
          {t('View transaction')}
        </a>
      )}
      {expired && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t('Order expired. Do not transfer funds to this order.')}
          </AlertDescription>
        </Alert>
      )}
      {props.order.status === 'canceled' && (
        <Alert variant='destructive'>
          <AlertDescription>
            {t('Order cancelled. Do not transfer funds to this order.')}
          </AlertDescription>
        </Alert>
      )}
      <div className='text-muted-foreground flex min-w-0 items-start gap-3 text-[10px]'>
        <span className='shrink-0'>{t('Order ID')}</span>
        <span className='min-w-0 font-mono break-all'>
          {props.order.trade_no}
        </span>
      </div>
    </div>
  )
}
