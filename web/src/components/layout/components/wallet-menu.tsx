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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, Layers, Snowflake, Wallet } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Skeleton } from '@/components/ui/skeleton'
import { MySubscriptionsSheet } from '@/features/my-wallet/components/my-subscriptions-sheet'
import { getSelfSubscriptionFull } from '@/features/subscriptions/api'
import { useIsSidebarModuleVisible } from '@/hooks/use-sidebar-config'
import { toIntlLocale } from '@/i18n/languages'
import { getSelf } from '@/lib/api'
import { formatNumber, formatQuota } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore, type AuthUser } from '@/stores/auth-store'

import { WalletSubscriptionList } from './wallet-subscription-list'

export function WalletMenu() {
  const user = useAuthStore((state) => state.auth.user)
  const visible = useIsSidebarModuleVisible('/wallet')
  if (!visible || !user) return null
  return <WalletBalancePopover key={user.id} user={user} />
}

function WalletBalancePopover(props: { user: AuthUser }) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [subscriptionsOpen, setSubscriptionsOpen] = useState(false)
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000))
  useEffect(() => {
    const timer = window.setInterval(
      () => setNowSec(Math.floor(Date.now() / 1000)),
      30_000
    )
    return () => window.clearInterval(timer)
  }, [])
  const triggerRef = useRef<HTMLButtonElement>(null)
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const summary = useQuery({
    queryKey: ['wallet', 'summary', props.user.id],
    queryFn: async () => requireServerSuccess(await getSelf()).data as AuthUser,
    staleTime: 30_000,
    refetchInterval: open ? 30_000 : false,
  })
  const subscriptions = useQuery({
    queryKey: ['wallet', 'subscriptions', props.user.id],
    queryFn: async () =>
      requireServerSuccess(await getSelfSubscriptionFull()).data,
    staleTime: 30_000,
    refetchInterval: open ? 30_000 : 60_000,
  })
  const user = summary.data
  const total = user?.quota
  const activeSubscriptions = (subscriptions.data?.subscriptions ?? [])
    .filter(
      ({ subscription }) =>
        subscription.status === 'active' && subscription.end_time > nowSec
    )
    .sort(
      (a, b) =>
        (b.subscription.user_priority ?? 0) -
          (a.subscription.user_priority ?? 0) ||
        a.subscription.end_time - b.subscription.end_time ||
        a.subscription.id - b.subscription.id
    )
  const activeCount = activeSubscriptions.length
  const totalLabel = total === undefined ? '—' : formatQuota(total)

  let subscriptionContent = (
    <WalletSubscriptionList records={activeSubscriptions} />
  )
  if (subscriptions.isPending) {
    subscriptionContent = (
      <div className='flex flex-col gap-2 px-3 pb-3'>
        <Skeleton className='h-4 w-40' />
        <Skeleton className='h-1 w-full' />
      </div>
    )
  } else if (subscriptions.isError) {
    subscriptionContent = (
      <div className='flex items-center justify-between gap-2 px-3 pb-3'>
        <p role='status' className='text-destructive text-xs'>
          {t('Unable to load subscription details.')}
        </p>
        <Button
          size='sm'
          variant='ghost'
          onClick={() => void subscriptions.refetch()}
        >
          {t('Retry')}
        </Button>
      </div>
    )
  }

  return (
    <>
      <Popover
        open={open}
        onOpenChange={(nextOpen) => {
          setOpen(nextOpen)
          if (nextOpen) {
            setNowSec(Math.floor(Date.now() / 1000))
            void summary.refetch()
            void subscriptions.refetch()
          }
        }}
      >
        <PopoverTrigger
          openOnHover
          delay={120}
          closeDelay={180}
          render={
            <Button
              ref={triggerRef}
              variant='outline'
              aria-label={t('Balance details')}
              className='h-8 max-w-40 min-w-0 shrink gap-2 rounded-md px-2 text-xs font-medium tabular-nums sm:max-w-64 sm:shrink-0 sm:px-3 sm:text-sm'
            />
          }
        >
          <Wallet
            className='text-muted-foreground hidden size-4 shrink-0 sm:block'
            aria-hidden='true'
          />
          <span className='min-w-0 truncate font-semibold sm:shrink-0'>
            {totalLabel}
          </span>
          <span aria-hidden='true' className='bg-border h-3.5 w-px shrink-0' />
          <span className='text-muted-foreground min-w-0 truncate'>
            {subscriptions.data && !subscriptions.isError
              ? t('{{count}} subscriptions', { count: activeCount })
              : '—'}
          </span>
        </PopoverTrigger>
        <PopoverContent
          align='end'
          sideOffset={10}
          className='max-h-[calc(100vh-5rem)] w-[320px] max-w-[calc(100vw-1.5rem)] gap-0 overflow-y-auto rounded-xl p-0 shadow-lg'
        >
          <PopoverTitle className='sr-only'>
            {t('Available Balance')}
          </PopoverTitle>
          <div className='px-3 pt-3 pb-2.5'>
            <div className='mb-2 flex items-baseline justify-between gap-3'>
              <span className='text-muted-foreground text-xs'>
                {t('Available Balance')}
              </span>
              <span className='text-lg font-semibold tracking-tight tabular-nums'>
                {totalLabel}
              </span>
            </div>
            {summary.isError && (
              <p role='status' className='text-destructive mb-2 text-xs'>
                {t('Unable to refresh balance.')}
              </p>
            )}
            <dl className='grid grid-cols-[1fr_auto] gap-x-4 gap-y-1.5 text-[11px] tabular-nums'>
              <dt className='text-muted-foreground'>{t('Account balance')}</dt>
              <dd className='text-right'>
                {user
                  ? formatQuota(user.balance_quota ?? user.quota ?? 0)
                  : '—'}
              </dd>
              <dt className='text-muted-foreground'>{t('Gift balance')}</dt>
              <dd className='text-right'>
                {user ? formatQuota(user.gift_quota ?? 0) : '—'}
              </dd>
            </dl>
          </div>
          <div className='bg-muted/25 flex items-center justify-between border-y px-3 py-2 text-[11px]'>
            <span className='text-muted-foreground flex items-center gap-1.5'>
              <Snowflake className='size-3.5' aria-hidden='true' />
              {t('Freeze cards')}
            </span>
            <span className='font-medium tabular-nums'>
              {subscriptions.data && !subscriptions.isError
                ? formatNumber(subscriptions.data.freeze_cards ?? 0, locale)
                : '—'}
            </span>
          </div>
          <div className='flex items-center justify-between gap-2 px-3 py-2.5'>
            <span className='flex items-center gap-1.5 text-xs font-medium'>
              <Layers
                className='text-muted-foreground size-3.5'
                aria-hidden='true'
              />
              {t('My Subscriptions')}
            </span>
            <Button
              variant='ghost'
              size='sm'
              aria-label={t('My Subscriptions')}
              className='text-muted-foreground -mr-1.5 h-6 gap-0.5 px-1.5 text-[11px] font-normal'
              onClick={() => {
                setOpen(false)
                setSubscriptionsOpen(true)
              }}
            >
              {t('Manage Subscriptions')}
              <ChevronRight className='size-3.5' aria-hidden='true' />
            </Button>
          </div>
          {subscriptionContent}
        </PopoverContent>
      </Popover>
      <MySubscriptionsSheet
        finalFocus={triggerRef}
        activeCount={activeCount}
        open={subscriptionsOpen}
        onOpenChange={setSubscriptionsOpen}
        hideTrigger
        onClose={() => {
          void queryClient.invalidateQueries({
            queryKey: ['wallet', 'subscriptions', props.user.id],
          })
        }}
      />
    </>
  )
}
