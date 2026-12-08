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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { ReferralProgram } from '..'

const originalConfig = useSystemConfigStore.getState().config

afterEach(() => {
  useAuthStore.getState().auth.reset()
  useSystemConfigStore.setState({ config: originalConfig })
})

function renderReferrals(
  options: {
    pending?: number
    compliance?: boolean
    rewardPercent?: number
    failSummary?: boolean
  } = {}
) {
  useAuthStore.getState().auth.setUser({ id: 7, username: 'inviter', role: 1 })
  useSystemConfigStore.setState({
    config: { ...originalConfig, currency: DEFAULT_CURRENCY_CONFIG },
  })
  const wallet = {
    id: 7,
    username: 'inviter',
    quota: 10_000_000,
    aff_quota: options.pending ?? 2_500_000,
    aff_count: 108,
    aff_history_quota: 6_500_000,
  }
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/user/self') {
      return {
        data: options.failSummary
          ? { success: false, message: 'Could not load account' }
          : { success: true, data: wallet },
      }
    }
    if (url === '/api/user/topup/info') {
      return {
        data: {
          success: true,
          data: {
            referral_reward_percent: options.rewardPercent ?? 5,
            payment_compliance_confirmed: options.compliance ?? true,
          },
        },
      }
    }
    return { data: { success: true, data: 'INVITE7' } }
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ReferralProgram />
    </QueryClientProvider>
  )
  return { wallet, client }
}

it('shows a dedicated referral page with four metrics, real invitation data and no wallet tabs', async () => {
  renderReferrals()
  expect(
    screen.getByRole('heading', { name: 'Referral Program' })
  ).toBeVisible()
  expect(await screen.findByText('5%')).toBeVisible()
  expect(screen.getByText('108')).toBeVisible()
  expect(screen.getByText('$5')).toBeVisible()
  expect(screen.getByText('$13')).toBeVisible()
  expect(
    screen.getByRole('textbox', { name: 'Your referral code' })
  ).toHaveValue('INVITE7')
  expect(
    screen.getByRole('textbox', { name: 'Your Referral Link' })
  ).toHaveValue(`${window.location.origin}/sign-up?aff=INVITE7`)
  expect(
    screen.queryByRole('tablist', { name: 'Wallet' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Wallet' })
  ).not.toBeInTheDocument()
})

it('copies the existing invitation code and registration link', async () => {
  const user = userEvent.setup()
  const writeText = vi.spyOn(navigator.clipboard, 'writeText')
  renderReferrals()
  await screen.findByText('5%')
  await user.click(screen.getByRole('button', { name: 'Copy referral code' }))
  await waitFor(() => expect(writeText).toHaveBeenCalledWith('INVITE7'))
  await user.click(screen.getByRole('button', { name: 'Copy referral link' }))
  await waitFor(() =>
    expect(writeText).toHaveBeenCalledWith(
      `${window.location.origin}/sign-up?aff=INVITE7`
    )
  )
})

it.each([
  { pending: 0, compliance: true },
  { pending: 4999, compliance: true },
  { pending: 2_500_000, compliance: false },
])(
  'disables transfers below USD 0.01 or when disabled by the server: %j',
  async (options) => {
    renderReferrals(options)
    expect(
      await screen.findByRole('button', { name: 'Transfer to Balance' })
    ).toBeDisabled()
  }
)

it('transfers through the existing endpoint and refreshes the shared balance cache', async () => {
  const user = userEvent.setup()
  const { wallet, client } = renderReferrals()
  const post = vi.spyOn(api, 'post').mockImplementation(async () => {
    wallet.aff_quota = 0
    wallet.quota = 12_500_000
    return { data: { success: true } }
  })
  await user.click(
    await screen.findByRole('button', { name: 'Transfer to Balance' })
  )
  const dialog = screen.getByRole('dialog', { name: 'Transfer Rewards' })
  expect(
    within(dialog).getByRole('spinbutton', { name: 'Transfer Amount (USD)' })
  ).toHaveValue(5)
  await user.click(within(dialog).getByRole('button', { name: 'Transfer' }))
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  expect(post).toHaveBeenCalledOnce()
  expect(post).toHaveBeenCalledWith('/api/user/aff_transfer', {
    quota: 2_500_000,
  })
  expect(client.getQueryData(['wallet', 'summary', 7])).toEqual(wallet)
  expect(
    screen.getByRole('button', { name: 'Transfer to Balance' })
  ).toBeDisabled()
})

it('keeps pending rewards and the dialog when a transfer fails', async () => {
  const user = userEvent.setup()
  renderReferrals()
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: false, message: 'Transfer failed' },
  })
  await user.click(
    await screen.findByRole('button', { name: 'Transfer to Balance' })
  )
  const dialog = screen.getByRole('dialog', { name: 'Transfer Rewards' })
  await user.click(within(dialog).getByRole('button', { name: 'Transfer' }))
  await waitFor(() =>
    expect(
      within(dialog).getByRole('button', { name: 'Transfer' })
    ).toBeEnabled()
  )
  expect(dialog).toBeVisible()
  expect(within(dialog).getByText('$5')).toBeVisible()
})

it('offers retry instead of displaying invented zero statistics when account loading fails', async () => {
  renderReferrals({ failSummary: true })
  expect(await screen.findByRole('button', { name: 'Retry' })).toBeVisible()
  expect(screen.queryByText('Rewards to transfer')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Transfer to Balance' })
  ).not.toBeInTheDocument()
})
