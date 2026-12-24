import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { parseCampaign } from '../lib/recharge-campaign'
import { RechargeCampaignSection } from '../recharge-campaign-section'

vi.mock('../../components/form-navigation-guard', () => ({
  FormNavigationGuard: () => null,
}))

it('saves a reusable example only on explicit save, preserving payment switches', async () => {
  const save = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const actions = document.createElement('div')
  document.body.append(actions)
  try {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SettingsPageProvider actionsContainer={actions}>
          <RechargeCampaignSection value='{}' />
        </SettingsPageProvider>
      </QueryClientProvider>
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Use 5% / 10% / 15% example' })
    )
    expect(
      screen.getByRole('switch', { name: 'Enable campaign' })
    ).not.toBeChecked()
    await userEvent.click(
      screen.getByRole('switch', { name: 'Enable campaign' })
    )
    await userEvent.click(screen.getByRole('switch', { name: 'USDT' }))
    fireEvent.change(
      screen.getByRole('spinbutton', { name: /Bonus freeze cards/ }),
      { target: { value: '1' } }
    )
    const mins = screen.getAllByRole('spinbutton', {
      name: 'Minimum payment (CNY)',
    })
    expect(mins.map((input) => (input as HTMLInputElement).value)).toEqual([
      '0',
      '100.01',
      '2000',
    ])
    fireEvent.change(mins[1], { target: { value: '0' } })
    await userEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
    expect(await screen.findByText(/Invalid recharge campaign/)).toBeVisible()
    expect(save).not.toHaveBeenCalled()
    fireEvent.change(mins[1], { target: { value: '100.01' } })
    await userEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() => expect(save).toHaveBeenCalledOnce())
    const [path, body] = save.mock.calls[0] as [
      string,
      { key: string; value: string },
    ]
    expect(path).toBe('/api/option/')
    expect(body.key).toBe('RechargeCampaign')
    expect(JSON.parse(body.value)).toEqual({
      enabled: true,
      fiat: true,
      usdt: false,
      subscription_freeze_cards: 1,
      starts_at: 0,
      ends_at: 0,
      tiers: [
        { min_amount: 0, bonus_percent: 5 },
        { min_amount: 100.01, bonus_percent: 10 },
        { min_amount: 2000, bonus_percent: 15 },
      ],
    })
  } finally {
    actions.remove()
    save.mockRestore()
  }
})

it('rejects invalid persisted campaign settings', () => {
  expect(parseCampaign('{"subscription_freeze_cards":1.5}')).toBeNull()
  expect(parseCampaign('{')).toBeNull()
  expect(parseCampaign('{"enabled":true}')).toBeNull()
  expect(parseCampaign('{"starts_at":100,"ends_at":100}')).toBeNull()
  expect(
    parseCampaign('{"tiers":[{"min_amount":0,"bonus_percent":100.01}]}')
  ).toBeNull()
  expect(
    parseCampaign('{"tiers":[{"min_amount":0.001,"bonus_percent":5}]}')
  ).toBeNull()
})
