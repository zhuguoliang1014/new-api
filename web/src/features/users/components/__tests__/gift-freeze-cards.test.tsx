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
import type { Row } from '@tanstack/react-table'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import type { User } from '../../types'
import { DataTableRowActions } from '../data-table-row-actions'
import { UserFreezeCardsDrawer } from '../user-freeze-cards-drawer'
import { UsersProvider } from '../users-provider'

const target: User = {
  id: 42,
  username: 'card-owner',
  display_name: 'Card owner',
  role: 1,
  status: 1,
  group: 'default',
  quota: 0,
  used_quota: 0,
  request_count: 0,
}
const giftLabel = 'Gift freeze cards'
const quantity = { name: 'Cards to gift' }
const balance = (count: number) => ({
  data: { success: true, data: { id: 42, freeze_cards: count } },
})

function renderActions(recipient = target) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  useAuthStore.getState().auth.setUser({ id: 9, username: 'admin', role: 10 })
  const get = vi.spyOn(api, 'get').mockResolvedValue(balance(2))
  const post = vi.spyOn(api, 'post').mockResolvedValue(balance(5))
  render(
    <QueryClientProvider client={client}>
      <UsersProvider>
        <DataTableRowActions row={{ original: recipient } as Row<User>} />
        <UserFreezeCardsDrawer />
      </UsersProvider>
    </QueryClientProvider>
  )
  return { get, post, user: userEvent.setup() }
}

async function openDrawer(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: 'Open menu' }))
  await user.click(await screen.findByRole('menuitem', { name: giftLabel }))
  return screen.findByRole('dialog', { name: giftLabel })
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useAuthStore.getState().auth.reset()
})

it('opens the selected account from the menu and applies only the confirmed increment', async () => {
  const { user, get, post } = renderActions()
  expect(get).not.toHaveBeenCalled()
  const drawer = await openDrawer(user)
  expect(drawer).toHaveAccessibleDescription('card-owner (ID: 42)')
  expect(await within(drawer).findByText('2 cards')).toBeVisible()
  expect(get).toHaveBeenCalledWith('/api/user/42')
  const input = screen.getByRole('spinbutton', quantity)
  expect(input).toHaveValue(1)
  await user.clear(input)
  await user.type(input, '3{Enter}')
  const confirm = await screen.findByRole('alertdialog')
  expect(confirm).toHaveAccessibleDescription(/card-owner \(#42\).*3/)
  await user.click(within(confirm).getByRole('button', { name: 'Cancel' }))
  expect(post).not.toHaveBeenCalled()
  expect(await screen.findByText('New balance of 5')).toBeVisible()
  await user.click(screen.getByRole('button', { name: giftLabel }))
  await user.click(await screen.findByRole('button', { name: 'Confirm' }))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(post).toHaveBeenCalledOnce()
  expect(post).toHaveBeenCalledWith('/api/user/manage', {
    id: 42,
    action: 'gift_freeze_cards',
    value: 3,
    expected_freeze_cards: 2,
  })
  get.mockResolvedValue(balance(5))
  await openDrawer(user)
  expect(await screen.findByText('5 cards')).toBeVisible()
  expect(screen.getByRole('spinbutton', quantity)).toHaveValue(1)
})

it('rejects empty, fractional and out-of-range gifts and permits the upper bound', async () => {
  const { user, post } = renderActions()
  await openDrawer(user)
  const input = await screen.findByRole('spinbutton', quantity)
  const submit = screen.getByRole('button', { name: giftLabel })
  for (const value of ['', '0', '-1', '2.5', '1000001']) {
    fireEvent.change(input, { target: { value } })
    await waitFor(() => expect(submit).toBeDisabled())
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByRole('alert')).toBeVisible()
  }
  fireEvent.change(input, { target: { value: '1000000' } })
  await waitFor(() => expect(submit).toBeEnabled())
  expect(input).toHaveAttribute('aria-invalid', 'false')
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(post).not.toHaveBeenCalled()
})

it('prevents a second confirmation while the first gift is pending', async () => {
  const { user, post } = renderActions()
  let finish!: (value: ReturnType<typeof balance>) => void
  post.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve
    })
  )
  await openDrawer(user)
  const submit = screen.getByRole('button', { name: giftLabel })
  await waitFor(() => expect(submit).toBeEnabled())
  await user.click(submit)
  const confirm = await screen.findByRole('button', { name: 'Confirm' })
  await user.dblClick(confirm)
  expect(confirm).toBeDisabled()
  expect(post).toHaveBeenCalledOnce()
  finish(balance(3))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
})

it('keeps the amount, refreshes the balance and requires a new confirmation after a rejected gift', async () => {
  const { get, post, user } = renderActions()
  get.mockResolvedValueOnce(balance(0)).mockResolvedValue(balance(1))
  post.mockResolvedValueOnce({
    data: { success: false, message: 'Balance changed' },
  })
  await openDrawer(user)
  await user.click(
    await screen.findByRole('button', { name: 'Increase quantity' })
  )
  await user.click(screen.getByRole('button', { name: giftLabel }))
  await user.click(await screen.findByRole('button', { name: 'Confirm' }))
  expect(await screen.findByText('1 card')).toBeVisible()
  expect(screen.getByRole('spinbutton', quantity)).toHaveValue(2)
  expect(screen.queryByRole('alertdialog')).toBeNull()
  expect(post).toHaveBeenCalledOnce()
  expect(post).toHaveBeenCalledWith(
    '/api/user/manage',
    expect.objectContaining({ expected_freeze_cards: 0 })
  )
})

it('does not allow gifting on an unknown balance and recovers with retry', async () => {
  const { get, user } = renderActions()
  get.mockResolvedValueOnce({
    data: { success: false, message: 'User unavailable' },
  })
  await openDrawer(user)
  expect(await screen.findByText('User unavailable')).toBeVisible()
  expect(screen.getByRole('button', { name: giftLabel })).toBeDisabled()
  await user.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await screen.findByText('2 cards')).toBeVisible()
  await waitFor(() =>
    expect(screen.getByRole('button', { name: giftLabel })).toBeEnabled()
  )
})

it('disables the gift action for another administrator at the same level', async () => {
  const { user, get } = renderActions({ ...target, role: 10 })
  await user.click(screen.getByRole('button', { name: 'Open menu' }))
  const item = await screen.findByRole('menuitem', { name: giftLabel })
  expect(item).toHaveAttribute('aria-disabled', 'true')
  expect(get).not.toHaveBeenCalled()
})
