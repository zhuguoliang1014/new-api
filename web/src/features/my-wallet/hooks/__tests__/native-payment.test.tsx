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
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import * as paymentLib from '@/features/wallet/lib'
import { api } from '@/lib/api'

import { useMyWallet } from '../use-my-wallet'

const info = {
  enable_online_topup: true,
  enable_hupijiao_topup: true,
  enable_stripe_topup: false,
  min_topup: 10,
  stripe_min_topup: 1,
  pay_methods: [{ type: 'alipay', name: 'Alipay' }],
  amount_options: [30, 50],
  discount: { '50': 0.95 },
  hupijiao_amount_options: [100],
}

afterEach(() => vi.restoreAllMocks())

it.each([true, false])(
  'uses native amount and checkout APIs when Epay is enabled (old gateway enabled: %s)',
  async (oldGatewayEnabled) => {
    vi.spyOn(api, 'get').mockImplementation(async (url) => ({
      data: {
        success: true,
        data:
          url === '/api/user/topup/info'
            ? { ...info, enable_hupijiao_topup: oldGatewayEnabled }
            : {},
      },
    }))
    const post = vi.spyOn(api, 'post').mockImplementation(async (url) => ({
      data:
        url === '/api/user/amount'
          ? { message: 'success', data: '30.00' }
          : {
              message: 'success',
              url: 'https://pay.example/submit.php',
              data: { out_trade_no: 'native-order' },
            },
    }))
    const submit = vi
      .spyOn(paymentLib, 'submitPaymentForm')
      .mockImplementation(() => {})
    const client = new QueryClient()
    const { result } = renderHook(useMyWallet, {
      wrapper: (props) => (
        <QueryClientProvider client={client}>
          {props.children}
        </QueryClientProvider>
      ),
    })
    await waitFor(() => expect(result.current.topupAmount).toBe(30))
    await waitFor(() => expect(result.current.paymentAmount).toBe(30))
    expect(result.current.presetAmounts.map((p) => p.value)).toEqual([30, 50])
    await act(async () => {
      await result.current.handlePaymentConfirm()
    })
    expect(post).toHaveBeenCalledWith(
      '/api/user/pay',
      { amount: 30, payment_method: 'alipay' },
      { skipBusinessError: true }
    )
    expect(submit).toHaveBeenCalledWith('https://pay.example/submit.php', {
      out_trade_no: 'native-order',
    })
    expect(
      post.mock.calls.some(([url]) => String(url).includes('hupijiao'))
    ).toBe(false)
  }
)

it('keeps the latest quote when an older amount request finishes last', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: { success: true, data: url === '/api/user/topup/info' ? info : {} },
  }))
  let resolveOldQuote!: (value: {
    data: { message: string; data: string }
  }) => void
  const oldQuote = new Promise<{ data: { message: string; data: string } }>(
    (resolve) => {
      resolveOldQuote = resolve
    }
  )
  vi.spyOn(api, 'post').mockImplementation(async (_url, body) => {
    if ((body as { amount: number }).amount === 30) return oldQuote
    return { data: { message: 'success', data: '50.00' } }
  })
  const client = new QueryClient()
  const { result } = renderHook(useMyWallet, {
    wrapper: (props) => (
      <QueryClientProvider client={client}>
        {props.children}
      </QueryClientProvider>
    ),
  })
  await waitFor(() => expect(result.current.topupAmount).toBe(30))
  await act(async () => {
    result.current.handleTopupAmountChange(50)
  })
  await waitFor(() => expect(result.current.paymentAmount).toBe(50))
  await act(async () => {
    resolveOldQuote({ data: { message: 'success', data: '30.00' } })
    await oldQuote
  })
  expect(result.current.paymentAmount).toBe(50)
})

it('does not open payment confirmation when the quoted amount is zero', async () => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: { success: true, data: url === '/api/user/topup/info' ? info : {} },
  }))
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { message: 'success', data: '0.00' },
  })
  const client = new QueryClient()
  const { result } = renderHook(useMyWallet, {
    wrapper: (props) => (
      <QueryClientProvider client={client}>
        {props.children}
      </QueryClientProvider>
    ),
  })
  await waitFor(() => expect(result.current.topupAmount).toBe(30))
  await act(async () => {
    await result.current.handleAlipayClick()
  })
  expect(result.current.confirmDialogOpen).toBe(false)
})

it.each([true, false])(
  'sends the latest CNY and bonus quote when confirming (native %s)',
  async (native) => {
    vi.spyOn(api, 'get').mockImplementation(async (url) => ({
      data: {
        success: true,
        data:
          url === '/api/user/topup/info'
            ? {
                ...info,
                enable_online_topup: native,
                amount_options: [100],
                discount: {},
              }
            : {},
      },
    }))
    let bonus = 5
    const post = vi.spyOn(api, 'post').mockImplementation(async (url) => {
      const credit = { bonus_usd: bonus, credit_usd: 100 + bonus }
      if (url.endsWith('/amount')) {
        return {
          data: native
            ? { message: 'success', data: '100.00', ...credit }
            : { success: true, data: { amount: 100, ...credit } },
        }
      }
      return { data: { success: false, message: 'rejected' } }
    })
    const client = new QueryClient()
    const { result } = renderHook(useMyWallet, {
      wrapper: ({ children }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    })
    await waitFor(() =>
      expect(result.current.fiatQuote).toEqual({
        bonus_usd: 5,
        credit_usd: 105,
      })
    )
    bonus = 0
    await act(async () => {
      await result.current.handleAlipayClick()
    })
    expect(result.current.fiatQuote).toEqual({ bonus_usd: 0, credit_usd: 100 })
    await act(async () => {
      await result.current.handlePaymentConfirm()
    })
    expect(post).toHaveBeenCalledWith(
      native ? '/api/user/pay' : '/api/user/hupijiao/pay',
      {
        amount: 100,
        expected_amount_cny: 100,
        expected_bonus_usd: 0,
        ...(native ? { payment_method: 'alipay' } : {}),
      },
      { skipBusinessError: true }
    )
  }
)
