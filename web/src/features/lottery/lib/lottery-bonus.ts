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
  QueryClient,
  QueryClientContext,
  useQuery,
} from '@tanstack/react-query'
import { useContext } from 'react'

import type {
  LotteryOrderBonusRulesStatus,
  SystemStatus,
} from '@/features/auth/types'
import { ROLE } from '@/lib/roles'
import { readCachedStatus, statusQueryOptions } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

const fallbackQueryClient = new QueryClient({
  defaultOptions: { queries: { enabled: false, retry: false } },
})

function isLotteryVisibleForRole(
  visibility: unknown,
  role: number | undefined
): boolean {
  if (visibility === 'disabled') return false
  if (visibility === 'all_users') return true
  return (role ?? ROLE.GUEST) >= ROLE.ADMIN
}

function getCachedStatus(): SystemStatus | undefined {
  return (readCachedStatus() as SystemStatus | null) ?? undefined
}

export function computeSubscriptionLotteryDraws(
  plan: { lottery_draws?: number; price_cny?: number },
  quantity: number,
  rules?: LotteryOrderBonusRulesStatus,
  effectiveTotalCNY?: number
): number {
  if (!Number.isFinite(quantity) || quantity <= 0) return 0
  const qty = Math.floor(quantity)
  if (qty <= 0) return 0
  const perPlan = Number(plan.lottery_draws ?? 0)
  if (Number.isFinite(perPlan) && perPlan > 0) {
    return Math.floor(perPlan) * qty
  }
  if (!rules?.subscription_enabled) return 0
  const globalDraws = Number(rules.subscription_draws ?? 0)
  if (!Number.isFinite(globalDraws) || globalDraws <= 0) return 0
  const orderCNY =
    effectiveTotalCNY !== undefined
      ? effectiveTotalCNY
      : Number(plan.price_cny ?? 0) * qty
  const minCNY = Number(rules.subscription_min_cny ?? 0)
  if (!Number.isFinite(orderCNY) || orderCNY <= 0 || orderCNY < minCNY) {
    return 0
  }
  return Math.floor(globalDraws)
}

export interface TopupLotteryBonusState {
  enabled: boolean
  minCNY: number
  draws: number
  qualified: boolean
}

export function computeTopupLotteryDraws(
  paidCNY: number,
  rules?: LotteryOrderBonusRulesStatus
): TopupLotteryBonusState {
  const draws = Number(rules?.topup_draws ?? 0)
  if (!rules?.topup_enabled || !Number.isFinite(draws) || draws <= 0) {
    return { enabled: false, minCNY: 0, draws: 0, qualified: false }
  }
  const minCNY = Math.max(0, Number(rules.topup_min_cny ?? 0))
  const amount = Number.isFinite(paidCNY) ? paidCNY : 0
  return {
    enabled: true,
    minCNY,
    draws: Math.floor(draws),
    qualified: amount > 0 && amount >= minCNY,
  }
}

export function useLotteryOrderBonus(): {
  visible: boolean
  rules: LotteryOrderBonusRulesStatus | undefined
} {
  const ctxClient = useContext(QueryClientContext)
  const role = useAuthStore((state) => state.auth.user?.role)
  const { data } = useQuery(
    {
      ...statusQueryOptions,
      placeholderData: ctxClient ? getCachedStatus : undefined,
      enabled: Boolean(ctxClient),
    },
    ctxClient ?? fallbackQueryClient
  )
  const status = (data as SystemStatus | null) ?? null
  return {
    visible: isLotteryVisibleForRole(status?.lottery_visibility, role),
    rules: status?.lottery_order_bonus_rules,
  }
}
