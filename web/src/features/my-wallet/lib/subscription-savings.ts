import { DEFAULT_SUBSCRIPTION_GROUP } from '@/features/subscriptions/constants'
import { getPromotionQuote } from '@/features/subscriptions/lib/promotion'
import type { PlanRecord } from '@/features/subscriptions/types'

export interface RechargePricing {
  /** Payment currency charged per 1 USD of wallet quota. */
  unitPrice: number
}

export interface PlanSavings {
  comparisonGroup?: string
  /** Effective group ratio when paying through this plan. */
  planRatio: number
  /** Group ratio of the comparison group when paying from recharged balance. */
  rechargeRatio: number
  /** Fraction saved versus recharging, between 0 and 1. */
  savings: number
}

export interface PlanGroupPrice {
  group: string
  walletRatio?: number
  planRatio?: number
}

export interface UserGroup {
  desc: string
  ratio: number | string
}

export interface PlanPricingContext {
  groups: Record<string, UserGroup> | undefined
  rechargePricing: RechargePricing | null
}

export function getSavingsPercent(savings: number): number {
  if (!Number.isFinite(savings) || savings <= 0 || savings >= 1) return 0
  // Round the approximate display without changing the underlying ratios.
  // A paid plan must not round up to a claim of 100% savings.
  return Math.min(99, Math.round(savings * 100))
}

function getPlanEquivalent(
  record: PlanRecord,
  walletRatio: number,
  pricing: RechargePricing | null,
  group?: string
): number | undefined {
  const plan = record.plan
  const priceCny = Number(plan.price_cny || 0)
  const quotaUsd = Number(record.total_amount_usd || 0)
  if (
    ![priceCny, quotaUsd].every((value) => Number.isFinite(value) && value > 0)
  ) {
    return undefined
  }

  const rule = group ? plan.group_billing_rules?.[group] : undefined
  if (rule === 'wallet') {
    // Wallet-priced groups convert the same wallet charge into purchased quota.
    return plan.quota_reset_period === 'never' ? walletRatio : undefined
  }

  const usesPlanRatio =
    rule === 'plan' ||
    Boolean(plan.allowed_groups?.length || plan.allowed_channel_types?.trim())
  const billingRatio = usesPlanRatio ? (plan.billing_ratio ?? 1) : walletRatio
  const unitPrice = pricing?.unitPrice ?? 0
  if (
    !Number.isFinite(unitPrice) ||
    unitPrice <= 0 ||
    !Number.isFinite(billingRatio) ||
    billingRatio < 0 ||
    (usesPlanRatio && billingRatio === 0)
  ) {
    return undefined
  }
  const equivalent = (priceCny / quotaUsd / unitPrice) * billingRatio
  return Number.isFinite(equivalent) ? equivalent : undefined
}

function getGroupSavings({
  group,
  walletRatio,
  planRatio,
}: PlanGroupPrice): PlanSavings | null {
  if (
    walletRatio == null ||
    planRatio == null ||
    walletRatio <= 0 ||
    planRatio <= 0
  ) {
    return null
  }
  const savings = 1 - planRatio / walletRatio
  if (!Number.isFinite(savings) || savings <= 0 || savings >= 1) return null
  return {
    comparisonGroup: group || undefined,
    planRatio,
    rechargeRatio: walletRatio,
    savings,
  }
}

export function getBestPlanSavings(
  prices: PlanGroupPrice[]
): PlanSavings | undefined {
  let best: PlanSavings | undefined
  for (const price of prices) {
    const savings = getGroupSavings(price)
    if (savings && savings.savings > (best?.savings ?? 0)) best = savings
  }
  return best
}

export function getPlanGroupPrices(
  record: PlanRecord,
  context: PlanPricingContext,
  now: number
): PlanGroupPrice[] {
  const quote = getPromotionQuote(record, now)
  const allowed = quote.plan.allowed_groups ?? [DEFAULT_SUBSCRIPTION_GROUP]
  const walletRatios = new Map(
    filterSubscriptionGroups(context.groups, allowed).map(({ name, ratio }) => [
      name,
      ratio,
    ])
  )
  return allowed.map((group) => {
    const walletRatio = walletRatios.get(group)
    return {
      group,
      walletRatio,
      planRatio:
        walletRatio == null
          ? undefined
          : getPlanEquivalent(
              quote,
              walletRatio,
              context.rechargePricing,
              group
            ),
    }
  })
}

export function computePlanSavings(
  record: PlanRecord,
  comparisonRatio: number,
  pricing: RechargePricing,
  now = Math.floor(Date.now() / 1000),
  comparisonGroup?: string
): PlanSavings | null {
  if (
    !record.plan ||
    !Number.isFinite(comparisonRatio) ||
    comparisonRatio <= 0
  ) {
    return null
  }
  if (
    !comparisonGroup &&
    Object.values(record.plan.group_billing_rules ?? {}).includes('wallet')
  ) {
    return null
  }
  return getGroupSavings({
    group: comparisonGroup ?? '',
    walletRatio: comparisonRatio,
    planRatio: getPlanEquivalent(
      getPromotionQuote(record, now),
      comparisonRatio,
      pricing,
      comparisonGroup
    ),
  })
}

export function computeSavingsByPlan(
  plans: PlanRecord[],
  comparisonRatio: number,
  pricing: RechargePricing,
  now = Math.floor(Date.now() / 1000)
): Map<number, PlanSavings> {
  const result = new Map<number, PlanSavings>()
  for (const record of plans) {
    if (!record.plan?.enabled) continue
    const savings = computePlanSavings(record, comparisonRatio, pricing, now)
    if (savings) result.set(record.plan.id, savings)
  }
  return result
}

export function filterSubscriptionGroups(
  groups: Record<string, UserGroup> | undefined,
  allowedGroups: string[]
): Array<{ name: string; ratio: number }> {
  if (!groups) return []
  return Object.entries(groups)
    .filter(([name]) => allowedGroups.includes(name))
    .map(([name, info]) => ({
      name,
      ratio:
        typeof info.ratio === 'string' && info.ratio.trim()
          ? Number(info.ratio)
          : info.ratio,
    }))
    .filter(
      (g): g is { name: string; ratio: number } =>
        typeof g.ratio === 'number' && Number.isFinite(g.ratio) && g.ratio >= 0
    )
    .sort((a, b) => b.ratio - a.ratio)
}
