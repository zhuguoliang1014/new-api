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
import { z } from 'zod'

// ============================================================================
// Subscription Plan Schema & Types
// ============================================================================

export const subscriptionPlanSchema = z.object({
  id: z.number(),
  title: z.string(),
  subtitle: z.string().optional(),
  price_amount: z.number(),
  price_cny: z.number().optional(),
  currency: z.string().default('USD'),
  duration_unit: z.enum(['year', 'month', 'day', 'hour', 'custom']),
  duration_value: z.number(),
  custom_seconds: z.number().optional(),
  quota_reset_period: z.enum(['never', 'daily', 'weekly', 'monthly', 'custom']),
  quota_reset_custom_seconds: z.number().optional(),
  enabled: z.boolean(),
  sort_order: z.number(),
  allow_balance_pay: z.boolean().optional().default(true),
  allow_wallet_overflow: z.boolean().optional().default(true),
  max_purchase_per_user: z.number(),
  display_sold_count: z.number().optional(),
  freeze_cards: z.number().optional(),
  lottery_draws: z.number().optional(),
  sales_limit: z.number().optional(),
  limited_sale: z.boolean().optional(),
  minimum_effective_ratio: z.number().nullable().optional(),
  discount_rate: z.number().nullable().optional(),
  discount_starts_at: z.number().optional(),
  discount_ends_at: z.number().optional(),
  total_amount: z.number(),
  upgrade_group: z.string().optional(),
  downgrade_group: z.string().optional(),
  stripe_price_id: z.string().optional(),
  creem_product_id: z.string().optional(),
  starts_at: z.number().optional(),
  expires_at: z.number().optional(),
  waffo_pancake_product_id: z.string().optional(),
  allowed_channel_types: z.string().optional(),
  allowed_groups: z.array(z.string()).nullable().optional(),
  billing_ratio: z.number().nullable().optional(),
  group_billing_rules: z
    .record(z.string(), z.enum(['plan', 'wallet']))
    .nullable()
    .optional(),
})

export type SubscriptionPlan = z.infer<typeof subscriptionPlanSchema>

export interface PlanRecord {
  max_order_quantity?: number
  discount_price_cny?: number
  discount_price_amount?: number
  regular_price_cny?: number
  regular_price_amount?: number
  plan: SubscriptionPlan
  total_amount_usd?: number
  sold_count?: number
  paid_count?: number
  reserved_count?: number
  remaining_count?: number
  sold_out?: boolean
  sales_unavailable?: boolean
}

// ============================================================================
// User Subscription Schema & Types
// ============================================================================

export const userSubscriptionSchema = z.object({
  id: z.number(),
  user_id: z.number(),
  plan_id: z.number(),
  status: z.string(),
  source: z.string().optional(),
  start_time: z.number(),
  end_time: z.number(),
  frozen_at: z.number().optional(),
  amount_total: z.number(),
  amount_used: z.number(),
  next_reset_time: z.number().optional(),
  user_priority: z.number().optional(),
})

export type UserSubscription = z.infer<typeof userSubscriptionSchema>

export interface UserSubscriptionRecord {
  subscription: UserSubscription
  plan_title?: string
  allowed_groups?: string[]
  plan?: SubscriptionPlan
}

// ============================================================================
// API Request/Response Types
// ============================================================================

export interface ApiResponse<T = unknown> {
  success: boolean
  message?: string
  data?: T
}

export interface PlanPayload {
  plan: Partial<SubscriptionPlan>
}

export interface SubscriptionPayRequest {
  quantity?: number
  expected_price_cny?: number
  expected_price_amount?: number
  plan_id: number
  payment_method?: string
}

export interface SubscriptionPayResponse {
  success: boolean
  message?: string
  data?: {
    // Stripe-style hosted checkout link.
    pay_link?: string
    // Waffo Pancake / Creem hosted checkout URL.
    checkout_url?: string
    order_id?: string
    qrcode_url?: string
    pay_url?: string
    trade_no?: string
    // Pancake-only: order metadata + self-service buyer session token,
    // surfaced for future flows (refund / cancel from new-api's own UI).
    session_id?: string
    expires_at?: number | string
    token?: string
    token_expires_at?: number | string
  }
  url?: string
}

export interface CreateUserSubscriptionRequest {
  plan_id: number
}

export interface ResetUserSubscriptionsRequest {
  plan_id: number
  advance_reset_time: boolean
}

export interface ResetPlanSubscriptionsRequest {
  advance_reset_time: boolean
}

export interface SubscriptionResetResult {
  plan_id: number
  matched_count: number
  reset_count: number
  user_count: number
  advance_reset_time: boolean
}

// ============================================================================
// Self Subscription Data (user-facing)
// ============================================================================

export type BillingPreference = 'subscription_first' | 'wallet_first'

export interface SelfSubscriptionData {
  billing_preference: string
  subscriptions: UserSubscriptionRecord[]
  all_subscriptions: UserSubscriptionRecord[]
  freeze_cards?: number
  freeze_policy?: SubscriptionFreezePolicy
}

export interface SubscriptionFreezePolicy {
  allowed: boolean
  calendar_available: boolean
  date: string
  server_time: number
}

// ============================================================================
// Dialog Types
// ============================================================================

export type SubscriptionsDialogType =
  | 'create'
  | 'update'
  | 'toggle-status'
  | 'reset-subscriptions'

export interface PaidSubscriptionOrder {
  paid: true
  plan_title: string
  quantity: number
  freeze_cards_granted: number
  freeze_cards: number
  freeze_policy: SubscriptionFreezePolicy
  subscription_ids: number[]
  quick_freeze?: {
    max_quantity: number
    use_freeze_card: boolean
  }
}

export type SubscriptionOrderStatus =
  | PaidSubscriptionOrder
  | { paid: false; status: string }
