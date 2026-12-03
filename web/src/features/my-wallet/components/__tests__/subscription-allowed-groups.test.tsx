import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'

import { SubscriptionAllowedGroups } from '../subscription-allowed-groups'

it('lists every applicable group', () => {
  render(<SubscriptionAllowedGroups groups={['stable', 'ultrafast']} />)
  expect(
    screen.getByText('Subscription groups: stable、ultrafast')
  ).toBeVisible()
})

it.each([{ groups: undefined }, { groups: null }, { groups: [] }])(
  'uses the legacy default for %j',
  ({ groups }) => {
    render(<SubscriptionAllowedGroups groups={groups} />)
    expect(
      screen.getByText('Subscription groups: 【新】GPT稳定号池')
    ).toBeVisible()
  }
)
