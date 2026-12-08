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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowRight,
  CircleAlert,
  Clock3,
  ExternalLink,
  Loader2,
  RefreshCw,
  ShieldCheck,
} from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Skeleton } from '@/components/ui/skeleton'
import { api } from '@/lib/api'
import { formatTimestampToDate } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  USDT_PREVIEW_NETWORKS,
  USDT_PREVIEW_INFO,
  createUSDTPreviewOrder,
} from '../lib/usdt-preview'
import type { ApiResponse } from '../types'
import { USDTCreditDetails } from './usdt-credit-details'
import { USDTDepositAddress } from './usdt-deposit-address'

interface USDTOrder {
  trade_no: string
  address: string
  amount: string
  credit_usd: string
  status: 'pending' | 'success' | 'expired' | 'canceled'
  expires_at: number
  tx_hash: string
  review_required: boolean
  review_tx: string
}

interface USDTRechargeInfo {
  enabled: boolean
  rate: string
  min: number
  max: number
  order: USDTOrder | null
  usdt_cny?: string
  cny_per_credit?: string
  quote_source?: string
  quote_updated_at?: number
  rate_error?: boolean
}

export function USDTRechargeCard({
  userId,
  refreshBalance,
  preview: previewRequested = false,
}: {
  userId: number
  preview?: boolean
  refreshBalance: () => Promise<void>
}) {
  const { t } = useTranslation()
  const preview =
    import.meta.env.DEV &&
    ['localhost', '127.0.0.1', '[::1]'].includes(window.location.hostname) &&
    previewRequested
  const [previewNetwork, setPreviewNetwork] = useState('bep20')
  const network =
    USDT_PREVIEW_NETWORKS.find(
      (item) => item.id === (preview ? previewNetwork : 'bep20')
    ) ?? USDT_PREVIEW_NETWORKS[0]
  const inputId = useId()
  const [amount, setAmount] = useState(preview ? '25' : '')
  const refreshedOrder = useRef('')
  const queryClient = useQueryClient()
  const queryKey = preview
    ? (['wallet-usdt-preview', userId, network.id] as const)
    : (['wallet-usdt-recharge', userId] as const)
  const marketQuote = useQuery({
    queryKey: ['wallet-usdt-preview-quote', userId],
    enabled: preview,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<
        ApiResponse<Omit<USDTRechargeInfo, 'enabled' | 'min' | 'max' | 'order'>>
      >('/api/user/topup/usdt/quote', { signal, disableDuplicate: true })
      if (
        !data.success ||
        !data.data ||
        !Number.isFinite(Number(data.data.rate)) ||
        !(Number(data.data.rate) > 0)
      ) {
        throw new Error('Could not load USDT exchange rate')
      }
      return data.data
    },
    staleTime: 60_000,
    refetchInterval: 60_000,
  })
  const info = useQuery<USDTRechargeInfo>({
    queryKey,
    queryFn: async ({ signal }) => {
      if (preview) return USDT_PREVIEW_INFO
      const { data } = await api.get<ApiResponse<USDTRechargeInfo>>(
        '/api/user/topup/usdt',
        { signal, disableDuplicate: true }
      )
      if (!data.success || !data.data) {
        throw new Error('Could not load USDT recharge')
      }
      return data.data
    },
    refetchOnMount: preview ? false : 'always',
    refetchOnWindowFocus: preview ? false : 'always',
    refetchInterval: (query) => {
      if (preview) return false
      if (query.state.data && !query.state.data.enabled) return 10_000
      const order = query.state.data?.order
      return order?.status === 'pending' ? 5000 : 30_000
    },
  })
  const createOrder = useMutation({
    mutationFn: async () => {
      if (preview) {
        return createUSDTPreviewOrder(amount, network, quote?.rate ?? '0')
      }
      const { data } = await api.post<ApiResponse<USDTOrder>>(
        '/api/user/topup/usdt',
        { amount }
      )
      if (!data.success || !data.data) {
        throw new Error('USDT recharge is unavailable')
      }
      return data.data
    },
    onSuccess: async (order) => {
      await queryClient.cancelQueries({ queryKey })
      queryClient.setQueryData<USDTRechargeInfo>(queryKey, (current) =>
        current ? { ...current, order } : current
      )
      setAmount('')
    },
  })
  const order = info.data?.order
  const paidTrade = order?.status === 'success' ? order.trade_no : ''
  useEffect(() => {
    if (preview || !paidTrade || refreshedOrder.current === paidTrade) return
    refreshedOrder.current = paidTrade
    void refreshBalance()
  }, [paidTrade, refreshBalance, preview])

  const quote =
    preview && info.data
      ? {
          ...info.data,
          ...marketQuote.data,
          enabled: !!marketQuote.data && !marketQuote.isError,
        }
      : info.data
  const quoteError = preview ? marketQuote.isError : !!quote?.rate_error
  const quoteFetching = preview ? marketQuote.isFetching : info.isFetching
  const validAmount =
    !!quote?.enabled &&
    Number(amount) >= quote.min &&
    Number(amount) <= quote.max &&
    /^\d+(?:\.\d{1,2})?$/.test(amount)
  const pending = order?.status === 'pending' && !info.isError
  let estimate = null
  if (pending) {
    estimate = Number(order.credit_usd)
  } else if (validAmount) {
    estimate = Number(amount) * Number(quote.rate)
  }

  let unavailableMessage = t('USDT recharge is unavailable')
  if (quoteError) unavailableMessage = t('Could not load USDT exchange rate')
  else if (preview && marketQuote.isPending) {
    unavailableMessage = t('Loading...')
  }
  let displayRate = quote?.enabled ? Number(quote.rate) : null
  if (pending && Number(order.amount) > 0) {
    displayRate = Number(order.credit_usd) / Number(order.amount)
  }

  return (
    <div className='min-w-0 space-y-3'>
      {preview && (
        <Alert>
          <AlertDescription className='flex flex-wrap items-center justify-between gap-2'>
            <span>
              {t(
                'Local payment preview. Networks, addresses and payment results are simulated. Do not transfer funds.'
              )}
            </span>
            <Button
              size='sm'
              variant='outline'
              onClick={() => {
                queryClient.setQueryData(queryKey, {
                  ...USDT_PREVIEW_INFO,
                  order: null,
                })
                setAmount('25')
              }}
            >
              {t('Restart preview')}
            </Button>
          </AlertDescription>
        </Alert>
      )}

      <div className='grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(230px,0.46fr)]'>
        <section
          aria-label={t('USDT recharge')}
          className='bg-card text-card-foreground min-w-0 rounded-lg border p-4'
        >
          <header className='mb-4 flex flex-wrap items-center justify-between gap-3'>
            <h2 className='flex items-center gap-2 text-sm font-semibold'>
              <span className='text-muted-foreground font-mono text-xs font-normal'>
                01
              </span>
              {t('Transfer network')}
            </h2>
            <Button
              size='sm'
              variant='outline'
              disabled={quoteFetching}
              onClick={() => {
                if (preview) void marketQuote.refetch()
                else void info.refetch()
              }}
            >
              <RefreshCw
                className={cn('size-3.5', quoteFetching && 'animate-spin')}
                aria-hidden='true'
              />
              {t('Refresh network status')}
            </Button>
          </header>
          <RadioGroup
            aria-label={t('Transfer network')}
            value={network.id}
            onValueChange={(value) => {
              setPreviewNetwork(value as string)
              setAmount('25')
            }}
            disabled={pending || createOrder.isPending}
            className='grid grid-cols-1 gap-2 sm:grid-cols-3'
          >
            {(preview ? USDT_PREVIEW_NETWORKS : [USDT_PREVIEW_NETWORKS[0]]).map(
              (item) => (
                <label
                  key={item.id}
                  className={cn(
                    'flex min-w-0 cursor-pointer flex-col gap-2 rounded-md border p-3',
                    network.id === item.id && 'border-primary bg-primary/5'
                  )}
                >
                  <span className='flex min-w-0 items-center justify-between gap-2'>
                    <span className='text-xs font-medium'>{item.name}</span>
                    <RadioGroupItem
                      value={item.id}
                      aria-label={`${item.name} ${item.label}`}
                    />
                  </span>
                  <span className='flex flex-wrap items-center justify-between gap-1 text-[11px]'>
                    <span className='text-muted-foreground'>{item.label}</span>
                    <span className='text-primary'>
                      {preview ? t('Local preview') : t('Chain confirmation')}
                    </span>
                  </span>
                </label>
              )
            )}
          </RadioGroup>
          <Alert className='bg-muted/30 mt-3'>
            <ShieldCheck className='size-4' aria-hidden='true' />
            <AlertDescription className='text-muted-foreground text-xs leading-5'>
              {t(
                'Balance is credited after chain confirmation. Use only the selected network and token.'
              )}
            </AlertDescription>
          </Alert>
          <div className='mt-4 flex items-center gap-2'>
            <span className='border-primary/25 bg-primary/5 text-primary rounded-md border px-3 py-1.5 text-xs font-medium'>
              USDT
            </span>
          </div>
          <div className='mt-4 space-y-4 border-t pt-4'>
            {info.isPending && (
              <Skeleton aria-label={t('Loading...')} className='h-32 w-full' />
            )}
            {info.isError && (
              <Alert variant='destructive'>
                <AlertDescription className='flex flex-wrap items-center gap-2'>
                  {t('Could not load USDT recharge')}
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => void info.refetch()}
                  >
                    <RefreshCw aria-hidden='true' />
                    {t('Retry')}
                  </Button>
                </AlertDescription>
              </Alert>
            )}
            {order?.review_required && (
              <Alert variant='destructive'>
                <CircleAlert aria-hidden='true' />
                <AlertDescription>
                  {t(
                    'A USDT transfer needs review. Contact support with the order number and transaction hash.'
                  )}
                  {order.review_tx && (
                    <a
                      className='underline'
                      href={`https://bscscan.com/tx/${order.review_tx}`}
                      target='_blank'
                      rel='noreferrer'
                    >
                      {t('View transaction on BscScan')}
                    </a>
                  )}
                </AlertDescription>
              </Alert>
            )}
            {pending ? (
              <>
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <h3 className='text-base font-semibold'>
                    <span className='text-muted-foreground mr-2 font-mono text-xs font-normal'>
                      02
                    </span>
                    {t('USDT deposit address')}
                  </h3>
                  <span
                    role='status'
                    className='inline-flex items-center gap-1.5 rounded-full bg-amber-500/10 px-2.5 py-1 text-xs font-medium text-amber-800 dark:text-amber-300'
                  >
                    <Clock3 className='size-3' aria-hidden='true' />
                    {t('Awaiting payment')}
                  </span>
                </div>
                <USDTDepositAddress
                  address={order.address}
                  amount={order.amount}
                  network={`${network.name} (${network.label})`}
                  preview={preview}
                />
                <p className='sr-only'>
                  {preview
                    ? t('Preview payment: {{amount}} USDT on {{network}}.', {
                        amount: order.amount,
                        network: network.label,
                      })
                    : t(
                        'Send exactly {{amount}} USDT on BNB Smart Chain (BEP20).',
                        { amount: order.amount }
                      )}
                </p>
                {preview && (
                  <Button
                    variant='outline'
                    className='w-full'
                    onClick={() =>
                      queryClient.setQueryData<USDTRechargeInfo>(
                        queryKey,
                        (current) =>
                          current?.order
                            ? {
                                ...current,
                                order: { ...current.order, status: 'success' },
                              }
                            : current
                      )
                    }
                  >
                    {t('Simulate payment confirmation')}
                  </Button>
                )}
                <div className='text-muted-foreground space-y-1 border-t pt-3 text-xs leading-relaxed'>
                  <p className='font-mono break-all'>{order.trade_no}</p>
                  <p>
                    {t(
                      'Pay before {{time}}. Balance is credited after chain confirmation.',
                      { time: formatTimestampToDate(order.expires_at) }
                    )}
                  </p>
                </div>
              </>
            ) : (
              <>
                {order && order.status !== 'pending' && (
                  <div
                    role='status'
                    className='bg-muted/50 space-y-1 rounded-lg p-3 text-sm'
                  >
                    <p className='font-medium'>
                      {order.status === 'success'
                        ? t('USDT recharge completed')
                        : t(
                            'USDT order closed. Create a new order before sending.'
                          )}
                    </p>
                    <p className='text-muted-foreground font-mono text-xs break-all'>
                      {order.trade_no}
                    </p>
                    {order.tx_hash && (
                      <a
                        className='inline-flex items-center gap-1 underline'
                        href={`https://bscscan.com/tx/${order.tx_hash}`}
                        target='_blank'
                        rel='noreferrer'
                      >
                        {t('View transaction on BscScan')}
                        <ExternalLink className='size-3' aria-hidden='true' />
                      </a>
                    )}
                  </div>
                )}
                {preview && quote?.enabled && !info.isError && (
                  <div className='space-y-4'>
                    <h3 className='text-sm font-semibold'>
                      <span className='text-muted-foreground mr-2 font-mono text-xs font-normal'>
                        02
                      </span>
                      {t('USDT deposit address')}
                    </h3>
                    <USDTDepositAddress
                      address={network.address}
                      network={`${network.name} (${network.label})`}
                      preview
                    />
                  </div>
                )}
                {quote?.enabled && !info.isError && (
                  <form
                    className='space-y-3 border-t pt-4'
                    onSubmit={(event) => {
                      event.preventDefault()
                      if (validAmount && !createOrder.isPending) {
                        createOrder.mutate()
                      }
                    }}
                  >
                    <Label className='text-xs font-medium' htmlFor={inputId}>
                      {t('USDT amount')}
                    </Label>
                    <div className='border-input bg-background focus-within:ring-ring/40 flex items-center gap-3 rounded-md border px-4 focus-within:ring-2'>
                      <Input
                        className='h-12 min-w-0 flex-1 rounded-none border-0 bg-transparent! p-0 font-mono text-2xl font-semibold tracking-tight tabular-nums shadow-none focus-visible:ring-0 md:text-2xl'
                        type='number'
                        inputMode='decimal'
                        id={inputId}
                        min={quote.min}
                        max={quote.max}
                        step='0.01'
                        placeholder='0.00'
                        required
                        value={amount}
                        onChange={(e) => setAmount(e.target.value)}
                      />
                      <span className='text-muted-foreground font-mono text-sm font-medium'>
                        USDT
                      </span>
                    </div>
                    <div className='flex flex-wrap gap-2'>
                      {[10, 25, 50, 100]
                        .filter((n) => n >= quote.min && n <= quote.max)
                        .map((n) => (
                          <Button
                            type='button'
                            size='sm'
                            variant='outline'
                            key={n}
                            aria-pressed={Number(amount) === n}
                            className={cn(
                              'h-8 min-w-14 rounded-lg font-mono tabular-nums',
                              Number(amount) === n &&
                                'border-primary bg-primary/5 text-primary hover:bg-primary/5 dark:border-primary dark:bg-primary/10 dark:text-primary dark:hover:bg-primary/10'
                            )}
                            onClick={() => setAmount(String(n))}
                          >
                            {n}
                          </Button>
                        ))}
                    </div>
                    <Button
                      type='submit'
                      disabled={createOrder.isPending || !validAmount}
                      className='h-10 w-full gap-2'
                    >
                      {t('Create recharge order')}
                      {createOrder.isPending ? (
                        <Loader2
                          className='size-4 animate-spin'
                          aria-hidden='true'
                        />
                      ) : (
                        <ArrowRight aria-hidden='true' />
                      )}
                    </Button>
                    {createOrder.isError && (
                      <p role='alert' className='text-destructive text-sm'>
                        {t('USDT recharge is unavailable')}
                      </p>
                    )}
                  </form>
                )}
                {quote && !quote.enabled && !info.isError && (
                  <div className='flex flex-wrap items-center gap-2'>
                    <p className='text-muted-foreground text-sm'>
                      {unavailableMessage}
                    </p>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => {
                        if (preview) void marketQuote.refetch()
                        else void info.refetch()
                      }}
                    >
                      {t('Retry')}
                    </Button>
                    {import.meta.env.DEV &&
                      ['localhost', '127.0.0.1', '[::1]'].includes(
                        window.location.hostname
                      ) && (
                        <Button
                          size='sm'
                          variant='outline'
                          onClick={() => {
                            const url = new URL(window.location.href)
                            url.searchParams.set('tab', 'usdt')
                            url.searchParams.set('demo', 'usdt')
                            window.location.assign(url.href)
                          }}
                        >
                          {t('Open local payment preview')}
                        </Button>
                      )}
                  </div>
                )}
              </>
            )}
          </div>
        </section>
        <USDTCreditDetails
          rate={displayRate}
          min={quote?.min}
          max={quote?.max}
          estimate={estimate}
          updatedAt={
            quote?.quote_updated_at
              ? quote.quote_updated_at * 1000
              : info.dataUpdatedAt
          }
          locked={pending}
          cnyRate={quote?.usdt_cny}
          cnyPerCredit={quote?.cny_per_credit}
          source={quote?.quote_source}
          quoteError={quoteError}
          preview={preview}
        />
      </div>
    </div>
  )
}
