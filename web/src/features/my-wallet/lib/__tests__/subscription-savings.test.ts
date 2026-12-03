import { describe, expect, it } from 'vitest'

import type {
  PlanRecord,
  SubscriptionPlan,
} from '@/features/subscriptions/types'

import {
  computePlanSavings,
  computeSavingsByPlan,
  filterSubscriptionGroups,
  getSavingsPercent,
  getPlanGroupPrices,
} from '../subscription-savings'

const pricing = { unitPrice: 1 }

describe('getSavingsPercent', () => {
  it.each([
    ['savings near half off', 0.4962962962962963, 50],
    ['floating point noise below 50%', 0.5 - Number.EPSILON, 50],
    ['fractional savings rounding up', 0.2785, 28],
    ['savings below the rounding boundary', 0.494, 49],
    ['savings too small to show a whole percent', 0.004, 0],
    ['a paid plan approaching full savings', 0.9999, 99],
    ['no savings', 0, 0],
    ['invalid savings', Number.NaN, 0],
  ])(
    'displays the expected whole percent for %s',
    (_name, savings, expected) => {
      expect(getSavingsPercent(savings)).toBe(expected)
    }
  )
})

function record(
  overrides: Partial<SubscriptionPlan> = {},
  totalAmountUsd = 1155
): PlanRecord {
  return {
    total_amount_usd: totalAmountUsd,
    plan: {
      id: 24,
      title: '启航版',
      price_amount: 1155,
      price_cny: 300,
      currency: 'USD',
      duration_unit: 'month',
      duration_value: 1,
      quota_reset_period: 'never',
      enabled: true,
      allow_balance_pay: true,
      allow_wallet_overflow: true,
      sort_order: 0,
      max_purchase_per_user: 0,
      total_amount: 577500000,
      allowed_channel_types: '1',
      billing_ratio: 1,
      ...overrides,
    },
  }
}

describe('computePlanSavings', () => {
  it('does not advertise a second discount for a wallet-priced group', () => {
    const plan = record({
      allowed_groups: ['stable', 'ultrafast'],
      group_billing_rules: { ultrafast: 'wallet' },
    })
    expect(computePlanSavings(plan, 0.4, pricing, 0, 'ultrafast')).toBeNull()
    expect(computePlanSavings(plan, 0.3, pricing, 0, 'ultrafast')).toBeNull()
    expect(
      computePlanSavings(plan, 0.36, pricing, 0, 'stable')?.rechargeRatio
    ).toBe(0.36)
    expect(computePlanSavings(plan, 0.4, pricing)).toBeNull()
  })

  it('compares a plan with a comparison group ratio', () => {
    const result = computePlanSavings(record({}, 1155), 0.36, pricing)

    expect(result?.planRatio).toBeCloseTo(300 / 1155)
    expect(result?.rechargeRatio).toBe(0.36)
    expect(result?.savings).toBeCloseTo(1 - 300 / 1155 / 0.36)
  })

  it('converts the plan price into quota using the recharge unit price', () => {
    const result = computePlanSavings(record({}, 1155), 0.36, { unitPrice: 2 })

    expect(result?.planRatio).toBeCloseTo(300 / 1155 / 2)
  })

  it('scales the plan ratio by the plan billing ratio', () => {
    const result = computePlanSavings(
      record({ billing_ratio: 0.5 }, 1155),
      0.36,
      pricing
    )

    expect(result?.planRatio).toBeCloseTo((300 / 1155) * 0.5)
  })

  it('returns null when comparison ratio is zero or negative', () => {
    expect(computePlanSavings(record(), 0, pricing)).toBeNull()
    expect(computePlanSavings(record(), -1, pricing)).toBeNull()
  })

  it('returns null when the plan is not cheaper than recharging', () => {
    expect(
      computePlanSavings(record({ price_cny: 1000 }, 1155), 0.36, pricing)
    ).toBeNull()
  })

  it('returns null when price, quota or ratios are missing', () => {
    expect(
      computePlanSavings(record({ price_cny: 0 }, 1155), 0.36, pricing)
    ).toBeNull()
    expect(computePlanSavings(record({}, 0), 0.36, pricing)).toBeNull()
    expect(
      computePlanSavings(record({}, 1155), 0.36, { unitPrice: 0 })
    ).toBeNull()
  })
})

describe('computeSavingsByPlan', () => {
  it('skips disabled plans and keys results by plan id', () => {
    const result = computeSavingsByPlan(
      [record({}, 1155), record({ id: 2, enabled: false }, 1155)],
      0.36,
      pricing
    )

    expect([...result.keys()]).toEqual([24])
  })
})

describe('filterSubscriptionGroups', () => {
  it('matches configured plan groups by exact name and orders valid ratios', () => {
    expect(
      filterSubscriptionGroups(
        {
          '【新】GPT稳定号池': { desc: 'GPT', ratio: 0.36 },
          claude混池: { desc: 'Claude', ratio: '0.8' },
          'GPT expensive': { desc: 'not allowed', ratio: 5 },
          free: { desc: 'free', ratio: 0 },
        },
        ['【新】GPT稳定号池', 'claude混池', 'free']
      )
    ).toEqual([
      { name: 'claude混池', ratio: 0.8 },
      { name: '【新】GPT稳定号池', ratio: 0.36 },
      { name: 'free', ratio: 0 },
    ])
    expect(filterSubscriptionGroups(undefined, ['【新】GPT稳定号池'])).toEqual(
      []
    )
    expect(
      filterSubscriptionGroups({ GPT: { desc: '', ratio: 1 } }, [])
    ).toEqual([])
  })
})

it.each([
  ['NaN comparison', 300, 1155, Number.NaN, 1],
  ['infinite comparison', 300, 1155, Number.POSITIVE_INFINITY, 1],
  ['infinite plan price', Number.POSITIVE_INFINITY, 1155, 0.36, 1],
  ['infinite quota', 300, Number.POSITIVE_INFINITY, 0.36, 1],
  ['infinite recharge price', 300, 1155, 0.36, Number.POSITIVE_INFINITY],
])(
  'hides savings for invalid pricing: %s',
  (_name, price, quota, ratio, unitPrice) => {
    expect(
      computePlanSavings(record({ price_cny: price }, quota), ratio, {
        unitPrice,
      })
    ).toBeNull()
  }
)

it('excludes invalid GPT group ratios instead of advertising a 100% discount', () => {
  expect(
    filterSubscriptionGroups(
      {
        'GPT-invalid': { desc: 'invalid', ratio: Number.POSITIVE_INFINITY },
        'GPT-text': { desc: 'invalid text', ratio: '0.36invalid' },
        'GPT-valid': { desc: 'valid', ratio: 0.36 },
      },
      ['GPT-invalid', 'GPT-text', 'GPT-valid']
    )
  ).toEqual([{ name: 'GPT-valid', ratio: 0.36 }])
})

it('uses the legacy wallet quota multiplier only when there is no explicit plan rate', () => {
  const plan = record({ allowed_channel_types: '' })
  const group = '【新】GPT稳定号池'
  const context = {
    groups: { [group]: { desc: '', ratio: 0.36 } },
    rechargePricing: { unitPrice: 2 },
  }
  const [legacy] = getPlanGroupPrices(plan, context, 0)
  expect(legacy?.planRatio).toBeCloseTo((300 / 1155 / 2) * 0.36)
  const [explicit] = getPlanGroupPrices(
    {
      ...plan,
      plan: { ...plan.plan, group_billing_rules: { [group]: 'plan' } },
    },
    context,
    0
  )
  expect(explicit?.planRatio).toBeCloseTo(300 / 1155 / 2)
})
