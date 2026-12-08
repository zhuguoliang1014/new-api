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
import { useMutation, useQuery } from '@tanstack/react-query'
import { CheckCircle2, Clock3, TriangleAlert } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { api } from '@/lib/api'
import { formatTimestampToDate } from '@/lib/format'
import {
  createServerError,
  getServerErrorMessage,
} from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import { useChainCheckoutQuote } from '../hooks/use-chain-checkout-quote'
import { getUSDTNetworks } from '../lib/usdt'
import type {
  ApiResponse,
  CryptoAssetId,
  USDTNetworkId,
  USDTOrder,
  USDTNetwork,
  USDTRechargeInfo,
  ChainNetworkHealth,
} from '../types'
import { USDTDepositAddress } from './usdt-deposit-address'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  creditAmount?: number
  planId?: number
  expectedPriceCNY?: number
  onPaid?: () => void
  preview?: boolean
}

export function ChainPaymentDialog(props: Props) {
  const { t } = useTranslation()
  const onPaidRef = useRef(props.onPaid)
  onPaidRef.current = props.onPaid
  const [network, setNetwork] = useState<USDTNetworkId>('bep20')
  const [asset, setAsset] = useState<CryptoAssetId>('USDT')
  const [order, setOrder] = useState<USDTOrder | null>(null)
  const paid = useRef('')
  const preview =
    !!props.preview &&
    import.meta.env.DEV &&
    ['localhost', '127.0.0.1', '[::1]'].includes(window.location.hostname)
  const request = {
    network,
    asset,
    ...(props.planId
      ? { plan_id: props.planId, expected_price_cny: props.expectedPriceCNY }
      : { credit_amount: String(props.creditAmount ?? 0) }),
  }
  const info = useQuery({
    queryKey: ['merchant-payment-info', network, asset],
    enabled: props.open,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<ApiResponse<USDTRechargeInfo>>(
        `/api/user/topup/usdt?network=${network}&asset=${asset}`,
        { signal, disableDuplicate: true }
      )
      if (!data.success || !data.data) {
        throw createServerError(data, 'USDT recharge is unavailable')
      }
      return data.data
    },
  })
  const quote = useChainCheckoutQuote(
    {
      network,
      asset,
      planId: props.planId,
      expectedPriceCNY: props.expectedPriceCNY,
      creditAmount: props.creditAmount,
    },
    props.open && !order
  )
  const create = useMutation<USDTOrder>({
    mutationFn: async () => {
      if (preview) {
        return {
          trade_no: `LOCAL-PREVIEW-${Date.now()}`,
          network,
          asset,
          address: '0x0000000000000000000000000000000000000000',
          address_scope: 'merchant' as const,
          amount: quote.data?.base_amount ?? '0',
          base_amount: quote.data?.base_amount ?? '0',
          plan_id: props.planId,
          adjustment_amount: '0',
          credit_usd: quote.data?.credit_usd ?? '0',
          status: 'pending' as const,
          expires_at: Math.floor(Date.now() / 1000) + 1800,
          tx_hash: '',
          review_required: false,
          review_tx: '',
        }
      }
      const { data } = await api.post<ApiResponse<USDTOrder>>(
        '/api/user/chain-payment',
        request
      )
      if (!data.success || !data.data) {
        throw createServerError(data, 'USDT recharge is unavailable')
      }
      const result = data.data
      if (
        (result.network ?? 'bep20') !== network ||
        (result.asset ?? 'USDT') !== asset ||
        (result.plan_id ?? 0) !== (props.planId ?? 0)
      ) {
        throw new Error('Could not load crypto recharge')
      }
      return result
    },
    onSuccess: (result) => setOrder(result),
  })
  const poll = useQuery<USDTOrder>({
    queryKey: ['merchant-payment-order', order?.trade_no],
    enabled: props.open && !!order && !preview,
    refetchInterval: (q) =>
      q.state.data && q.state.data.status !== 'pending' ? false : 5000,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<ApiResponse<USDTOrder>>(
        `/api/user/chain-payment/${encodeURIComponent(order?.trade_no ?? '')}`,
        { signal, disableDuplicate: true }
      )
      if (!data.success || !data.data) {
        throw new Error('Could not load crypto recharge')
      }
      return data.data
    },
  })
  const current = poll.data ?? order
  useEffect(() => {
    if (current?.status === 'success' && paid.current !== current.trade_no) {
      paid.current = current.trade_no
      onPaidRef.current?.()
    }
  }, [current?.status, current?.trade_no])
  const onOpenChange = (open: boolean) => {
    props.onOpenChange(open)
    if (!open) {
      setOrder(null)
      create.reset()
    }
  }
  const health = useQuery<ChainNetworkHealth[]>({
    queryKey: ['merchant-payment-network-health'],
    enabled: false,
    retry: false,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<
        ApiResponse<{ networks: ChainNetworkHealth[] }>
      >('/api/user/topup/usdt/network-status', {
        signal,
        disableDuplicate: true,
      })
      if (!data.success || !Array.isArray(data.data?.networks)) {
        throw new Error('Could not check network status')
      }
      return data.data.networks
    },
  })
  const networks = getUSDTNetworks(info.data).filter(
    (n) => n.id !== 'trc20' || n.enabled
  )
  return (
    <Dialog
      open={props.open}
      onOpenChange={onOpenChange}
      title={t('U payment')}
      contentClassName='sm:max-w-[620px]'
      titleClassName='text-base'
      bodyClassName='min-w-0'
    >
      <div className='space-y-4'>
        {preview && (
          <Alert>
            <AlertDescription>
              {t(
                'Local payment preview. Networks, addresses and payment results are simulated. Do not transfer funds.'
              )}
            </AlertDescription>
          </Alert>
        )}
        {!order && (
          <>
            <div className='flex items-center justify-between gap-2'>
              <Label>{t('Transfer network')}</Label>
              <Button
                size='sm'
                variant='outline'
                disabled={health.isFetching}
                onClick={() => void health.refetch()}
              >
                {health.isFetching
                  ? t('Loading...')
                  : t('Refresh network status')}
              </Button>
            </div>
            <RadioGroup
              value={network}
              onValueChange={(value) => setNetwork(value as USDTNetworkId)}
              disabled={create.isPending}
              className='grid grid-cols-3 gap-2'
              aria-label={t('Transfer network')}
            >
              {networks.map((n) => (
                <Label
                  key={n.id}
                  className='flex items-center gap-2 rounded-md border p-3'
                >
                  <RadioGroupItem
                    value={n.id}
                    disabled={
                      !n.enabled ||
                      health.data?.find((h) => h.id === n.id)
                        ?.accepting_orders === false
                    }
                    aria-label={`${n.name} ${n.label}`}
                  />
                  <span className='text-xs'>
                    {n.name}
                    <span className='text-muted-foreground block'>
                      {n.label}
                    </span>
                    <span className='text-muted-foreground block text-[10px]'>
                      {health.data?.find((h) => h.id === n.id)?.status ===
                        'healthy' && t('Node available')}
                      {health.data?.find((h) => h.id === n.id)?.status ===
                        'rpc_unavailable' && t('Node unavailable')}
                      {health.data?.find((h) => h.id === n.id)?.status ===
                        'paused' && t('Recharge paused')}
                    </span>
                  </span>
                </Label>
              ))}
            </RadioGroup>
            {health.isError && (
              <p className='text-destructive text-xs' role='alert'>
                {t('Could not check network status')}
              </p>
            )}
            {!!health.data?.length && (
              <p className='text-muted-foreground text-[11px]'>
                {t('Last checked: {{time}}', {
                  time: formatTimestampToDate(health.data[0].checked_at),
                })}
                {' · '}
                {t('Results are cached for 30 seconds.')}
              </p>
            )}
            <RadioGroup
              value={asset}
              onValueChange={(value) => setAsset(value as CryptoAssetId)}
              disabled={create.isPending}
              className='grid grid-cols-2 gap-2'
              aria-label={t('Currency')}
            >
              {(['USDT', 'USDC'] as const).map((symbol) => (
                <Label
                  key={symbol}
                  className='flex items-center gap-2 rounded-md border p-3'
                >
                  <RadioGroupItem
                    value={symbol}
                    disabled={network === 'trc20' && symbol === 'USDC'}
                    aria-label={symbol}
                  />
                  {symbol}
                </Label>
              ))}
            </RadioGroup>
            <div className='flex justify-between border-y py-3 text-sm'>
              <span>{t('Payment amount')}</span>
              <strong>
                {quote.data ? `${quote.data.base_amount} ${asset}` : '—'}
              </strong>
            </div>
            {quote.data?.market?.asset_cny && (
              <p className='text-muted-foreground text-[11px]'>
                {t('Exchange rate')}: 1 {asset} = ¥{quote.data.market.asset_cny}
                {quote.data.market.quote_source &&
                  ` · ${quote.data.market.quote_source}`}
                {!!quote.data.market.quote_updated_at &&
                  ` · ${formatTimestampToDate(quote.data.market.quote_updated_at)}`}
              </p>
            )}
            <Button
              className='w-full'
              onClick={() => create.mutate()}
              disabled={
                create.isPending ||
                !quote.data ||
                quote.isError ||
                quote.isFetching ||
                !info.data?.enabled ||
                health.data?.find((h) => h.id === network)?.accepting_orders ===
                  false
              }
            >
              {create.isPending ? t('Loading...') : t('Create recharge order')}
            </Button>
          </>
        )}
        {current && (
          <ChainOrderPayment
            order={current}
            networks={networks}
            preview={preview}
          />
        )}
        {(info.isError || quote.isError || create.isError) && (
          <p role='alert' className='text-destructive text-xs'>
            {getServerErrorMessage(
              create.error ?? quote.error ?? info.error,
              t('USDT recharge is unavailable')
            )}
          </p>
        )}
        {info.data && !info.data.enabled && !order && (
          <p role='status' className='text-muted-foreground text-xs'>
            {t('Recharge paused')}
          </p>
        )}
      </div>
    </Dialog>
  )
}

