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
import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { beforeEach, expect, it, vi } from 'vitest'

import type { UserSubscriptionRecord } from '@/features/subscriptions/types'
import en from '@/i18n/locales/en.json'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'

import { UserInfoDialog } from '../dialogs/user-info-dialog'

const now = Date.parse('2026-11-30T04:00:00Z') / 1000
const frozenAt = Date.parse('2026-11-26T07:21:48Z') / 1000

function subscription(
  id: number,
  status: string,
  endTime = now + 26 * 86400
): UserSubscriptionRecord {
  return {
    plan_title: `${status} plan`,
    subscription: {
      id,
      user_id: 1,
      plan_id: 43,
      status,
      start_time: frozenAt - 14,
      end_time: endTime,
      frozen_at: status === 'frozen' ? frozenAt : 0,
      amount_total: 190000000,
      amount_used: 0,
    },
  }
}

async function renderSubscriptions(records: UserSubscriptionRecord[]) {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/user/1') {
      return {
        data: {
          success: true,
          data: {
            id: 1,
            username: 'subscriber',
            quota: 0,
            used_quota: 0,
            request_count: 0,
          },
        },
      }
    }
    if (url === '/api/subscription/admin/users/1/subscriptions') {
      return { data: { success: true, data: records } }
    }
    throw new Error(`Unexpected API request: ${url}`)
  })
  const i18n = createInstance()
  await i18n.init({
    lng: 'en',
    fallbackLng: 'en',
    resources: { en, zh },
    interpolation: { escapeValue: false },
  })
  render(
    <I18nextProvider i18n={i18n}>
      <UserInfoDialog userId={1} open onOpenChange={() => undefined} />
    </I18nextProvider>
  )
  await screen.findByText('subscriber')
  return i18n
}

beforeEach(() => {
  vi.spyOn(Date, 'now').mockReturnValue(now * 1000)
})

it('shows active and frozen subscriptions together without counting frozen as expired', async () => {
  await renderSubscriptions([
    subscription(179, 'active'),
    subscription(188, 'frozen'),
  ])

  expect(screen.getByText('active plan')).toBeVisible()
  expect(screen.getByText('1 active')).toBeVisible()
  expect(screen.getByText('frozen plan')).toBeVisible()
  expect(screen.getByText('Frozen')).toBeVisible()
  expect(screen.getByText('1 frozen')).toBeVisible()
  expect(screen.getAllByText('Remaining $380')).toHaveLength(2)
  const frozenDate = screen.getByText(/Frozen since/)
  expect(frozenDate).toHaveTextContent(
    new Date(frozenAt * 1000).toLocaleDateString('en')
  )
  expect(screen.queryByText('Expired')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', {
      name: /Subscription History|Show expired subscriptions/,
    })
  ).not.toBeInTheDocument()
})

it('keeps a frozen subscription visible after its original end date passes', async () => {
  await renderSubscriptions([subscription(188, 'frozen', now - 86400)])

  expect(screen.getByText('frozen plan')).toBeVisible()
  expect(screen.getByText('Frozen')).toBeVisible()
  expect(screen.getByText('1 frozen')).toBeVisible()
  expect(screen.queryByText('Expired')).not.toBeInTheDocument()
  expect(screen.queryByText(/Expired at/)).not.toBeInTheDocument()
})

it('keeps expired and cancelled subscriptions in expandable history alongside visible frozen subscriptions', async () => {
  await renderSubscriptions([
    subscription(1, 'frozen'),
    subscription(2, 'expired', now - 86400),
    subscription(3, 'cancelled'),
  ])

  const history = screen.getByRole('button', {
    name: 'Subscription History (2)',
  })
  expect(history).toHaveAttribute('aria-expanded', 'false')
  expect(screen.getByText('Frozen')).toBeVisible()
  expect(screen.queryByText('expired plan')).not.toBeInTheDocument()
  expect(screen.queryByText('cancelled plan')).not.toBeInTheDocument()
  await userEvent.click(history)
  expect(history).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByText('expired plan')).toBeVisible()
  expect(screen.getByText('Expired')).toBeVisible()
  expect(screen.getByText('cancelled plan')).toBeVisible()
  expect(screen.getByText('Cancelled')).toBeVisible()
})

it('moves an active subscription into history when it reaches its exact end time', async () => {
  await renderSubscriptions([subscription(1, 'active', now)])

  const history = screen.getByRole('button', {
    name: 'Subscription History (1)',
  })
  expect(screen.queryByText('1 active')).not.toBeInTheDocument()
  await userEvent.click(history)
  expect(screen.getByText('Expired')).toBeVisible()
})

it('does not invent a freeze date when an older frozen record has no timestamp', async () => {
  const record = subscription(1, 'frozen')
  record.subscription.frozen_at = 0
  await renderSubscriptions([record])

  expect(screen.getByText('Frozen')).toBeVisible()
  expect(
    screen.queryByText(/Frozen since|Expired at|Until/)
  ).not.toBeInTheDocument()
})

it('switches frozen status, summary and freeze date labels to Chinese', async () => {
  const i18n = await renderSubscriptions([subscription(1, 'frozen')])
  await act(() => i18n.changeLanguage('zh'))

  const dialog = within(screen.getByRole('dialog'))
  expect(await dialog.findByText('已冻结')).toBeVisible()
  expect(dialog.getByText('1 个已冻结')).toBeVisible()
  expect(dialog.getByText(/冻结于/)).toHaveTextContent(
    new Date(frozenAt * 1000).toLocaleDateString('zh')
  )
  expect(dialog.queryByText('已过期')).not.toBeInTheDocument()
})

it('omits subscription counts and history when the user has no subscriptions', async () => {
  await renderSubscriptions([])

  expect(screen.queryByText('Subscriptions')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: /Subscription History/ })
  ).not.toBeInTheDocument()
})
