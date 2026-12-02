import { render, screen, within } from '@testing-library/react'
import { expect, it } from 'vitest'

import { subscriptionPlanSchema } from '@/features/subscriptions/types'

import { SubscriptionGroupPricing } from '../subscription-group-pricing'

const plan = subscriptionPlanSchema.parse({
  id: 1,
  title: 'Mixed subscription',
  price_amount: 100,
  price_cny: 100,
  duration_unit: 'month',
  duration_value: 1,
  quota_reset_period: 'never',
  enabled: true,
  sort_order: 0,
  max_purchase_per_user: 0,
  total_amount: 200000000,
  billing_ratio: 1.5,
  allowed_groups: ['stable', 'ultrafast'],
})

it('keeps the simple group list for existing plans without wallet pricing', () => {
  render(<SubscriptionGroupPricing plan={plan} />)
  expect(
    screen.getByText('Subscription groups: stable、ultrafast')
  ).toBeVisible()
  expect(screen.queryByRole('definition')).not.toBeInTheDocument()
})

it('explains the different charges for mixed groups without claiming a second discount', () => {
  render(
    <SubscriptionGroupPricing
      plan={{ ...plan, group_billing_rules: { ultrafast: 'wallet' } }}
    />
  )
  const list = screen.getByLabelText('Subscription group pricing')
  expect(within(list).getByText('stable')).toBeVisible()
  expect(within(list).getByText('Plan quota ×1.5')).toBeVisible()
  expect(within(list).getByText('ultrafast')).toBeVisible()
  expect(within(list).getByText('Same price as wallet')).toBeVisible()
  expect(
    screen.getByText(
      'Wallet-priced groups use your special price when available and convert the charge to subscription quota.'
    )
  ).toBeVisible()
})
