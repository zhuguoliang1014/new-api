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
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { I18nextProvider } from 'react-i18next'
import { expect, it, vi } from 'vitest'

import i18n from '@/i18n/config'

import { listAdminLotteryPools, listAdminLotteryRecords } from '../api'
import { RecordsTab } from '../components/records-tab'

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: { quota_per_unit: 500000 } }),
}))
vi.mock('../api', () => ({
  listAdminLotteryPools: vi.fn(),
  listAdminLotteryRecords: vi.fn(),
}))

function renderRecords(now: string) {
  vi.spyOn(Date, 'now').mockReturnValue(Date.parse(now))
  vi.mocked(listAdminLotteryPools).mockResolvedValue([])
  vi.mocked(listAdminLotteryRecords).mockResolvedValue({
    items: [],
    total: 0,
    page: 1,
    page_size: 20,
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <RecordsTab />
      </I18nextProvider>
    </QueryClientProvider>
  )
  return screen.getByLabelText('Select pool date')
}

it.each([
  ['2026-12-31T15:59:59Z', '2026-12-31'],
  ['2026-12-31T16:00:00Z', '2027-01-01'],
])(
  'opens at %s with the current UTC+8 date %s selected and queried',
  async (now, expected) => {
    const date = renderRecords(now)
    expect(date).toHaveValue(expected)
    await screen.findByText('No draw records found')
    expect(listAdminLotteryRecords).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({ p: 1, period_date: expected })
    )
  }
)

it('keeps a chosen day when filtering winners and allows clearing the date for all days', async () => {
  const user = userEvent.setup()
  const date = renderRecords('2026-12-31T01:00:00Z')
  fireEvent.change(date, { target: { value: '2026-12-25' } })
  await user.click(screen.getByRole('switch', { name: 'Winners Only' }))
  expect(date).toHaveValue('2026-12-25')
  await waitFor(() =>
    expect(listAdminLotteryRecords).toHaveBeenLastCalledWith(
      expect.objectContaining({
        p: 1,
        period_date: '2026-12-25',
        won_only: true,
      })
    )
  )
  fireEvent.change(date, { target: { value: '' } })
  await waitFor(() =>
    expect(listAdminLotteryRecords).toHaveBeenLastCalledWith(
      expect.objectContaining({ p: 1, period_date: undefined, won_only: true })
    )
  )
})
