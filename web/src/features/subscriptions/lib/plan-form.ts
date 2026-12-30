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
import type { TFunction } from 'i18next'
import { z } from 'zod'

import { parseQuotaFromDollars, quotaUnitsToDollars } from '@/lib/format'

import { DEFAULT_SUBSCRIPTION_GROUP } from '../constants'
import type { SubscriptionPlan, PlanPayload } from '../types'
import { filterGroupBillingRules } from './group-billing'

export function getPlanFormSchema(t: TFunction) {
  return z
    .object({
      title: z.string().min(1, t('Please enter plan title')),
      subtitle: z.string().optional(),
      freeze_cards: z.coerce.number().int().min(0).max(1000000).default(0),
      lottery_draws: z.coerce.number().int().min(0).max(1000).default(0),
      price_amount: z.coerce.number().min(0, t('Please enter amount')),
      price_cny: z.coerce.number().min(0.01, '请输入人民币价格'),
      duration_unit: z.enum(['year', 'month', 'day', 'hour', 'custom']),
      duration_value: z.coerce.number().min(1),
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
      allow_balance_pay: z.boolean(),
      allow_wallet_overflow: z.boolean(),
      max_purchase_per_user: z.coerce.number().min(0),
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
      total_amount: z.coerce.number().min(0),
      upgrade_group: z.string().optional(),
      downgrade_group: z.string().optional(),
      stripe_price_id: z.string().optional(),
      creem_product_id: z.string().optional(),
      waffo_pancake_product_id: z.string().optional(),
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

export type PlanFormValues = z.infer<ReturnType<typeof getPlanFormSchema>>

export const PLAN_FORM_DEFAULTS: PlanFormValues = {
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
  allow_balance_pay: true,
  allow_wallet_overflow: true,
  max_purchase_per_user: 0,
  sales_limit: 0,
  limited_sale: false,
  minimum_effective_ratio: null,
  discount_rate: 1,
  discount_starts_at: 0,
  discount_ends_at: 0,
  total_amount: 0,
  upgrade_group: '',
  downgrade_group: '',
  stripe_price_id: '',
  creem_product_id: '',
  waffo_pancake_product_id: '',
  allowed_groups: [DEFAULT_SUBSCRIPTION_GROUP],
  billing_ratio: 1,
  group_billing_rules: {},
}

export function planToFormValues(plan: SubscriptionPlan): PlanFormValues {
  return {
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
    allow_balance_pay: plan.allow_balance_pay !== false,
    allow_wallet_overflow: plan.allow_wallet_overflow !== false,
    max_purchase_per_user: Number(plan.max_purchase_per_user || 0),
    sales_limit: Number(plan.sales_limit || 0),
    limited_sale: plan.limited_sale ?? false,
    discount_rate: plan.discount_rate ?? 1,
    minimum_effective_ratio: plan.minimum_effective_ratio ?? null,
    discount_starts_at: plan.discount_starts_at || 0,
    discount_ends_at: plan.discount_ends_at || 0,
    total_amount: quotaUnitsToDollars(Number(plan.total_amount || 0)),
    upgrade_group: plan.upgrade_group || '',
    downgrade_group: plan.downgrade_group || '',
    stripe_price_id: plan.stripe_price_id || '',
    creem_product_id: plan.creem_product_id || '',
    waffo_pancake_product_id: plan.waffo_pancake_product_id || '',
    billing_ratio: plan.billing_ratio ?? 1,
    allowed_groups: plan.allowed_groups ?? [DEFAULT_SUBSCRIPTION_GROUP],
    group_billing_rules: { ...plan.group_billing_rules },
  }
}

export function formValuesToPlanPayload(values: PlanFormValues): PlanPayload {
  return {
    plan: {
      ...values,
      price_amount: Number(values.price_amount || 0),
      price_cny: Number(values.price_cny || 0),
      currency: 'USD',
      duration_value: Number(values.duration_value || 0),
      custom_seconds: Number(values.custom_seconds || 0),
      quota_reset_period: values.quota_reset_period || 'never',
      quota_reset_custom_seconds:
        values.quota_reset_period === 'custom'
          ? Number(values.quota_reset_custom_seconds || 0)
          : 0,
      sort_order: Number(values.sort_order || 0),
      max_purchase_per_user: Number(values.max_purchase_per_user || 0),
      sales_limit: Number(values.sales_limit || 0),
      limited_sale: values.limited_sale ?? false,
      discount_rate: values.discount_rate ?? 1,
      minimum_effective_ratio: values.minimum_effective_ratio ?? null,
      discount_starts_at: Number(values.discount_starts_at || 0),
      discount_ends_at: Number(values.discount_ends_at || 0),
      total_amount: parseQuotaFromDollars(Number(values.total_amount || 0)),
      upgrade_group: values.upgrade_group || '',
      downgrade_group: values.downgrade_group || '',
      billing_ratio: values.billing_ratio ?? null,
      allowed_groups: values.allowed_groups,
      group_billing_rules: filterGroupBillingRules(
        values.allowed_groups,
        values.group_billing_rules
      ),
    },
  }
}
