import type { PlanRecord } from '../types'

export function getPlanSalesState(record: PlanRecord | null | undefined) {
  const limit = Math.max(0, Number(record?.plan.sales_limit || 0))
  const sold =
    (record?.paid_count || 0) +
    Math.max(0, record?.plan.display_sold_count || 0)
  const reserved = Math.max(0, Number(record?.reserved_count || 0))
  const remaining = Math.max(
    0,
    record?.remaining_count ?? limit - sold - reserved
  )
  const limited = record?.plan.limited_sale === true || limit > 0
  const soldOut = limited && (record?.sold_out === true || sold >= limit)
  return {
    limit,
    remaining,
    reserved,
    limited,
    soldOut,
    unavailable:
      limited &&
      (soldOut || record?.sales_unavailable === true || remaining === 0),
  }
}

// Keep the draft string editable while refusing empty, fractional or oversized counts.
export function isValidSubscriptionQuantity(value: string, max: number) {
  const quantity = Number(value)
  return /^\d+$/.test(value) && quantity >= 1 && quantity <= max
}
