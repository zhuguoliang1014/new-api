import type { TFunction } from 'i18next'
import { z } from 'zod'

import { DEFAULT_SUBSCRIPTION_GROUP } from '../constants'
import type { PlanPayload, SubscriptionPlan } from '../types'
import { filterGroupBillingRules } from './group-billing'

// Shared create/edit values. Optional payment settings remain in Advanced Settings.
export function getPlanCreateFormSchema(
  t: TFunction,
  existing?: Pick<SubscriptionPlan, 'price_amount' | 'total_amount'>
) {
  return z
    .object({
      title: z.string().trim().min(1, t('Please enter plan title')),
      subtitle: z.string().optional(),
      freeze_cards: z.coerce.number().int().min(0).max(1000000).default(0),
      lottery_draws: z.coerce.number().int().min(0).max(1000).default(0),
      pricing_ratio: z.coerce.number().positive().optional(),
      price_amount: z.coerce.number().min(0, t('Please enter amount')),
      price_cny: z.coerce.number().min(0.01, t('Please enter CNY price')),
      duration_unit: z.enum(['year', 'month', 'day', 'hour', 'custom']),
      duration_value: z.coerce.number().int().min(1),
      custom_seconds: z.coerce.number().min(0).optional(),
      quota_reset_period: z.enum([
        'never',
        'daily',
        'weekly',
        'monthly',
        'custom',
      ]),
      quota_reset_custom_seconds: z.coerce.number().min(0).optional(),
      enabled: z.boolean(),
      sort_order: z.coerce.number(),
      max_purchase_per_user: z.coerce.number().int().min(0),
      limited_sale: z.boolean().optional(),
      minimum_effective_ratio: z.coerce
        .number()
        .positive()
        .nullable()
        .optional(),
      discount_rate: z.coerce.number().gt(0).max(1).nullable().optional(),
      discount_starts_at: z.coerce.number().int().min(0).optional(),
      discount_ends_at: z.coerce.number().int().min(0).optional(),
      sales_limit: z.coerce.number().int().min(0).max(2147483647),
      display_sold_count: z.coerce.number().int().min(0).max(2147483647),
      upgrade_group: z.string().optional(),
      downgrade_group: z.string().optional(),
      allow_balance_pay: z.boolean().optional(),
      allow_wallet_overflow: z.boolean().optional(),
      stripe_price_id: z.string().optional(),
      creem_product_id: z.string().optional(),
      waffo_pancake_product_id: z.string().optional(),
      starts_at: z.coerce.number().min(0).optional(),
      expires_at: z.coerce.number().min(0).optional(),
      allowed_groups: z
        .array(z.string())
        .min(1, t('Select at least one subscription group')),
      group_billing_rules: z
        .record(z.string(), z.enum(['plan', 'wallet']))
        .optional(),
      billing_ratio: z.coerce
        .number()
        .positive(t('Billing multiplier must be greater than zero'))
        .nullable()
        .optional(),
    })
    .superRefine((values, context) => {
      if (
        values.starts_at &&
        values.expires_at &&
        values.expires_at <= values.starts_at
      ) {
        context.addIssue({
          code: 'custom',
          path: ['expires_at'],
          message: t('Sale end time must be later than start time'),
        })
      }
      if (values.duration_unit === 'custom' && !values.custom_seconds) {
        context.addIssue({
          code: 'custom',
          path: ['custom_seconds'],
          message: t('Please enter a positive duration'),
        })
      }
      if (
        values.quota_reset_period === 'custom' &&
        !values.quota_reset_custom_seconds
      ) {
        context.addIssue({
          code: 'custom',
          path: ['quota_reset_custom_seconds'],
          message: t('Please enter a positive reset interval'),
        })
      }
      const hasQuota =
        existing && values.price_amount === existing.price_amount
          ? existing.total_amount > 0
          : values.price_amount > 0
      if (
        Object.values(values.group_billing_rules || {}).includes('wallet') &&
        (!hasQuota || values.quota_reset_period !== 'never')
      ) {
        context.addIssue({
          code: 'custom',
          path: ['group_billing_rules'],
          message: t(
            'Wallet pricing requires a paid fixed quota subscription without resets'
          ),
        })
      }
      if (
        values.discount_rate != null &&
        values.discount_rate < 1 &&
        (!values.discount_ends_at ||
          values.discount_ends_at <= (values.discount_starts_at || 0))
      ) {
        context.addIssue({
          code: 'custom',
          path: ['discount_ends_at'],
          message: t('Discount end time must be later than start time'),
        })
      }
    })
}

export type PlanCreateFormValues = z.infer<
  ReturnType<typeof getPlanCreateFormSchema>
>

export const PLAN_CREATE_FORM_DEFAULTS: PlanCreateFormValues = {
  title: '',
  subtitle: '',
  freeze_cards: 0,
  lottery_draws: 0,
  price_amount: 0,
  price_cny: 0,
  duration_unit: 'month',
  duration_value: 1,
  custom_seconds: 0,
  quota_reset_period: 'never',
  quota_reset_custom_seconds: 0,
  enabled: true,
  sort_order: 0,
  max_purchase_per_user: 0,
  sales_limit: 0,
  limited_sale: false,
  minimum_effective_ratio: null,
  discount_rate: 1,
  discount_starts_at: 0,
  discount_ends_at: 0,
  display_sold_count: 0,
  upgrade_group: '',
  downgrade_group: '',
  allow_balance_pay: false,
  allow_wallet_overflow: true,
  stripe_price_id: '',
  creem_product_id: '',
  waffo_pancake_product_id: '',
  starts_at: 0,
  expires_at: 0,
  allowed_groups: [DEFAULT_SUBSCRIPTION_GROUP],
  billing_ratio: 1,
  group_billing_rules: {},
}

