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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { I18nextProvider } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { getUser, searchUsers } from '@/features/users/api'
import i18n from '@/i18n/config'

import { grantAdminLotteryDraws, listAdminLotteryBatches } from '../api'
import { GrantsTab } from '../components/grants-tab'

vi.mock('@/features/users/api', () => ({
  searchUsers: vi.fn(),
  getUser: vi.fn(),
}))

vi.mock('../api', () => ({
  listAdminLotteryBatches: vi.fn(),
  grantAdminLotteryDraws: vi.fn(),
  createAdminLotteryBatch: vi.fn(),
  toggleAdminLotteryBatch: vi.fn(),
}))

describe('GrantsTab username search picker', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(listAdminLotteryBatches).mockResolvedValue([])
    vi.mocked(grantAdminLotteryDraws).mockResolvedValue({})
    vi.mocked(searchUsers).mockResolvedValue({
      success: true,
      data: {
        items: [
          {
            id: 42,
            username: 'alice_vip',
            display_name: 'Alice',
            email: 'alice@example.com',
          } as never,
        ],
        total: 1,
        page: 1,
        page_size: 10,
      },
    })
  })

  it('searches by username, selects the user, and submits user_id', async () => {
    const user = userEvent.setup()
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })

    render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <GrantsTab />
        </I18nextProvider>
      </QueryClientProvider>
    )

    const grantBtn = screen.getByRole('button', { name: 'Grant Draws' })
    expect(grantBtn).toBeDisabled()

    await user.click(screen.getByRole('combobox', { name: 'Select User' }))
    const input = await screen.findByPlaceholderText(
      'Search by username, email, or ID...'
    )
    await user.type(input, 'alice')

    await waitFor(() => {
      expect(searchUsers).toHaveBeenCalledWith({
        keyword: 'alice',
        status: '1',
        p: 1,
        page_size: 10,
      })
    })
    const option = await screen.findByText('alice_vip (#42)')

    await user.click(option)
    expect(grantBtn).not.toBeDisabled()

    await user.click(grantBtn)
    await waitFor(() => {
      expect(grantAdminLotteryDraws).toHaveBeenCalledWith({
        user_id: 42,
        count: 1,
        expire_days: 7,
        note: '',
      })
    })
  })

  it('finds enabled user by numeric ID and clears selection', async () => {
    vi.mocked(getUser).mockResolvedValue({
      success: true,
      data: {
        id: 77,
        username: 'bob_id',
        display_name: 'Bob',
        email: 'bob@example.com',
        status: 1,
      } as never,
    })
    vi.mocked(searchUsers).mockResolvedValue({
      success: true,
      data: {
        items: [],
        total: 0,
        page: 1,
        page_size: 10,
      },
    })

    const user = userEvent.setup()
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })

    render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <GrantsTab />
        </I18nextProvider>
      </QueryClientProvider>
    )

    const grantBtn = screen.getByRole('button', { name: 'Grant Draws' })
    expect(grantBtn).toBeDisabled()

    await user.click(screen.getByRole('combobox', { name: 'Select User' }))
    const input = await screen.findByPlaceholderText(
      'Search by username, email, or ID...'
    )
    await user.type(input, '77')

    await waitFor(() => {
      expect(getUser).toHaveBeenCalledWith(77)
    })
    const option = await screen.findByText('bob_id (#77)')
    await user.click(option)
    expect(grantBtn).not.toBeDisabled()

    await user.click(screen.getByRole('button', { name: 'Clear selection' }))
    expect(grantBtn).toBeDisabled()
  })

  it('shows error state when searchUsers returns success false', async () => {
    vi.mocked(searchUsers).mockResolvedValue({
      success: false,
      message: 'Forbidden',
    })

    const user = userEvent.setup()
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })

    render(
      <QueryClientProvider client={queryClient}>
        <I18nextProvider i18n={i18n}>
          <GrantsTab />
        </I18nextProvider>
      </QueryClientProvider>
    )

    await user.click(screen.getByRole('combobox', { name: 'Select User' }))
    expect(
      await screen.findByText('Failed to search users')
    ).toBeInTheDocument()
  })
})