function ChainOrderPayment(props: {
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
  const canPay = pending && !expired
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
  else if (!canPay) statusLabel = t('Order expired, please order again')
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
        <div className='flex flex-wrap items-start justify-between gap-x-6 gap-y-4 p-4'>
          <div className='min-w-0'>
            <p className='text-muted-foreground text-xs'>
              {t('Payment amount')}
            </p>
            <div className='mt-2 flex flex-wrap items-center gap-2'>
              <p className='flex items-baseline gap-2 tabular-nums'>
                <strong
                  className={cn(
                    'text-4xl font-semibold tracking-tight sm:text-[42px]',
                    canPay && 'text-primary'
                  )}
                >
                  {props.order.amount}
                </strong>
                <span className='text-sm font-medium'>{asset}</span>
              </p>
              {canPay && (
                <CopyButton
                  value={props.order.amount}
                  aria-label={t('Copy exact amount')}
                  tooltip={t('Copy exact amount')}
                  variant='outline'
                  className='size-8 rounded-md'
                  notify
                />
              )}
            </div>
          </div>
          {pending && (
            <div
              className={cn(
                'rounded-md border px-3 py-2 text-right',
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
      </section>
      {canPay && (
        <>
          <Alert className='rounded-md border-amber-200 bg-amber-50 px-3 py-2.5 text-amber-950 dark:border-amber-900 dark:bg-amber-950/30 dark:text-amber-100'>
            <TriangleAlert className='size-4' aria-hidden='true' />
            <div className='text-xs font-semibold'>
              {t('Transfer the exact amount')}
            </div>
            <AlertDescription className='text-xs leading-5 text-inherit'>
              {t(
                'Send exactly {{amount}} {{asset}}, including every decimal digit. A different amount cannot be matched automatically.',
                { amount: props.order.amount, asset }
              )}
            </AlertDescription>
          </Alert>
          <USDTDepositAddress
            address={props.order.address}
            asset={asset}
            network={networkLabel?.label ?? network}
            preview={props.preview}
            addressScope='merchant'
            compact
          />
          <p className='text-muted-foreground border-t pt-3 text-[11px] leading-5'>
            {t(
              'Pay before {{time}}. The order updates automatically after chain confirmation.',
              { time: formatTimestampToDate(expiry) }
            )}
          </p>
        </>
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
