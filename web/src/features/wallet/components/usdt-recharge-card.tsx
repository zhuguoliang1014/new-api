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
import {
  ArrowRight,
  CircleAlert,
  Clock3,
  ExternalLink,
  Loader2,
  RefreshCw,
  ShieldCheck,
} from 'lucide-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { formatTimestampToDate } from '@/lib/format'
import { cn } from '@/lib/utils'

import { useCryptoRecharge } from '../hooks/use-crypto-recharge'
import { getUSDTTransactionURL } from '../lib/usdt'
import { getCryptoPreviewAddress } from '../lib/usdt-preview'
import type { CryptoAssetId, USDTNetworkId } from '../types'
import { USDTCreditDetails } from './usdt-credit-details'
import { USDTDepositAddress } from './usdt-deposit-address'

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
  const inputId = useId()
  const recharge = useCryptoRecharge({ userId, preview, refreshBalance })
  const {
    info,
    network,
    networks,
    assets,
    asset,
    selection,
    amount,
    createOrder,
    order,
    pending,
    validAmount,
    quoteError,
    estimate,
    displayRate,
    precision,
    min,
    max,
  } = recharge
  const quote = info.data
  const symbol = asset?.symbol ?? selection.asset
  const quoteFetching = info.isFetching
  const unavailableMessage = quoteError
    ? t('Could not load exchange rate')
    : t('Crypto recharge is unavailable')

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
              onClick={() => recharge.setPreviewStatus('restart')}
            >
              {t('Restart preview')}
            </Button>
          </AlertDescription>
        </Alert>
      )}

      <div className='grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(230px,0.46fr)]'>
        <section
          aria-label={t('Crypto recharge')}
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
                void info.refetch()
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
            onValueChange={(value) =>
              recharge.selectNetwork(value as USDTNetworkId)
            }
            disabled={createOrder.isPending}
            className={cn(
              'grid grid-cols-1 gap-2 sm:grid-cols-3',
              networks.some((item) => item.id === 'trc20' && item.enabled) &&
                'lg:grid-cols-4'
            )}
          >
            {networks
              .filter(
                (item) =>
                  item.id !== 'trc20' ||
                  item.enabled ||
                  selection.network === 'trc20'
              )
              .map((item) => (
                <label
                  key={item.id}
                  className={cn(
                    'flex min-w-0 cursor-pointer flex-col gap-2 rounded-md border p-3',
                    network.id === item.id && 'border-primary bg-primary/5',
                    !item.enabled && 'cursor-not-allowed opacity-50'
                  )}
                >
                  <span className='flex min-w-0 items-center justify-between gap-2'>
                    <span className='text-xs font-medium'>{item.name}</span>
                    <RadioGroupItem
                      value={item.id}
                      disabled={!item.enabled}
                      aria-label={`${item.name} ${item.label}`}
                    />
                  </span>
                  <span className='flex flex-wrap items-center justify-between gap-1 text-[11px]'>
                    <span className='text-muted-foreground'>{item.label}</span>
                    <span className='text-primary'>
                      {!item.enabled && t('Not configured')}
                      {preview && item.enabled && t('Local preview')}
                    </span>
                  </span>
                </label>
              ))}
          </RadioGroup>
          <Alert className='bg-muted/30 mt-3'>
            <ShieldCheck className='size-4' aria-hidden='true' />
            <AlertDescription className='text-muted-foreground text-xs leading-5'>
              {t(
                'Balance is credited after chain confirmation. Use only the selected network and token.'
              )}
            </AlertDescription>
          </Alert>
          <Tabs
            value={selection.asset}
            onValueChange={(value) =>
              recharge.selectAsset(value as CryptoAssetId)
            }
            className='mt-4'
          >
            <TabsList
              aria-label={t('Currency')}
              className='h-auto! min-h-9 w-full justify-start'
            >
              {assets.map((item) => (
                <TabsTrigger
                  key={item.id}
                  value={item.id}
                  disabled={
                    !item.enabled ||
                    info.isPlaceholderData ||
                    createOrder.isPending
                  }
                  className='min-h-8 px-3'
                >
                  {item.symbol}
                  {!item.enabled && (
                    <span className='text-muted-foreground text-[11px]'>
                      {t('Not configured')}
                    </span>
                  )}
                </TabsTrigger>
              ))}
            </TabsList>
            <TabsContent value={selection.asset}>
              <div className='mt-4 space-y-4 border-t pt-4'>
                {(info.isPending || info.isPlaceholderData) && (
                  <Skeleton
                    aria-label={t('Loading...')}
                    className='h-32 w-full'
                  />
                )}
                {info.isError && (
                  <Alert variant='destructive'>
                    <AlertDescription className='flex flex-wrap items-center gap-2'>
                      {t('Could not load crypto recharge')}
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
                        'A crypto transfer needs review. Contact support with the order number and transaction hash.'
                      )}
                      {order.review_tx && (
                        <a
                          className='underline'
                          href={getUSDTTransactionURL(
                            order.network ?? 'bep20',
                            order.review_tx
                          )}
                          target='_blank'
                          rel='noreferrer'
                        >
                          {t('View transaction')}
                        </a>
                      )}
                    </AlertDescription>
                  </Alert>
                )}
                {pending && order ? (
                  <>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <h3 className='text-base font-semibold'>
                        <span className='text-muted-foreground mr-2 font-mono text-xs font-normal'>
                          02
                        </span>
                        {t('{{asset}} deposit address', { asset: symbol })}
                      </h3>
                      <span
                        role='status'
                        className='inline-flex items-center gap-1.5 rounded-full bg-amber-500/10 px-2.5 py-1 text-xs font-medium text-amber-800 dark:text-amber-300'
                      >
                        <Clock3 className='size-3' aria-hidden='true' />
                        {t('Awaiting payment')}
                      </span>
                    </div>
                    {order.address && (
                      <USDTDepositAddress
                        address={order.address}
                        amount={order.amount}
                        asset={symbol}
                        network={`${network.name} (${network.label})`}
                        preview={preview}
                      />
                    )}
                    <p className='sr-only'>
                      {preview
                        ? t(
                            'Preview payment: {{amount}} {{asset}} on {{network}}.',
                            {
                              amount: order.amount,
                              asset: symbol,
                              network: network.label,
                            }
                          )
                        : t(
                            'Send exactly {{amount}} {{asset}} on {{network}}.',
                            {
                              amount: order.amount,
                              asset: symbol,
                              network: `${network.name} (${network.label})`,
                            }
                          )}
                    </p>
                    {preview && (
                      <Button
                        variant='outline'
                        className='w-full'
                        onClick={() => recharge.setPreviewStatus('success')}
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
                            ? t('Crypto recharge completed')
                            : t(
                                'Crypto order closed. Create a new order before sending.'
                              )}
                        </p>
                        <p className='text-muted-foreground font-mono text-xs break-all'>
                          {order.trade_no}
                        </p>
                        {order.tx_hash && (
                          <a
                            className='inline-flex items-center gap-1 underline'
                            href={getUSDTTransactionURL(
                              order.network ?? 'bep20',
                              order.tx_hash
                            )}
                            target='_blank'
                            rel='noreferrer'
                          >
                            {t('View transaction')}
                            <ExternalLink
                              className='size-3'
                              aria-hidden='true'
                            />
                          </a>
                        )}
                      </div>
                    )}
                    {preview &&
                      quote?.enabled &&
                      !info.isError &&
                      !info.isPlaceholderData && (
                        <USDTDepositAddress
                          address={getCryptoPreviewAddress(selection.network)}
                          asset={symbol}
                          network={`${network.name} (${network.label})`}
                          preview
                        />
                      )}
                    {quote?.enabled &&
                      network.enabled &&
                      asset?.enabled &&
                      !info.isError &&
                      !info.isPlaceholderData && (
                        <form
                          className='space-y-3 border-t pt-4'
                          onSubmit={(event) => {
                            event.preventDefault()
                            if (validAmount && !createOrder.isPending) {
                              createOrder.mutate({
                                amount,
                                network: selection.network,
                                asset: selection.asset,
                              })
                            }
                          }}
                        >
                          <p className='text-muted-foreground text-xs'>
                            {t(
                              'Create a recharge order to get a deposit address.'
                            )}
                          </p>
                          <Label
                            className='text-xs font-medium'
                            htmlFor={inputId}
                          >
                            {t('{{asset}} amount', { asset: symbol })}
                          </Label>
                          <div className='border-input bg-background focus-within:ring-ring/40 flex items-center gap-3 rounded-md border px-4 focus-within:ring-2'>
                            <Input
                              className='h-12 min-w-0 flex-1 rounded-none border-0 bg-transparent! p-0 font-mono text-2xl font-semibold tracking-tight tabular-nums shadow-none focus-visible:ring-0 md:text-2xl'
                              type='number'
                              inputMode='decimal'
                              id={inputId}
                              min={min}
                              max={max}
                              step={(10 ** -precision).toFixed(precision)}
                              placeholder={(0).toFixed(precision)}
                              required
                              value={amount}
                              onChange={(e) =>
                                recharge.setAmount(e.target.value)
                              }
                            />
                            <span className='text-muted-foreground font-mono text-sm font-medium'>
                              {symbol}
                            </span>
                          </div>
                          <div className='flex flex-wrap gap-2'>
                            {[10, 25, 50, 100]
                              .filter(
                                (n) =>
                                  min !== undefined &&
                                  max !== undefined &&
                                  n >= min &&
                                  n <= max
                              )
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
                                  onClick={() => recharge.setAmount(String(n))}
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
                            <p
                              role='alert'
                              className='text-destructive text-sm'
                            >
                              {t('Crypto recharge is unavailable')}
                            </p>
                          )}
                        </form>
                      )}
                    {quote &&
                      (!quote.enabled || !asset?.enabled) &&
                      !info.isError &&
                      !info.isPlaceholderData && (
                        <div className='flex flex-wrap items-center gap-2'>
                          <p className='text-muted-foreground text-sm'>
                            {unavailableMessage}
                          </p>
                          <Button
                            size='sm'
                            variant='outline'
                            onClick={() => {
                              void info.refetch()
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
            </TabsContent>
          </Tabs>
        </section>
        <USDTCreditDetails
          asset={symbol}
          precision={precision}
          rate={displayRate}
          min={min}
          max={max}
          estimate={estimate}
          updatedAt={
            quote?.quote_updated_at
              ? quote.quote_updated_at * 1000
              : info.dataUpdatedAt
          }
          locked={pending}
          cnyRate={
            quote?.asset_cny ??
            (selection.asset === 'USDT' ? quote?.usdt_cny : undefined)
          }
          cnyPerCredit={quote?.cny_per_credit}
          source={quote?.quote_source}
          quoteError={quoteError}
          preview={preview}
        />
      </div>
    </div>
  )
}
