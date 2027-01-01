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
import type {
  LotteryDrawRecord,
  LotteryOpenStatus,
  LotteryPrizeCategory,
  LotteryPrizeType,
  LotteryTierConfig,
  LotteryVisibility,
} from '@/features/lottery/types'

export interface LotteryOrderBonusRules {
  topup_enabled: boolean
  topup_min_cny: number
  topup_draws: number
  subscription_enabled: boolean
  subscription_min_cny: number
  subscription_draws: number
  bonus_expire_days: number
}

export interface LotteryConfigView {
  visibility: LotteryVisibility
  draw_start_hour: number
  draw_start_minute: number
  pool_ratio: number
  min_pool_quota: number
  max_pool_quota: number
  allow_subsidy: boolean
  max_subsidy_quota: number
  exclude_user_ids: number[]
  effective_mode: 'NEXT_DAY' | 'REMAINING_STOCK'
  base_win_rate: number
  tier_bonus_step: number
  max_win_rate: number
  min_win_rate_ratio: number
  draw_count_bonus_step: number
  fixed_win_decay_step: number
  dynamic_win_decay_step: number
  miss_bonus_from_floor: boolean
  dynamic_win_limit_daily: number
  daily_win_limit: number
  tiers: LotteryTierConfig[]
  order_bonus_rules: LotteryOrderBonusRules
  updated_at?: number
  updated_by?: number
}

export interface LotteryPrize {
  id: number
  category: LotteryPrizeCategory
  prize_type: LotteryPrizeType
  sku_code: string
  name: string
  plan_id: number
  face_value_quota: number
  cost_value_quota: number
  max_quantity: number
  min_quantity: number
  budget_ratio: number
  weight: number
  is_active: boolean
  sort_order: number
  min_yesterday_cash_quota: number
  exclude_bonus_draw: boolean
  release_schedule_json?: string
  created_at?: number
  updated_at?: number
}

export interface LotteryPrizePayload {
  category: LotteryPrizeCategory
  prize_type: LotteryPrizeType
  sku_code: string
  name: string
  plan_id: number
  face_value_quota: number
  cost_value_quota: number
  max_quantity: number
  min_quantity: number
  budget_ratio: number
  weight: number
  is_active: boolean
  sort_order: number
  min_yesterday_cash_quota: number
  exclude_bonus_draw: boolean
  release_schedule_json?: string
  confirm_below_face_value?: boolean
}

export interface LotteryPlanRef {
  id: number
  title: string
  price_cny: number
  suggested_cost_quota: number
  enabled: boolean
}

export interface LotteryDailyPool {
  id: number
  period_date: string
  yesterday_net_cash_quota: number
  pool_ratio: number
  initial_pool_quota: number
  clamped_pool_quota: number
  carryover_in_quota: number
  total_budget_quota: number
  subsidy_used_quota: number
  allocated_quota: number
  next_carryover_quota: number
  has_dynamic_prizes: boolean
  banner_notice: string
  status: string
  generated_at: number
}

export interface AdminPoolItemDistribution {
  id: number
  pool_id: number
  period_date: string
  prize_id: number
  category: LotteryPrizeCategory
  prize_type: LotteryPrizeType
  sku_code: string
  name: string
  plan_id: number
  face_value_quota: number
  cost_value_quota: number
  total_qty: number
  remaining_qty: number
  issued_qty: number
  weight: number
  is_highlight: boolean
  allocation_reason: string
  sort_order: number
  min_yesterday_cash_quota: number
  exclude_bonus_draw: boolean
  total_cost_quota: number
  issued_cost_quota: number
  remaining_cost_quota: number
  budget_share_pct: number
  active_weight_share_pct: number
  status: 'available' | 'sold_out' | 'expired'
}

export interface AdminPoolDetailResponse {
  pool: LotteryDailyPool | null
  notes: string[]
  items: AdminPoolItemDistribution[]
  budget_plus_subsidy: number
  issued_fixed_quota: number
  issued_dynamic_quota: number
  remaining_or_expired_quota: number
  next_carryover_quota: number
  reconciliation_diff: number
  total_draws: number
  total_wins: number
  open_status: LotteryOpenStatus
  opens_at_unix: number
  can_regenerate: boolean
  can_replenish?: boolean
  is_exhausted?: boolean
}

export interface PlannedPoolItem {
  prize_id: number
  category: LotteryPrizeCategory
  prize_type: LotteryPrizeType
  sku_code: string
  name: string
  plan_id: number
  face_value_quota: number
  cost_value_quota: number
  total_qty: number
  weight: number
  is_highlight: boolean
  allocation_reason: string
  sort_order: number
  min_yesterday_cash_quota: number
  exclude_bonus_draw: boolean
}

export interface PoolSimulationResult {
  period_date: string
  yesterday_net_cash_quota: number
  pool_ratio: number
  initial_pool_quota: number
  clamped_pool_quota: number
  carryover_in_quota: number
  total_budget_quota: number
  subsidy_used_quota: number
  allocated_quota: number
  next_carryover_quota: number
  has_dynamic_prizes: boolean
  banner_notice: string
  items: PlannedPoolItem[]
  skipped_items: PlannedPoolItem[]
  notes: string[]
  reconciliation_diff: number
}

export interface LotteryGlobalBatch {
  id: number
  title: string
  bucket_type: 'daily' | 'bonus'
  draw_count: number
  expires_at: number
  require_active_days: number
  require_has_topup: boolean
  max_claims: number
  claimed_count: number
  is_active: boolean
  created_by: number
  created_at: number
}

export interface LotteryAdminRecordsResponse {
  items: LotteryDrawRecord[]
  total: number
  page: number
  page_size: number
}
