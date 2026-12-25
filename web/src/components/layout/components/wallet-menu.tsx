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
import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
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
  const returnFocus = useRef<HTMLButtonElement>(null)
  const countId = useId()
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
  const frozenCount = (subscriptions.data?.all_subscriptions ?? []).filter(
    ({ subscription }) => subscription.status === 'frozen'
  ).length
  const frozenOnly = activeCount === 0 && frozenCount > 0
  const showCount = !subscriptions.isError && (activeCount > 0 || frozenOnly)
  const countDescription = frozenOnly
    ? t('{{count}} frozen', { count: frozenCount })
    : t('{{activeCount}} active', {
        activeCount: formatNumber(activeCount, locale),
      })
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
  } else if (frozenOnly) {
    subscriptionContent = (
      <p className='flex items-center gap-1.5 px-3 pb-3 text-xs font-medium text-blue-700 dark:text-blue-300'>
        <Snowflake className='size-3.5' aria-hidden='true' />
        {countDescription}
      </p>
    )
  }

  return (
    <>
      <Popover
        open={open}
        onOpenChange={(nextOpen) => {
          if (nextOpen && subscriptionsOpen) return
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
              className='mr-0.5 h-8 min-w-8 shrink gap-1.5 px-1 text-[11px] tabular-nums min-[25rem]:mr-0 min-[25rem]:px-1.5 min-[25rem]:text-xs md:max-w-52 md:shrink-0 md:px-2.5 md:text-sm'
            />
          }
        >
          <Wallet
            className='text-muted-foreground size-4 shrink-0 min-[23rem]:hidden md:block'
            aria-hidden='true'
          />
          <span className='hidden min-w-0 truncate font-semibold min-[23rem]:block'>
            {totalLabel}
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
          <div className='mx-3 flex items-center justify-between gap-3 rounded-lg bg-blue-50 px-2.5 py-2 text-sm font-semibold text-blue-800 dark:bg-blue-950 dark:text-blue-200'>
            <span className='flex items-center gap-1.5'>
              <Snowflake className='size-4' aria-hidden='true' />
              {t('Freeze cards')}
            </span>
            <span className='text-base font-bold tabular-nums'>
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
              className='-mr-1.5 h-auto min-h-8 shrink gap-0.5 px-1.5 text-xs whitespace-normal text-blue-700 dark:text-blue-300'
              onClick={() => {
                returnFocus.current = triggerRef.current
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
      <Button
        aria-label={t('My Subscriptions')}
        aria-describedby={showCount ? countId : undefined}
        aria-haspopup='dialog'
        aria-expanded={subscriptionsOpen}
        className='relative h-8 gap-1 rounded-lg bg-blue-600 px-1.5 text-xs font-semibold text-white shadow-sm hover:bg-blue-700 min-[22rem]:px-2 sm:gap-1.5 sm:px-3 sm:text-sm'
        onClick={(event) => {
          returnFocus.current = event.currentTarget
          setOpen(false)
          setSubscriptionsOpen(true)
        }}
      >
        <Layers className='hidden size-4 sm:block' aria-hidden='true' />
        <span className='md:hidden'>{t('Plans')}</span>
        <span className='hidden md:inline'>{t('My Subscriptions')}</span>
        {showCount && (
          <>
            <Badge
              aria-hidden='true'
              className='absolute -top-1.5 -right-1.5 hidden h-4 min-w-4 gap-0.5 bg-white px-1 text-[11px] font-bold text-blue-700 tabular-nums ring-1 ring-blue-600 min-[22rem]:inline-flex min-[27rem]:static min-[27rem]:ring-0 sm:h-5 sm:min-w-5 sm:px-1.5 sm:text-xs'
            >
              {frozenOnly && (
                <Snowflake className='hidden sm:block' aria-hidden='true' />
              )}
              {formatNumber(frozenOnly ? frozenCount : activeCount, locale)}
            </Badge>
            <span id={countId} className='sr-only'>
              {countDescription}
            </span>
          </>
        )}
      </Button>
      <MySubscriptionsSheet
        finalFocus={returnFocus}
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
