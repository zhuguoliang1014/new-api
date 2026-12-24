import { z } from 'zod'

const time = z.number().int().nonnegative().max(253402300799)
const amount = z.number().nonnegative().multipleOf(0.01)
export const rechargeCampaignSchema = z
  .object({
    enabled: z.boolean(),
    fiat: z.boolean(),
    usdt: z.boolean(),
    subscription_freeze_cards: z.number().int().min(0).max(1000000),
    starts_at: time,
    ends_at: time,
    tiers: z
      .array(
        z.object({
          min_amount: amount.max(1e10),
          bonus_percent: amount.max(100),
        })
      )
      .max(20),
  })
  .refine(
    (c) =>
      (!c.enabled || ((c.fiat || c.usdt) && c.tiers.length > 0)) &&
      (!c.ends_at || c.ends_at > c.starts_at) &&
      c.tiers.every(
        (tier, i) => i === 0 || tier.min_amount > c.tiers[i - 1].min_amount
      )
  )

export type RechargeCampaign = z.infer<typeof rechargeCampaignSchema>

export function parseCampaign(raw: string): RechargeCampaign | null {
  try {
    const value: unknown = JSON.parse(raw || '{}')
    if (!value || typeof value !== 'object' || Array.isArray(value)) return null
    const parsed = rechargeCampaignSchema.safeParse({
      enabled: false,
      fiat: true,
      usdt: true,
      subscription_freeze_cards: 0,
      starts_at: 0,
      ends_at: 0,
      tiers: [],
      ...value,
    })
    return parsed.success ? parsed.data : null
  } catch {
    return null
  }
}
