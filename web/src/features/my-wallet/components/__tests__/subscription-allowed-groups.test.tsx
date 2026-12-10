import { render, screen, within } from '@testing-library/react'
import { expect, it } from 'vitest'

import { SubscriptionAllowedGroups } from '@/features/subscriptions/components/subscription-allowed-groups'

it('lists every applicable group and explains how to select it', () => {
  render(
    <SubscriptionAllowedGroups
      groups={['stable', 'ultrafast']}
      showInstructions
    />
  )
  expect(screen.getByText('Applicable groups')).toBeVisible()
  expect(
    within(screen.getByRole('list')).getAllByRole('listitem')
  ).toHaveLength(2)
  const stableBadge = screen.getByText('stable').closest('[data-slot=badge]')
  expect(stableBadge).toBeVisible()
  expect(stableBadge).toHaveClass('rounded-[4px]')
  expect(stableBadge).toHaveAttribute('data-variant', 'outline')
  expect(screen.getByText('ultrafast')).toBeVisible()
  expect(
    screen.getByText('Choose one of these groups in your API key settings.')
  ).toBeVisible()
  expect(
    screen.queryByText('Unavailable in key settings')
  ).not.toBeInTheDocument()
})

it.each([undefined, null])('uses the legacy default for %j', (groups) => {
  render(<SubscriptionAllowedGroups groups={groups} />)
  expect(screen.getByText('【新】GPT稳定号池')).toBeVisible()
})

it('keeps an explicit empty list distinct from the legacy default', () => {
  render(<SubscriptionAllowedGroups groups={[]} />)
  expect(
    screen.getByText('This plan has no eligible API key groups.')
  ).toBeVisible()
  expect(screen.queryByRole('list')).not.toBeInTheDocument()
})

it('warns when none of the plan groups are currently selectable', () => {
  render(
    <SubscriptionAllowedGroups
      groups={['stable', 'ultrafast']}
      selectableGroups={{ other: {} }}
      showInstructions
    />
  )
  expect(screen.getAllByText('Unavailable in key settings')).toHaveLength(2)
  expect(
    screen.getByText(
      'None of these groups appear in your API key settings. Check access before paying.'
    )
  ).toBeVisible()
  expect(
    screen.queryByText('Choose one of these groups in your API key settings.')
  ).not.toBeInTheDocument()
})
