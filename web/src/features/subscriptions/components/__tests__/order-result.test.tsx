import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SubscriptionOrderResult } from '../subscription-order-result'

const paid = {
  paid: true,
  quantity: 3,
  quick_freeze: { max_quantity: 3, use_freeze_card: true },
  subscription_ids: [81, 72, 33],
  freeze_cards_granted: 6,
  freeze_cards: 6,
  plan_title: 'Monthly Pro',
  freeze_policy: { allowed: false, calendar_available: true },
}

function renderResult(receipt: unknown, qrCheckout = false) {
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: receipt } })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const onClose = vi.fn()
  const onPaid = vi.fn()
  render(
    <QueryClientProvider client={new QueryClient()}>
      <SubscriptionOrderResult
        tradeNo='TEST'
        qrCheckout={qrCheckout}
        onClose={onClose}
        onPaid={onPaid}
      />
    </QueryClientProvider>
  )
  return { get, put, onClose, onPaid, user: userEvent.setup() }
}

test('the return page waits for confirmation and freezes only the selected new subscriptions after consent', async () => {
  const { get, put, onClose, onPaid, user } = renderResult({
    paid: false,
    status: 'pending',
  })
  const refresh = screen.getByRole('button', { name: 'Refresh' })
  await waitFor(() => expect(refresh).toBeEnabled())
  expect(get).toHaveBeenCalledWith(
    '/api/subscription/order/TEST/status',
    expect.anything()
  )
  expect(screen.queryByRole('alertdialog')).toBeNull()
  expect(onPaid).not.toHaveBeenCalled()
  get.mockResolvedValue({ data: { success: true, data: paid } })
  await user.click(refresh)
  expect(await screen.findByText('Monthly Pro × 3')).toBeVisible()
  expect(screen.getByText(/You still have quota on this plan/)).toBeVisible()
  expect(onPaid).toHaveBeenCalledOnce()
  expect(
    screen.getByRole('spinbutton', { name: 'Quantity to freeze' })
  ).toHaveValue(3)
  await user.click(screen.getByRole('button', { name: 'Decrease quantity' }))
  expect(screen.getByText('1 will stay active')).toBeVisible()
  expect(put).not.toHaveBeenCalled()
  await user.click(
    screen.getByRole('button', { name: 'Use 2 cards and freeze' })
  )
  expect(put).toHaveBeenCalledWith('/api/subscription/order/TEST/freeze', {
    subscription_ids: [81, 72],
    use_freeze_card: true,
  })
  await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
})

test('the QR checkout can keep all subscriptions active without spending cards', async () => {
  const { put, onClose, onPaid, user } = renderResult(paid, true)
  await user.click(await screen.findByRole('button', { name: 'Keep active' }))
  expect(onPaid).toHaveBeenCalledOnce()
  expect(onClose).toHaveBeenCalledOnce()
  expect(put).not.toHaveBeenCalled()
})

test('switches an open paid offer to free at Beijing midnight without submitting it', async () => {
  vi.useFakeTimers()
  try {
    const midnight = Date.parse('2027-01-01T00:00:00+08:00') / 1000
    const { get, put, onPaid } = renderResult({
      ...paid,
      freeze_policy: { ...paid.freeze_policy, server_time: midnight - 1 },
    })
    await act(async () => vi.advanceTimersByTimeAsync(50))
    expect(
      screen.getByRole('button', { name: 'Use 3 cards and freeze' })
    ).toBeVisible()
    get.mockResolvedValue({
      data: {
        success: true,
        data: {
          ...paid,
          freeze_policy: {
            allowed: true,
            calendar_available: true,
            server_time: midnight,
          },
          quick_freeze: { max_quantity: 3, use_freeze_card: false },
        },
      },
    })
    await act(async () => vi.advanceTimersByTimeAsync(1500))
    expect(
      screen.getByRole('button', { name: 'Freeze for free' })
    ).toBeVisible()
    expect(onPaid).toHaveBeenCalledOnce()
    expect(put).not.toHaveBeenCalled()
  } finally {
    vi.useRealTimers()
  }
})

test('ignores a stale paid freeze offer when the calendar cannot be checked', async () => {
  const { put, onClose, onPaid } = renderResult({
    ...paid,
    freeze_policy: { allowed: false, calendar_available: false },
  })
  await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
  expect(onPaid).toHaveBeenCalledOnce()
  expect(screen.queryByRole('alertdialog')).toBeNull()
  expect(put).not.toHaveBeenCalled()
})

test('a holiday freeze needs no cards or quantity field when only one new copy is still active', async () => {
  const { put, user } = renderResult({
    ...paid,
    subscription_ids: [81],
    quick_freeze: { max_quantity: 1, use_freeze_card: false },
    freeze_cards: 0,
    freeze_policy: { allowed: true, calendar_available: true },
  })
  const freeze = await screen.findByRole('button', { name: 'Freeze for free' })
  expect(screen.queryByRole('spinbutton')).toBeNull()
  await user.click(freeze)
  expect(put).toHaveBeenCalledWith('/api/subscription/order/TEST/freeze', {
    subscription_ids: [81],
    use_freeze_card: false,
  })
})

test.each([true, false])(
  'finishes a gifted order without a dialog when the server omits quick freeze (QR %s)',
  async (qr) => {
    const { put, onClose, onPaid } = renderResult(
      { ...paid, quick_freeze: undefined },
      qr
    )
    await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
    expect(onPaid).toHaveBeenCalledOnce()
    expect(screen.queryByRole('alertdialog')).toBeNull()
    expect(put).not.toHaveBeenCalled()
  }
)

test('a failed freeze reloads the available cards and requires fresh confirmation', async () => {
  const { get, put, user, onClose } = renderResult(paid)
  const freeze = await screen.findByRole('button', {
    name: 'Use 3 cards and freeze',
  })
  put.mockResolvedValueOnce({
    data: { success: false, message: 'Insufficient freeze cards' },
  })
  get.mockResolvedValue({
    data: {
      success: true,
      data: {
        ...paid,
        freeze_cards: 1,
        quick_freeze: { max_quantity: 1, use_freeze_card: true },
      },
    },
  })
  await user.click(freeze)
  expect(
    await screen.findByRole('button', { name: 'Use 1 card and freeze' })
  ).toBeEnabled()
  expect(screen.getByRole('spinbutton')).toHaveValue(1)
  expect(put).toHaveBeenCalledOnce()
  expect(onClose).not.toHaveBeenCalled()
})
