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
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import {
  ArrowDownUp,
  History,
  Layers,
  RefreshCw,
  Snowflake,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { useMySubscriptions } from '../hooks/use-my-subscriptions'
import { SubscriptionControls } from './subscription-controls'
import { SubscriptionHistory } from './subscription-history'
import { type FreezeMode, SubscriptionRow } from './subscription-row'

export function MySubscriptionsCard() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const manager = useMySubscriptions()
  const {
    orderedActive,
    frozenSubscriptions,
    history,
    activeOrder,
    nowSec,
    freezeCards,
    freezePolicy,
    busy,
    view,
    updateFreeze,
  } = manager
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(TouchSensor, {
      activationConstraint: { delay: 180, tolerance: 8 },
    }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates })
  )

  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event
    if (!over || active.id === over.id) return
    const oldIndex = activeOrder.indexOf(Number(active.id))
    const newIndex = activeOrder.indexOf(Number(over.id))
    manager.moveSubscription(oldIndex, newIndex)
  }

  if (manager.loading || (freezeCards === null && manager.refreshing)) {
    return (
      <div className='flex flex-col gap-4 p-4 sm:p-6'>
        <Skeleton className='h-9 w-2/3' />
        <Skeleton className='h-44 w-full rounded-xl' />
        <Skeleton className='h-44 w-full rounded-xl' />
      </div>
    )
  }
  if (freezeCards === null) {
    return (
      <ErrorState
        title={t('Unable to load subscription details.')}
        onRetry={manager.handleRefresh}
      />
    )
  }

  let freezeMode: FreezeMode = 'unavailable'
  if (freezePolicy?.allowed) freezeMode = 'free'
  else if (freezeCards > 0) freezeMode = 'card'

  const tabs = [
    { value: 'active', label: t('Available'), count: orderedActive.length },
    { value: 'frozen', label: t('Frozen'), count: frozenSubscriptions.length },
    {
      value: 'history',
      label: t('Subscription History'),
      count: history.length,
    },
  ] as const
  const draggable = activeOrder.length > 1
  const empty =
    !orderedActive.length && !frozenSubscriptions.length && !history.length
  const rows = view === 'frozen' ? frozenSubscriptions : orderedActive
  const list = (
    <div
      role='list'
      aria-label={
        view === 'frozen' ? t('Frozen') : t('Subscription deduction order')
      }
      className='flex flex-col gap-3'
    >
      {rows.map((record, index) => (
        <SubscriptionRow
          key={record.subscription.id}
          record={record}
          order={view === 'active' && draggable ? index + 1 : undefined}
          onMove={(offset) => manager.moveSubscription(index, index + offset)}
          moveDownDisabled={index === activeOrder.length - 1}
          nowSec={nowSec}
          freezeMode={freezeMode}
          freezeCards={freezeCards}
          busy={busy}
          confirming={manager.confirmFreezeId === record.subscription.id}
          onConfirmChange={manager.setConfirmFreezeId}
          onFreeze={updateFreeze}
        />
      ))}
    </div>
  )

  return (
    <section
      aria-label={t('My Subscriptions')}
      className='flex min-h-0 min-w-0 flex-1 flex-col'
    >
      <Tabs
        value={view}
        onValueChange={(value) => {
          if (value === 'active' || value === 'frozen' || value === 'history') {
            manager.selectView(value)
          }
        }}
        className='min-h-0 flex-1 gap-0'
      >
        <div className='flex shrink-0 items-center justify-between gap-1 border-b px-4 pt-2 sm:px-6'>
          <TabsList
            variant='line'
            aria-label={t('My Subscriptions')}
            className='min-w-0 flex-1 justify-start gap-2 p-0 group-data-horizontal/tabs:h-auto min-[360px]:gap-4 sm:gap-7'
          >
            {tabs.map((tab) => (
              <TabsTrigger
                key={tab.value}
                value={tab.value}
                aria-label={`${tab.label} ${formatNumber(tab.count, locale)}`}
                className='text-muted-foreground data-active:text-foreground after:bg-primary h-auto min-h-12 min-w-0 flex-initial flex-wrap gap-1 px-0 py-2 text-xs whitespace-normal group-data-horizontal/tabs:after:-bottom-px data-active:font-semibold min-[360px]:text-sm sm:gap-2 sm:text-sm'
              >
                {tab.value === 'history' ? (
                  <>
                    <span className='sm:hidden'>{t('History')}</span>
                    <span className='hidden sm:inline'>{tab.label}</span>
                  </>
                ) : (
                  tab.label
                )}

                <span
                  className={cn(
                    'min-w-5 rounded-md px-1 text-center text-xs leading-5 font-medium tabular-nums',
                    view === tab.value
                      ? 'bg-primary/10 text-secondary-foreground'
                      : 'bg-muted text-muted-foreground'
                  )}
                >
                  {formatNumber(tab.count, locale)}
                </span>
              </TabsTrigger>
            ))}
          </TabsList>
          <Button
            variant='ghost'
            size='icon-lg'
            aria-label={t('Refresh')}
            onClick={manager.handleRefresh}
            disabled={busy}
          >
            <RefreshCw
              className={cn(
                'text-muted-foreground',
                manager.refreshing && 'animate-spin'
              )}
              aria-hidden='true'
            />
          </Button>
        </div>
        <TabsContent
          value='active'
          className='bg-muted/30 min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5'
        >
          {draggable && (
            <div className='mb-3 flex flex-wrap items-center justify-between gap-x-3 gap-y-1'>
              <h3 className='flex items-center gap-2 text-sm font-medium'>
                <ArrowDownUp
                  aria-hidden='true'
                  className='text-muted-foreground size-4'
                />
                {t('Subscription deduction order')}
              </h3>
              <span className='text-muted-foreground text-xs leading-5'>
                {t('Drag or use the arrows to reorder.')}
              </span>
            </div>
          )}
          {!orderedActive.length ? (
            <EmptyState
              icon={Layers}
              title={
                empty
                  ? t('No subscription records')
                  : t('No available subscriptions')
              }
            />
          ) : (
            <DndContext
              sensors={sensors}
              collisionDetection={closestCenter}
              onDragEnd={handleDragEnd}
            >
              <SortableContext
                items={activeOrder}
                strategy={verticalListSortingStrategy}
              >
                {list}
              </SortableContext>
            </DndContext>
          )}
        </TabsContent>
        <TabsContent
          value='frozen'
          className='bg-muted/30 min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5'
        >
          {frozenSubscriptions.length ? (
            <>
              <p className='text-muted-foreground mb-3 flex items-start gap-2 text-xs leading-5'>
                <Snowflake
                  aria-hidden='true'
                  className='mt-0.5 size-4 shrink-0'
                />
                {t(
                  'Resume anytime. Expiry and quota resets move back by the time frozen.'
                )}
              </p>
              {list}
            </>
          ) : (
            <EmptyState icon={Snowflake} title={t('No frozen subscriptions')} />
          )}
        </TabsContent>
        <TabsContent
          value='history'
          className='flex min-h-0 flex-col overflow-y-auto'
        >
          {history.length ? (
            <SubscriptionHistory
              records={history}
              nowSec={nowSec}
              busy={busy}
              onResume={(id) => updateFreeze({ id, frozen: false })}
            />
          ) : (
            <EmptyState icon={History} title={t('No subscription history')} />
          )}
        </TabsContent>
      </Tabs>
      <SubscriptionControls
        preference={manager.billingPreference}
        onChange={manager.setPreference}
        disabled={busy}
        cards={freezeCards}
        mode={freezeMode}
        policy={freezePolicy}
      />
    </section>
  )
}
