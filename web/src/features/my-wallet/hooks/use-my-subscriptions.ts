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
import { arrayMove } from '@dnd-kit/sortable'
import { useMutation } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  getSelfSubscriptionFull,
  updateSubscriptionPriorities,
  updateBillingPreference,
  setSubscriptionFrozen,
} from '@/features/subscriptions/api'
import {
  compareSubscriptionPriority,
  freezePolicyRefreshDelay,
  getWalletSubscriptionStatus,
} from '@/features/subscriptions/lib/availability'
import type {
  BillingPreference,
  UserSubscriptionRecord,
  SubscriptionFreezePolicy,
} from '@/features/subscriptions/types'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

export type SubscriptionView = 'active' | 'frozen' | 'history'

export function useMySubscriptions() {
  const { t } = useTranslation()
  const [selection, setSelection] = useState<SubscriptionView | null>(null)
  const [allSubscriptions, setAllSubscriptions] = useState<
    UserSubscriptionRecord[]
  >([])
  const [activeSubscriptions, setActiveSubscriptions] = useState<
    UserSubscriptionRecord[]
  >([])
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [billingPreference, setBillingPreference] =
    useState<BillingPreference>('subscription_first')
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

  const fetchData = useCallback(async () => {
    const subRes = await getSelfSubscriptionFull()
    requireServerSuccess(subRes)
    if (subRes.data) {
      const active = subRes.data.subscriptions || []
      const all = subRes.data.all_subscriptions || []
      setBillingPreference(
        ['wallet_first', 'wallet_only'].includes(subRes.data.billing_preference)
          ? 'wallet_first'
          : 'subscription_first'
      )
      setActiveSubscriptions([...active].sort(compareSubscriptionPriority))
      setAllSubscriptions(all)
      setFreezePolicy(subRes.data.freeze_policy)
      setFreezeCards(subRes.data.freeze_cards ?? 0)
    }
  }, [])

  useEffect(() => {
    if (!freezePolicy) return
    const delay = freezePolicyRefreshDelay(freezePolicy)
    if (delay === false) return
    const timer = window.setTimeout(() => {
      setConfirmFreezeId(null)
      // Expire yesterday's offer even when the midnight request fails. The
      // unavailable state schedules a retry, and never disables resuming.
      setFreezePolicy({
        ...freezePolicy,
        allowed: false,
        calendar_available: false,
      })
      void fetchData().catch(handleServerError)
    }, delay)
    return () => window.clearTimeout(timer)
  }, [fetchData, freezePolicy])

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
    onSuccess: (result) => {
      setConfirmFreezeId(null)
      // Stay in the list if there are more plans to freeze. Otherwise show the result.
      if (!result.input.frozen || orderedActive.length === 1) setSelection(null)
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
          if (subscription.status === 'active') {
            const previous = allSubscriptions.find(
              (record) => record.subscription.id === subscription.id
            )
            updated.push({ ...previous, subscription })
            updated.sort(compareSubscriptionPriority)
          }
          return updated
        })
      }
      toast.success(
        result.input.frozen
          ? t('Subscription frozen')
          : t('Subscription resumed')
      )
    },
    onError: (error) => {
      setConfirmFreezeId(null)
      handleServerError(error)
    },
    // A late settlement or a holiday change can invalidate a pending confirmation.
    onSettled: () => fetchData().catch(handleServerError),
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
    mutationFn: async (input: {
      order: UserSubscriptionRecord[]
      previousOrder: UserSubscriptionRecord[]
    }) => {
      const response = await updateSubscriptionPriorities(
        input.order.map(({ subscription }, index) => ({
          id: subscription.id,
          priority: input.order.length - index,
        }))
      )
      requireServerSuccess(response)
    },
    retry: false,
    onSuccess: () => {
      toast.success(t('Priority updated'))
    },
    onError: (error, input) => {
      setActiveSubscriptions(input.previousOrder)
      handleServerError(error)
    },
  })
  const saving = priorityMutation.isPending || preferenceMutation.isPending
  const busy = saving || refreshing || freezeMutation.isPending

  useEffect(() => {
    const init = async () => {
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

  // All reorder controls and requests operate on the same visible rows.
  const orderedActive = activeSubscriptions.filter(
    ({ subscription }) =>
      getWalletSubscriptionStatus(subscription, nowSec) === 'active'
  )
  const activeOrder = orderedActive.map(({ subscription }) => subscription.id)
  const frozenSubscriptions = allSubscriptions.filter(
    ({ subscription }) =>
      getWalletSubscriptionStatus(subscription, nowSec) === 'frozen'
  )
  // The self response includes the full history in the same order as the history endpoint.
  // Derive counts and pages from one snapshot, including immediately after a reset.
  const history = useMemo(
    () =>
      allSubscriptions.filter(({ subscription }) => {
        const status = getWalletSubscriptionStatus(subscription, nowSec)
        return status !== 'active' && status !== 'frozen'
      }),
    [allSubscriptions, nowSec]
  )

  let defaultView: SubscriptionView = 'active'
  if (!orderedActive.length) {
    if (frozenSubscriptions.length) defaultView = 'frozen'
    else if (history.length) defaultView = 'history'
  }
  const selectView = (view: SubscriptionView) => {
    setConfirmFreezeId(null)
    setSelection(view)
  }

  const handleRefresh = async () => {
    setConfirmFreezeId(null)
    setRefreshing(true)
    try {
      await fetchData()
    } catch (error) {
      handleServerError(error)
    } finally {
      setRefreshing(false)
    }
  }

  const moveSubscription = (from: number, to: number) => {
    if (
      busy ||
      from === to ||
      from < 0 ||
      to < 0 ||
      to >= orderedActive.length
    ) {
      return
    }
    setConfirmFreezeId(null)
    const order = arrayMove(orderedActive, from, to)
    setActiveSubscriptions(order)
    priorityMutation.mutate({ order, previousOrder: orderedActive })
  }

  return {
    orderedActive,
    frozenSubscriptions,
    history,
    activeOrder,
    view: selection ?? defaultView,
    selectView,
    loading,
    refreshing,
    busy,
    nowSec,
    handleRefresh,
    moveSubscription,
    billingPreference,
    setPreference: preferenceMutation.mutate,
    freezeCards,
    freezePolicy,
    confirmFreezeId,
    setConfirmFreezeId,
    updateFreeze: freezeMutation.mutate,
  }
}
