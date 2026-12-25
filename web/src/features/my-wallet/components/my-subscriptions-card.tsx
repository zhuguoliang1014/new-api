import {
  DndContext,
  KeyboardSensor,
  PointerSensor,
  TouchSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import {
  SortableContext,
  arrayMove,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { useMutation } from '@tanstack/react-query'
import { History, Layers, RefreshCw, Snowflake } from 'lucide-react'
import { useCallback, useEffect, useId, useMemo, useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Skeleton } from '@/components/ui/skeleton'
import { TitledCard } from '@/components/ui/titled-card'
import {
  getPublicPlans,
  getSelfSubscriptionFull,
  updateSubscriptionPriorities,
  updateBillingPreference,
  setSubscriptionFrozen,
} from '@/features/subscriptions/api'
import type {
  BillingPreference,
  PlanRecord,
  UserSubscriptionRecord,
  SubscriptionFreezePolicy,
} from '@/features/subscriptions/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import { SubscriptionHistoryDialog } from './subscription-history-dialog'
import { type FreezeMode, SubscriptionRow } from './subscription-row'

interface MySubscriptionsCardProps {
  refreshSignal?: number
  embedded?: boolean
}

export function MySubscriptionsCard({
  refreshSignal,
  embedded = false,
}: MySubscriptionsCardProps = {}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [allSubscriptions, setAllSubscriptions] = useState<
    UserSubscriptionRecord[]
  >([])
  const [activeSubscriptions, setActiveSubscriptions] = useState<
    UserSubscriptionRecord[]
  >([])
  const [activeOrder, setActiveOrder] = useState<number[]>([])
  const [plans, setPlans] = useState<PlanRecord[]>([])
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [billingPreference, setBillingPreference] =
    useState<BillingPreference>('subscription_first')
  const preferenceId = useId()
  const [historyDialogOpen, setHistoryDialogOpen] = useState(false)
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000))
  const [freezeCards, setFreezeCards] = useState<number | null>(null)
  const [confirmFreezeId, setConfirmFreezeId] = useState<number | null>(null)
  const [freezePolicy, setFreezePolicy] = useState<SubscriptionFreezePolicy>()

  useEffect(() => {
    const id = window.setInterval(
      () => setNowSec(Math.floor(Date.now() / 1000)),
      60_000
    )
    return () => window.clearInterval(id)
  }, [])

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(TouchSensor, {
      activationConstraint: { delay: 180, tolerance: 8 },
    }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates })
  )

  const fetchData = useCallback(async () => {
    const [subRes, planRes] = await Promise.all([
      getSelfSubscriptionFull(),
      getPublicPlans(),
    ])
    requireServerSuccess(subRes)
    requireServerSuccess(planRes)
    if (subRes.data) {
      const active = subRes.data.subscriptions || []
      const all = subRes.data.all_subscriptions || []
      const order = [...active]
        .sort((a, b) => {
          const pa = a.subscription.user_priority ?? 0
          const pb = b.subscription.user_priority ?? 0
          if (pb !== pa) return pb - pa
          const endDifference =
            a.subscription.end_time - b.subscription.end_time
          return endDifference || a.subscription.id - b.subscription.id
        })
        .map((item) => item.subscription.id)
      setBillingPreference(
        ['wallet_first', 'wallet_only'].includes(subRes.data.billing_preference)
          ? 'wallet_first'
          : 'subscription_first'
      )
      setActiveSubscriptions(active)
      setAllSubscriptions(all)
      setFreezePolicy(subRes.data.freeze_policy)
      setFreezeCards(subRes.data.freeze_cards ?? 0)
      setActiveOrder(order)
    }
    if (planRes.success) setPlans(planRes.data || [])
  }, [])

  const freezeMutation = useMutation({
    mutationFn: async (input: {
      id: number
      frozen: boolean
      useFreezeCard?: boolean
    }) => {
      const response = await setSubscriptionFrozen(
        input.id,
        input.frozen,
        input.useFreezeCard
      )
      requireServerSuccess(response)
      return { input, subscription: response.data }
    },
    retry: false,
    onSuccess: async (result) => {
      setConfirmFreezeId(null)
      if (result.subscription) {
        const subscription = result.subscription
        setAllSubscriptions((records) =>
          records.map((record) =>
            record.subscription.id === subscription.id
              ? { ...record, subscription }
              : record
          )
        )
        setActiveSubscriptions((records) => {
          const updated = records.filter(
            (record) => record.subscription.id !== subscription.id
          )
          if (subscription.status === 'active') updated.push({ subscription })
          return updated
        })
        setActiveOrder((order) =>
          subscription.status === 'active'
            ? [...new Set([...order, subscription.id])]
            : order.filter((id) => id !== subscription.id)
        )
      }
      toast.success(
        result.input.frozen
          ? t('Subscription frozen')
          : t('Subscription resumed')
      )
      try {
        await fetchData()
      } catch (error) {
        handleServerError(error)
      }
    },
    onError: (error) => handleServerError(error),
  })

  const preferenceMutation = useMutation({
    mutationFn: async (preference: BillingPreference) => {
      const response = await updateBillingPreference(preference)
      requireServerSuccess(response)
      return response.data?.billing_preference ?? preference
    },
    retry: false,
    onSuccess: (preference) => {
      setBillingPreference(preference)
      toast.success(t('Billing preference updated'))
    },
    onError: (error) => handleServerError(error),
  })

  const priorityMutation = useMutation({
    mutationFn: async (input: { order: number[]; previousOrder: number[] }) => {
      const response = await updateSubscriptionPriorities(
        input.order.map((id, index) => ({
          id,
          priority: input.order.length - index,
        }))
      )
      requireServerSuccess(response)
    },
    retry: false,
    onSuccess: (_, input) => {
      setActiveSubscriptions((records) =>
        records.map((record) => ({
          ...record,
          subscription: {
            ...record.subscription,
            user_priority:
              input.order.length - input.order.indexOf(record.subscription.id),
          },
        }))
      )
      toast.success(t('Priority updated'))
    },
    onError: (error, input) => {
      setActiveOrder(input.previousOrder)
      handleServerError(error)
    },
  })
  const saving = priorityMutation.isPending || preferenceMutation.isPending
  const busy = saving || refreshing || freezeMutation.isPending

  const handleFreeze = (id: number, frozen: boolean) => {
    if (busy) return
    if (frozen && freezePolicy?.allowed !== true) {
      setConfirmFreezeId(id)
      return
    }
    freezeMutation.mutate({ id, frozen })
  }

  useEffect(() => {
    const init = async () => {
      setLoading(true)
      try {
        await fetchData()
      } catch (error) {
        handleServerError(error)
      } finally {
        setLoading(false)
      }
    }
    void init()
  }, [fetchData])

  useEffect(() => {
    if (
      refreshSignal === undefined ||
      refreshSignal === 0 ||
      saving ||
      freezeMutation.isPending
    ) {
      return
    }
    void fetchData().catch(handleServerError)
  }, [refreshSignal, fetchData, saving, freezeMutation.isPending])

  const planTitleMap = useMemo(() => {
    return new Map(plans.map((item) => [item.plan.id, item.plan.title]))
  }, [plans])

  const orderedActive = useMemo(() => {
    const map = new Map(
      activeSubscriptions.map((item) => [item.subscription.id, item])
    )
    return activeOrder
      .map((id) => map.get(id))
      .filter(Boolean) as UserSubscriptionRecord[]
  }, [activeOrder, activeSubscriptions])

  const inactive = useMemo(() => {
    const activeIds = new Set(
      activeSubscriptions.map((item) => item.subscription.id)
    )
    return allSubscriptions.filter(
      (item) =>
        !activeIds.has(item.subscription.id) &&
        item.subscription.status !== 'frozen'
    )
  }, [activeSubscriptions, allSubscriptions])

  const frozenSubscriptions = allSubscriptions.filter(
    (item) => item.subscription.status === 'frozen'
  )

  const handleRefresh = async () => {
    setRefreshing(true)
    try {
      await fetchData()
    } catch (error) {
      handleServerError(error)
    } finally {
      setRefreshing(false)
    }
  }

  const saveOrder = (order: number[]) => {
    if (busy || order.every((id, index) => id === activeOrder[index])) return
    const previousOrder = activeOrder
    setActiveOrder(order)
    priorityMutation.mutate({ order, previousOrder })
  }

  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event
    if (!over || active.id === over.id) return
    const oldIndex = activeOrder.indexOf(Number(active.id))
    const newIndex = activeOrder.indexOf(Number(over.id))
    if (oldIndex < 0 || newIndex < 0) return
    saveOrder(arrayMove(activeOrder, oldIndex, newIndex))
  }

  const activeCount = activeSubscriptions.length
  const inactiveCount = inactive.length
  const draggable = activeOrder.length > 1

  if (loading || (freezeCards === null && refreshing)) {
    if (embedded) {
      return <Skeleton className='h-28 w-full shrink-0 rounded-xl' />
    }
    return (
      <TitledCard
        title={t('My Subscriptions')}
        icon={<Layers className='h-4 w-4' aria-hidden='true' />}
      >
        <Skeleton className='h-20 w-full' />
      </TitledCard>
    )
  }

  if (freezeCards === null) {
    return (
      <ErrorState
        title={t('Unable to load subscription details.')}
        onRetry={handleRefresh}
      />
    )
  }

  let freezeMode: FreezeMode = 'unavailable'
  if (freezePolicy?.allowed) freezeMode = 'free'
  else if (freezeCards > 0) freezeMode = 'card'
  const freezeLabels = {
    free: t('Free to freeze today'),
    card: t('1 card per freeze'),
    unavailable: t('No freeze cards available'),
  }

  return (
    <section aria-label={t('My Subscriptions')} className='min-w-0'>
      <TitledCard
        title={embedded ? null : <h3>{t('My Subscriptions')}</h3>}
        className={
          embedded
            ? 'rounded-none border-0 bg-transparent shadow-none ring-0'
            : 'rounded-xl'
        }
        titleClassName='text-sm font-semibold sm:text-sm'
        disableHoverEffect
        headerClassName={embedded ? 'hidden' : 'border-b-0'}
        contentClassName={cn('space-y-5', embedded && 'p-0 sm:p-0')}
      >
        <section
          aria-label={t('Freeze cards')}
          className='flex min-w-0 items-stretch overflow-hidden rounded-xl border border-blue-200 bg-blue-50 dark:border-blue-900 dark:bg-blue-950/60'
        >
          <div className='relative flex w-24 shrink-0 flex-col justify-center gap-1 overflow-hidden bg-blue-700 p-3 text-white sm:w-36 sm:gap-2 sm:p-5'>
            <Snowflake
              aria-hidden='true'
              strokeWidth={1.25}
              className='absolute -right-5 -bottom-4 size-20 -rotate-12 text-white/15 sm:size-24'
            />
            <h3 className='relative flex flex-wrap items-center gap-1.5 text-sm font-semibold break-words'>
              <Snowflake aria-hidden='true' className='size-4 shrink-0' />
              {t('Freeze cards')}
            </h3>
            <div
              aria-live='polite'
              className='relative text-xs font-medium tabular-nums'
            >
              <Trans
                t={t}
                i18nKey='<amount>{{value}}</amount> available'
                values={{ value: formatNumber(freezeCards, locale) }}
                components={{
                  amount: (
                    <strong className='mr-0.5 text-3xl leading-none font-bold break-words sm:text-4xl' />
                  ),
                }}
              />
            </div>
          </div>
          <div className='flex min-w-0 flex-1 flex-col justify-center gap-1 p-3 sm:px-5 sm:py-4'>
            <p className='text-sm font-semibold text-blue-950 dark:text-blue-100'>
              {freezeLabels[freezeMode]}
            </p>
            <p className='text-xs leading-5 text-slate-700 dark:text-slate-300'>
              {freezePolicy && !freezePolicy.calendar_available
                ? t(
                    'The holiday calendar is unavailable. Freezing requires 1 freeze card; resuming remains free.'
                  )
                : t(
                    'Free on mainland China public holidays, including adjusted days off (Beijing time).'
                  )}{' '}
              <span className='sm:block'>
                {t(
                  'Resume anytime. Expiry and quota resets move back by the time frozen.'
                )}
              </span>
            </p>
          </div>
        </section>
        <div className='space-y-2'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <h3 id={preferenceId} className='text-sm font-semibold'>
              {t('Billing preference')}
            </h3>
            <RadioGroup
              aria-labelledby={preferenceId}
              value={billingPreference}
              disabled={busy}
              onValueChange={(value) => {
                if (
                  !busy &&
                  (value === 'subscription_first' ||
                    value === 'wallet_first') &&
                  value !== billingPreference
                ) {
                  preferenceMutation.mutate(value)
                }
              }}
              className='bg-muted grid w-full grid-cols-2 gap-1 rounded-xl p-1 sm:w-auto'
            >
              {(
                [
                  ['subscription_first', t('Subscription first')],
                  ['wallet_first', t('Wallet first')],
                ] as const
              ).map(([value, label]) => (
                <Label
                  key={value}
                  className={cn(
                    'min-h-9 min-w-0 cursor-pointer justify-center gap-2 rounded-lg px-2 py-1.5 text-center text-sm leading-snug break-words sm:px-4',
                    billingPreference === value
                      ? 'bg-background font-semibold text-blue-700 shadow-sm dark:text-blue-300'
                      : 'text-muted-foreground',
                    busy && 'cursor-default opacity-70'
                  )}
                >
                  <RadioGroupItem
                    value={value}
                    className='size-3.5 data-checked:border-blue-600 data-checked:bg-blue-600 dark:data-checked:bg-blue-600'
                  />
                  {label}
                </Label>
              ))}
            </RadioGroup>
          </div>
          <p className='text-muted-foreground text-xs leading-relaxed'>
            {billingPreference === 'wallet_first'
              ? t(
                  'Use wallet balance first, then eligible subscriptions if the balance is insufficient.'
                )
              : t(
                  'Use eligible subscriptions first, then wallet balance if no subscription can cover the request.'
                )}
          </p>
        </div>
        <div className='space-y-3'>
          <div className='flex min-w-0 flex-wrap items-center justify-between gap-2 border-t pt-4'>
            <div className='flex flex-wrap items-center gap-2'>
              {activeCount > 0 && (
                <StatusBadge
                  copyable={false}
                  variant='success'
                  type='text'
                  className='font-semibold text-emerald-800 dark:text-emerald-300'
                  label={t('{{activeCount}} active', {
                    activeCount: formatNumber(activeCount, locale),
                  })}
                />
              )}
              {frozenSubscriptions.length > 0 && (
                <StatusBadge
                  copyable={false}
                  variant='info'
                  type='text'
                  className='font-semibold text-blue-700 dark:text-blue-300'
                  label={t('{{count}} frozen', {
                    count: frozenSubscriptions.length,
                  })}
                />
              )}
            </div>
            <div className='ml-auto flex min-w-0 items-center gap-1'>
              {inactiveCount > 0 && (
                <Button
                  variant='ghost'
                  size='sm'
                  className='h-auto min-h-9 shrink gap-1.5 whitespace-normal'
                  onClick={() => setHistoryDialogOpen(true)}
                >
                  <History className='size-4' aria-hidden='true' />
                  {t('Subscription History')} (
                  {formatNumber(inactiveCount, locale)})
                </Button>
              )}
              <Button
                variant='ghost'
                size='icon'
                className='size-9'
                aria-label={t('Refresh')}
                onClick={handleRefresh}
                disabled={busy}
              >
                <RefreshCw
                  className={cn('size-4', refreshing && 'animate-spin')}
                  aria-hidden='true'
                />
              </Button>
            </div>
          </div>
          <DndContext
            sensors={sensors}
            collisionDetection={closestCenter}
            onDragEnd={handleDragEnd}
          >
            <SortableContext
              items={activeOrder}
              strategy={verticalListSortingStrategy}
            >
              {draggable && (
                <p className='text-muted-foreground mb-3 text-xs leading-relaxed'>
                  {t(
                    'Drag or use the arrows to change the order. Eligible subscriptions are tried from top to bottom.'
                  )}
                </p>
              )}
              <div
                role='list'
                aria-label={t('Subscription deduction order')}
                className='space-y-3'
              >
                {orderedActive.map((record, index) => (
                  <SubscriptionRow
                    key={record.subscription.id}
                    record={record}
                    planTitle={
                      record.plan_title ||
                      planTitleMap.get(record.subscription.plan_id) ||
                      ''
                    }
                    draggable={draggable}
                    order={index + 1}
                    onMove={(offset) =>
                      saveOrder(arrayMove(activeOrder, index, index + offset))
                    }
                    moveUpDisabled={busy || index === 0}
                    moveDownDisabled={busy || index === activeOrder.length - 1}
                    nowSec={nowSec}
                    freezeMode={freezeMode}
                    freezePending={busy}
                    onFreeze={handleFreeze}
                  />
                ))}
              </div>
            </SortableContext>
          </DndContext>
          {frozenSubscriptions.length > 0 && (
            <div role='list' aria-label={t('Frozen')} className='space-y-3'>
              {frozenSubscriptions.map((record) => (
                <SubscriptionRow
                  key={record.subscription.id}
                  record={record}
                  planTitle={
                    record.plan_title ||
                    planTitleMap.get(record.subscription.plan_id) ||
                    ''
                  }
                  draggable={false}
                  nowSec={nowSec}
                  freezeMode='unavailable'
                  freezePending={busy}
                  onFreeze={handleFreeze}
                />
              ))}
            </div>
          )}
          {orderedActive.length === 0 && frozenSubscriptions.length === 0 && (
            <EmptyState
              icon={Layers}
              title={
                allSubscriptions.length > 0
                  ? t('No Active')
                  : t('No subscription records')
              }
              className='min-h-0 py-6'
            />
          )}
        </div>
      </TitledCard>
      <ConfirmDialog
        open={confirmFreezeId !== null}
        onOpenChange={(open) => {
          if (!open && !freezeMutation.isPending) setConfirmFreezeId(null)
        }}
        title={t('Use a freeze card?')}
        desc={t(
          'Freezing this subscription will use 1 freeze card. You have {{count}} remaining. The card will not be returned when you resume.',
          { count: formatNumber(freezeCards, locale) }
        )}
        confirmText={t('Use 1 card and freeze')}
        isLoading={freezeMutation.isPending}
        disabled={busy || freezeCards <= 0}
        handleConfirm={() => {
          if (!busy && confirmFreezeId !== null) {
            freezeMutation.mutate({
              id: confirmFreezeId,
              frozen: true,
              useFreezeCard: true,
            })
          }
        }}
      />
      <SubscriptionHistoryDialog
        open={historyDialogOpen}
        onOpenChange={setHistoryDialogOpen}
      />
    </section>
  )
}