export function planToCreateFormValues(
  plan: SubscriptionPlan,
  quotaPerUnit = 500000
): PlanCreateFormValues {
  return {
    pricing_ratio:
      plan.total_amount > 0 && plan.price_cny
        ? Number(
            (
              (plan.price_cny * (plan.billing_ratio ?? 1)) /
              (plan.total_amount / quotaPerUnit)
            ).toPrecision(8)
          )
        : undefined,
    title: plan.title || '',
    subtitle: plan.subtitle || '',
    freeze_cards: plan.freeze_cards ?? 0,
    lottery_draws: plan.lottery_draws ?? 0,
    price_amount: Number(plan.price_amount || 0),
    price_cny: Number(plan.price_cny || 0),
    duration_unit: plan.duration_unit || 'month',
    duration_value: Number(plan.duration_value || 1),
    custom_seconds: Number(plan.custom_seconds || 0),
    quota_reset_period: plan.quota_reset_period || 'never',
    quota_reset_custom_seconds: Number(plan.quota_reset_custom_seconds || 0),
    enabled: plan.enabled !== false,
    sort_order: Number(plan.sort_order || 0),
    max_purchase_per_user: Number(plan.max_purchase_per_user || 0),
    sales_limit: Number(plan.sales_limit || 0),
    limited_sale:
      plan.limited_sale === true || Number(plan.sales_limit || 0) > 0,
    discount_rate: plan.discount_rate ?? 1,
    minimum_effective_ratio: plan.minimum_effective_ratio ?? null,
    discount_starts_at: plan.discount_starts_at || 0,
    discount_ends_at: plan.discount_ends_at || 0,
    display_sold_count: Number(plan.display_sold_count || 0),
    upgrade_group: plan.upgrade_group || '',
    downgrade_group: plan.downgrade_group || '',
    allow_balance_pay: plan.allow_balance_pay ?? true,
    allow_wallet_overflow: plan.allow_wallet_overflow ?? true,
    stripe_price_id: plan.stripe_price_id ?? '',
    creem_product_id: plan.creem_product_id ?? '',
    waffo_pancake_product_id: plan.waffo_pancake_product_id ?? '',
    starts_at: Number(plan.starts_at || 0),
    expires_at: Number(plan.expires_at || 0),
    billing_ratio: plan.billing_ratio ?? 1,
    allowed_groups: plan.allowed_groups ?? [DEFAULT_SUBSCRIPTION_GROUP],
    group_billing_rules: { ...plan.group_billing_rules },
  }
}

// 美元额度 -> quota 折算：total_amount = price_amount × quotaPerUnit。
// price_amount 为 0（免费套餐）时 total_amount 置 0（表示"无限/免费"由上层判断）。
export function createFormValuesToPayload(
  values: PlanCreateFormValues,
  quotaPerUnit: number,
  existing?: SubscriptionPlan
): PlanPayload {
  const usdQuotaAmount = Number(values.price_amount || 0)
  const priceCny = Number(values.price_cny || 0)
  const perUnit = quotaPerUnit > 0 ? quotaPerUnit : 500000
  const quotaUnchanged =
    existing != null && usdQuotaAmount === existing.price_amount
  const totalAmount = quotaUnchanged
    ? existing.total_amount
    : Math.floor(usdQuotaAmount * perUnit)

  return {
    plan: {
      allowed_channel_types: existing?.allowed_channel_types,
      // Preserve legacy payment settings until explicitly changed.
      stripe_price_id:
        values.stripe_price_id ?? existing?.stripe_price_id ?? '',
      creem_product_id:
        values.creem_product_id ?? existing?.creem_product_id ?? '',
      waffo_pancake_product_id:
        values.waffo_pancake_product_id ??
        existing?.waffo_pancake_product_id ??
        '',
      allow_balance_pay:
        values.allow_balance_pay ??
        existing?.allow_balance_pay ??
        existing != null,
      allow_wallet_overflow:
        values.allow_wallet_overflow ?? existing?.allow_wallet_overflow ?? true,
      downgrade_group:
        values.downgrade_group ?? existing?.downgrade_group ?? '',
      // 新面板管理的字段
      title: values.title,
      subtitle: values.subtitle || '',
      freeze_cards: values.freeze_cards,
      lottery_draws: values.lottery_draws,
      price_amount: usdQuotaAmount,
      price_cny: priceCny,
      currency: 'USD',
      duration_unit: values.duration_unit,
      duration_value: Number(values.duration_value || 0),
      custom_seconds: Number(values.custom_seconds || 0),
      quota_reset_period: values.quota_reset_period,
      quota_reset_custom_seconds:
        values.quota_reset_period === 'custom'
          ? Number(values.quota_reset_custom_seconds || 0)
          : 0,
      enabled: values.enabled,
      sort_order: Number(values.sort_order || 0),
      max_purchase_per_user: Number(values.max_purchase_per_user || 0),
      sales_limit: Number(values.sales_limit || 0),
      limited_sale: values.limited_sale ?? false,
      discount_rate: values.discount_rate ?? 1,
      minimum_effective_ratio: values.minimum_effective_ratio ?? null,
      discount_starts_at: Number(values.discount_starts_at || 0),
      discount_ends_at: Number(values.discount_ends_at || 0),
      display_sold_count: Number(values.display_sold_count || 0),
      total_amount: totalAmount,
      upgrade_group: values.upgrade_group || '',
      starts_at: Number(values.starts_at || 0),
      expires_at: Number(values.expires_at || 0),
      billing_ratio: values.billing_ratio ?? null,
      allowed_groups: values.allowed_groups,
      group_billing_rules: filterGroupBillingRules(
        values.allowed_groups,
        values.group_billing_rules
      ),
    },
  }
}
