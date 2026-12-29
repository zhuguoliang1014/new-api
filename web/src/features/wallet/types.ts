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
// ============================================================================
// Wallet Type Definitions
// ============================================================================

/**
 * Generic API response
 */
export interface ApiResponse<T = unknown> {
  success?: boolean
  message?: string
  data?: T
}

export type USDTCheckoutNetwork = 'bep20' | 'erc20' | 'polygon' | 'arbitrum'
// Historical orders can still link to their original asset and explorer.
export type USDTNetworkId = USDTCheckoutNetwork | 'trc20'
export type CryptoAssetId = 'USDT' | 'USDC'

export interface USDTNetwork {
  id: USDTCheckoutNetwork
  name: string
  label: string
  enabled: boolean
}

export interface USDTOrder {
  pay_url?: string
  trade_no: string
  // Older orders without a network belong to BEP20.
  network?: USDTNetworkId
  asset?: CryptoAssetId
  address: string
  address_scope?: 'merchant' | 'order'
  amount: string
  base_amount?: string
  adjustment_amount?: string
  plan_id?: number
  credit_usd: string
  bonus_usd?: string
  amount_cny?: string
  status: 'pending' | 'success' | 'expired' | 'canceled' | 'failed'
  expires_at: number
  tx_hash: string
  review_required: boolean
  review_tx: string
}

export interface USDTRechargeInfo {
  enabled: boolean
  rate: string
  min: number
  max: number
  networks?: USDTNetwork[]
  asset?: CryptoAssetId
  precision?: number
  asset_cny?: string
  order: USDTOrder | null
  usdt_cny?: string
  cny_per_credit?: string
  quote_source?: string
  quote_updated_at?: number
  rate_error?: boolean
}

/**
 * Standard API response types
 */
export type TopupInfoResponse = ApiResponse<TopupInfo>
export type RedemptionResponse = ApiResponse<number>
export interface RechargeExpectation {
  expected_amount_cny?: number
  expected_bonus_usd?: number
}
export interface RechargeCredit {
  bonus_usd: number
  credit_usd: number
}
export type AmountResponse = ApiResponse<string> & Partial<RechargeCredit>
export type PaymentResponse = ApiResponse<Record<string, unknown>> & {
  url?: string
}
export type StripePaymentResponse = ApiResponse<{ pay_link: string }>
export type AffiliateCodeResponse = ApiResponse<string>
export type AffiliateTransferResponse = ApiResponse
export type CreemPaymentResponse = ApiResponse<{ checkout_url: string }>
export type WaffoPaymentResponse = ApiResponse<
  { payment_url?: string } | string
>
export type WaffoPancakePaymentResponse = ApiResponse<
  | {
      checkout_url?: string
      session_id?: string
      expires_at?: number | string
      order_id?: string
      // Self-service session token + expiry — surfaced by the backend so
      // future flows (refund / cancel from new-api's own UI) can use them
      // without re-issuing checkout. Not consumed by the current handler.
      token?: string
      token_expires_at?: number | string
    }
  | string
>

/**
 * Creem product configuration
 */
export interface CreemProduct {
  /** Product display name */
  name: string
  /** Creem product ID */
  productId: string
  /** Product price */
  price: number
  /** Quota amount to credit */
  quota: number
  /** Currency (USD or EUR) */
  currency: 'USD' | 'EUR'
}

/**
 * Creem payment request
 */
export interface CreemPaymentRequest {
  /** Creem product ID */
  product_id: string
  /** Payment method identifier */
  payment_method: 'creem'
}

/**
 * Payment method configuration
 */
export interface PaymentMethod {
  /** Display name of payment method */
  name: string
  /** Payment method type identifier */
  type: string
  /** Legacy optional color for UI display */
  color?: string
  /** Minimum topup amount for this payment method */
  min_topup?: number
  /** Optional react-icons component name or safe icon URL */
  icon?: string
}

/**
 * Waffo payment method configuration
 */
export interface WaffoPayMethod {
  /** Display name of payment method */
  name: string
  /** Optional icon path */
  icon?: string
  /** Waffo pay method type */
  payMethodType?: string
  /** Waffo pay method name */
  payMethodName?: string
}

/**
 * Topup configuration information
 */
