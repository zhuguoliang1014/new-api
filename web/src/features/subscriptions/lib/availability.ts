import type {
  SubscriptionFreezePolicy,
  UserSubscription,
  UserSubscriptionRecord,
} from '../types'

export function getWalletSubscriptionStatus(
  subscription: UserSubscription,
  nowSec: number
) {
  if (subscription.status === 'cancelled') return 'cancelled'
  const frozen = subscription.status === 'frozen'
  if (
    !frozen &&
    (subscription.status !== 'active' || subscription.end_time <= nowSec)
  ) {
    return 'expired'
  }
  // Zero total means unlimited. Only the raw quota determines exhaustion.
  if (
    subscription.amount_total > 0 &&
    subscription.amount_used >= subscription.amount_total
  ) {
    return 'exhausted'
  }
  return frozen ? 'frozen' : 'active'
}

export function compareSubscriptionPriority(
  a: UserSubscriptionRecord,
  b: UserSubscriptionRecord
): number {
  return (
    (b.subscription.user_priority ?? 0) - (a.subscription.user_priority ?? 0) ||
    a.subscription.end_time - b.subscription.end_time ||
    a.subscription.id - b.subscription.id
  )
}

export function subscriptionUsagePercent(
  subscription: UserSubscription
): number {
  const total = subscription.amount_total
  if (total <= 0) return 0
  if (subscription.amount_used >= total) return 100
  // Keep whole percentages unless rounding would hide remaining quota.
  const percent = Math.max(0, (subscription.amount_used / total) * 100)
  if (percent < 99.5) return Math.round(percent)
  return Math.min(99.99, Math.round(percent * 100) / 100)
}

// Use elapsed time from the server's snapshot, independent of the browser's clock/zone.
export function freezePolicyRefreshDelay(policy: SubscriptionFreezePolicy) {
  if (!policy.calendar_available) return 60_000
  if (!Number.isFinite(policy.server_time)) return false
  const secondOfDay = (policy.server_time + 8 * 3600) % 86400
  return (86400 - secondOfDay) * 1000 + 250
}
