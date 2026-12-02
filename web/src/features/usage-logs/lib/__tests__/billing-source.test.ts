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
import { describe, expect, test } from 'vitest'

import type {
  PlanRecord,
  SubscriptionPlan,
  UserSubscriptionRecord,
} from '@/features/subscriptions/types'

import {
  shouldShowBillingSource,
  getBillingRatio,
  getPlanDisplayRatio,
} from '../billing-source'

function plan(enabled: boolean): PlanRecord {
  return { plan: { id: 1, enabled } as SubscriptionPlan }
}

const active: UserSubscriptionRecord[] = [
  {
    subscription: {
      id: 7,
      user_id: 3,
      plan_id: 1,
      status: 'active',
      start_time: 0,
      end_time: 1,
      amount_total: 100,
      amount_used: 100,
    },
  },
]

describe('billing source visibility', () => {
  test.each([
    { name: 'no plans exist', plans: [] },
    { name: 'all plans are disabled', plans: [plan(false), plan(false)] },
    { name: 'plans failed to load', plans: undefined },
  ])('hides icons for admins when $name', ({ plans }) => {
    expect(
      shouldShowBillingSource({
        isAdmin: true,
        plans,
        subscriptions: undefined,
      })
    ).toBe(false)
  })

  test('shows icons for admins when at least one plan is enabled', () => {
    expect(
      shouldShowBillingSource({
        isAdmin: true,
        plans: [plan(false), plan(true)],
        subscriptions: undefined,
      })
    ).toBe(true)
  })

  test('hides icons for a user without an active subscription', () => {
    expect(
      shouldShowBillingSource({
        isAdmin: false,
        plans: [plan(true)],
        subscriptions: [],
      })
    ).toBe(false)
  })

  test('shows icons for an active subscription even when the system has no enabled plans', () => {
    expect(
      shouldShowBillingSource({
        isAdmin: false,
        plans: [],
        subscriptions: active,
      })
    ).toBe(true)
  })

  test('shows icons for a user with an active subscription when enabled plans exist', () => {
    expect(
      shouldShowBillingSource({
        isAdmin: false,
        plans: [plan(true)],
        subscriptions: active,
      })
    ).toBe(true)
  })
})

describe('recorded billing multiplier', () => {
  test('shows the effective wallet price from the frozen subscription conversion', () => {
    const other = {
      billing_source: 'subscription' as const,
      billing_ratio_source: 'subscription_wallet' as const,
      billing_group_ratio: 1.2,
      subscription_purchase_ratio: 0.25,
      user_group_ratio: 0.3,
    }
    expect(getBillingRatio(other).restricted).toBe(true)
    expect(getBillingRatio(other).value).toBe(1.2)
    expect(getPlanDisplayRatio(other)).toBe(0.3)
  })

  test.each([
    {
      name: 'restricted subscription overrides stale group discount',
      other: {
        billing_source: 'subscription',
        billing_ratio_source: 'subscription_unit',
        billing_group_ratio: 1,
        user_group_ratio: 0.36,
        group_ratio: 0.36,
      },
      value: 1,
      restricted: true,
    },
    {
      name: 'configured subscription ratio overrides stale group discount',
      other: {
        billing_source: 'subscription',
        billing_ratio_source: 'subscription_plan',
        billing_group_ratio: 0.75,
        group_ratio: 0.36,
      },
      value: 0.75,
      restricted: true,
    },
    {
      name: 'general subscription retains discount',
      other: {
        billing_source: 'subscription',
        billing_ratio_source: 'api_group',
        billing_group_ratio: 0.36,
      },
      value: 0.36,
      restricted: false,
    },
    {
      name: 'free wallet retains explicit zero',
      other: {
        billing_source: 'wallet',
        billing_group_ratio: 0,
        group_ratio: 0.36,
      },
      value: 0,
      restricted: false,
    },
    {
      name: 'historical subscription is not assumed to be restricted',
      other: {
        billing_source: 'subscription',
        user_group_ratio: 0.36,
        group_ratio: 1,
      },
      value: 0.36,
      restricted: false,
    },
    {
      name: 'invalid recorded rate falls back to valid historical rate',
      other: { billing_group_ratio: -1, group_ratio: 0.36 },
      value: 0.36,
      restricted: false,
    },
    {
      name: 'missing metadata stays unknown',
      other: null,
      value: undefined,
      restricted: false,
    },
  ])('$name', ({ other, value, restricted }) => {
    expect(
      getBillingRatio(other as Parameters<typeof getBillingRatio>[0])
    ).toMatchObject({ value, restricted })
  })
})

describe('purchased plan multiplier', () => {
  test('shows the purchase rate while leaving the quota deduction rate at one', () => {
    const other = {
      billing_source: 'subscription',
      billing_ratio_source: 'subscription_unit' as const,
      billing_group_ratio: 1,
      subscription_purchase_ratio: 0.18,
      user_group_ratio: 0.36,
    }
    expect(getPlanDisplayRatio(other)).toBe(0.18)
    expect(getBillingRatio(other).value).toBe(1)
  })

  test('includes a configured quota deduction multiplier in the effective plan rate', () => {
    expect(
      getPlanDisplayRatio({
        billing_source: 'subscription',
        billing_ratio_source: 'subscription_plan',
        billing_group_ratio: 0.75,
        subscription_purchase_ratio: 0.2,
      })
    ).toBe(0.15)
  })

  test.each([undefined, 0, -1, Number.NaN, Infinity])(
    'keeps unknown or invalid purchase rate %s hidden',
    (ratio) => {
      expect(
        getPlanDisplayRatio({
          billing_source: 'subscription',
          billing_ratio_source: 'subscription_unit',
          billing_group_ratio: 1,
          subscription_purchase_ratio: ratio,
          user_group_ratio: 0.36,
        })
      ).toBeUndefined()
    }
  )

  test('does not apply subscription purchase metadata to a wallet log', () => {
    expect(
      getPlanDisplayRatio({
        billing_source: 'wallet',
        billing_group_ratio: 0.36,
        subscription_purchase_ratio: 0.18,
      })
    ).toBeUndefined()
  })
})