export interface TopupInfo {
  recharge_campaign_refresh_after?: number
  recharge_campaign?: {
    ends_at?: number
    fiat: boolean
    usdt: boolean
    tiers: { min_amount: number; bonus_percent: number }[]
  }
  /** Whether online topup is enabled */
  enable_online_topup: boolean
  enable_usdt_topup?: boolean
  usdt_networks?: USDTCheckoutNetwork[]
  usdt_recharge_bonus_percent?: number
  /** Whether Stripe topup is enabled */
  enable_stripe_topup: boolean
  /** Available payment methods */
  pay_methods: PaymentMethod[]
  /** Minimum topup amount for online topup */
  min_topup: number
  /** Minimum topup amount for Stripe */
  stripe_min_topup: number
  /** Preset amount options */
  amount_options: number[]
  /** Discount rates by amount */
  discount: Record<number, number>
  /** Optional topup link for purchasing codes */
  topup_link?: string
  /** Whether Creem topup is enabled */
  enable_creem_topup?: boolean
  /** Available Creem products */
  creem_products?: CreemProduct[]
  /** Whether Waffo topup is enabled */
  enable_waffo_topup?: boolean
  /** Available Waffo payment methods */
  waffo_pay_methods?: WaffoPayMethod[]
  /** Minimum topup amount for Waffo */
  waffo_min_topup?: number
  /** Whether Waffo Pancake topup is enabled */
  enable_waffo_pancake_topup?: boolean
  /** Minimum topup amount for Waffo Pancake */
  waffo_pancake_min_topup?: number
  /** Whether redemption code usage is enabled */
  enable_redemption?: boolean
  /** Whether compliance confirmation has been completed */
  payment_compliance_confirmed?: boolean
  /** Referral reward percentage returned by the topup information API. */
  referral_reward_percent?: number
  /** Current compliance terms version */
  payment_compliance_terms_version?: string
}

/**
 * Preset amount option with optional discount
 */
export interface PresetAmount {
  /** Preset amount value */
  value: number
  /** Optional discount rate (0-1) */
  discount?: number
}

/**
 * Redemption code request
 */
export interface RedemptionRequest {
  /** Redemption code key */
  key: string
}

/**
 * Payment request parameters
 */
export interface PaymentRequest extends RechargeExpectation {
  /** Topup amount */
  amount: number
  /** Payment method identifier */
  payment_method: string
}

/**
 * Waffo payment request parameters
 */
export interface WaffoPaymentRequest {
  /** Topup amount */
  amount: number
  /** Optional server-side Waffo payment method index */
  pay_method_index?: number
}

/**
 * Waffo Pancake payment request parameters
 */
export interface WaffoPancakePaymentRequest {
  /** Topup amount */
  amount: number
}

/**
 * Amount calculation request
 */
export interface AmountRequest extends RechargeExpectation {
  /** Topup amount to calculate */
  amount: number
}

/**
 * Affiliate quota transfer request
 */
export interface AffiliateTransferRequest {
  /** Quota amount to transfer */
  quota: number
}

/**
 * User wallet data
 */
export interface UserWalletData {
  balance_quota?: number
  gift_quota?: number
  next_gift_expiry?: number
  /** User ID */
  id: number
  /** Username */
  username: string
  /** Current quota balance */
  quota: number
  /** Total used quota */
  used_quota: number
  /** Total request count */
  request_count: number
  /** Affiliate quota (pending rewards) */
  aff_quota: number
  /** Total affiliate quota earned (historical) */
  aff_history_quota: number
  /** Number of successful affiliate invites */
  aff_count: number
  /** User group */
  group: string
}

/**
 * Topup record status
 */
export type TopupStatus = 'success' | 'pending' | 'expired' | 'canceled'

/**
 * Topup billing record
 */
export interface TopupRecord {
  payment_exception?: boolean
  chain_amount_cny?: number
  chain_bonus_usd?: number
  bonus_usd?: number
  chain_review_required?: boolean
  chain_tx_hash?: string
  chain_network?: USDTNetworkId
  chain_asset?: CryptoAssetId
  /** Record ID */
  id: number
  /** User ID */
  user_id: number
  /** Username */
  username?: string
  /** Total quota for the entire order in system USD units */
  amount: number
  /** Payment amount (actual money paid) */
  money: number
  /** Trade/order number */
  trade_no: string
  payment_provider?: string
  /** Payment method type */
  payment_method: string
  /** Creation timestamp */
  create_time: number
  /** Completion timestamp */
  complete_time?: number
  /** Payment status */
  status: TopupStatus
  /** Order type: 'topup' (quota top-up) or 'subscription' */
  order_type?: 'topup' | 'subscription' | string
  /** Order title (e.g. plan title for subscription orders) */
  order_title?: string
  /** Number of subscriptions purchased in this order */
  subscription_quantity?: number
  /** Quota per subscription in system USD units. Zero means unlimited. */
  subscription_unit_amount?: number
  /** Payment currency code (e.g. 'CNY', 'USD') */
  payment_currency?: string
}

/**
 * Billing history response
 */
export interface BillingHistoryResponse {
  items: TopupRecord[]
  total: number
}

/**
 * Complete order request (admin only)
 */
export interface CompleteOrderRequest {
  trade_no: string
}
