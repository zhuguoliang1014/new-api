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
export type LotteryVisibility = 'disabled' | 'admin_only' | 'all_users'

export type LotteryOpenStatus = 'settling' | 'waiting_open' | 'open'

export type LotteryPrizeCategory = 'DYNAMIC' | 'FIXED'

export type LotteryPrizeType = 'SUBSCRIPTION' | 'GIFT_BALANCE'

export interface LotteryTierConfig {
  name: string
  min_cash_quota: number
  daily_draws: number
}

export interface LotteryPublicPrizeItem {
  id: number
  category: LotteryPrizeCategory
  prize_type: LotteryPrizeType
  sku_code: string
  name: string
  face_value_quota: number
  total_qty: number
  remain_qty: number
  is_highlight: boolean
  min_yesterday_cash_quota?: number
  exclude_bonus_draw?: boolean
}

export interface LotteryPoolTodayResponse {
  period_date: string
  total_pool_quota: number
  yesterday_net_cash_quota: number
  pool_ratio: number
  has_dynamic_prizes: boolean
  dynamic_prizes: LotteryPublicPrizeItem[]
  fixed_prizes: LotteryPublicPrizeItem[]
  banner_notice: string
  open_status: LotteryOpenStatus
  opens_at_unix: number
  draw_start_hour: number
  draw_start_minute: number
  base_win_rate: number
  tier_bonus_step: number
  max_win_rate: number
  min_win_rate_ratio?: number
  draw_count_bonus_step: number
  fixed_win_decay_step?: number
  dynamic_win_decay_step?: number
  miss_bonus_from_floor?: boolean
  dynamic_win_limit_daily: number
  daily_win_limit?: number
  gift_expire_days: number
  tiers: LotteryTierConfig[]
  visibility: LotteryVisibility
  pool_ready: boolean
}

export interface LotteryUserState {
  period_date: string
  yesterday_cash_quota: number
  tier_name: string
  tier_index: number
  next_tier_name: string
  next_tier_min_quota: number
  daily_quota: number
  bonus_quota: number
  nearest_bonus_expiry: number
  drawn_count_today: number
  dynamic_wins_today: number
  fixed_wins_today?: number
  wins_today?: number
  miss_streak_today?: number
  dynamic_win_limit_daily: number
  daily_win_limit?: number
  effective_win_rate: number
  open_status: LotteryOpenStatus
  opens_at_unix: number
  tiers: LotteryTierConfig[]
}

export interface LotteryDrawRecord {
  id: number
  period_date: string
  user_id: number
  username: string
  draw_seq: number
  idempotency_key: string
  bucket_used: string
  bonus_bucket_id: number
  tier_name: string
  tier_index: number
  yesterday_cash_quota: number
  effective_win_rate: number
  won: boolean
  pool_item_id: number
  prize_category: string
  prize_type: string
  prize_name: string
  face_value_quota: number
  cost_value_quota: number
  plan_id: number
  fulfillment_ref: string
  created_at: number
}

export interface MaskedWinnerFeedItem {
  masked_username: string
  prize_name: string
  prize_category: string
  created_at: number
}

export interface LotteryWinning {
  id: string
  prize_name: string
  created_at: number
}

export interface LotteryWinningsPage {
  items: LotteryWinning[]
  next_before_id: string
}

export interface LotteryMeResponse {
  state: LotteryUserState
  my_records: LotteryDrawRecord[]
  recent_winners: MaskedWinnerFeedItem[]
}

export interface LotteryDrawResult {
  record: LotteryDrawRecord
  daily_quota: number
  bonus_quota: number
  next_effective_win_rate: number
}
