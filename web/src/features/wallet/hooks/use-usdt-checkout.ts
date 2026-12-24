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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'

import { useIsMobile } from '@/hooks/use-mobile'
import { api } from '@/lib/api'
import { createServerError } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { isCheckoutURL } from '../lib/usdt'
import type { ApiResponse, USDTCheckoutNetwork, USDTOrder } from '../types'
import {
  chainQuoteKey,
  type ChainCheckoutQuote,
} from './use-chain-checkout-quote'

type Request = { amount: number; network: USDTCheckoutNetwork; bonus?: number }

function openCheckoutWindow() {
  const width = Math.min(1250, (screen.availWidth || window.innerWidth) - 40)
  const height = Math.min(900, (screen.availHeight || window.innerHeight) - 40)
  const left = Math.max(0, Math.floor((screen.availWidth - width) / 2))
  const top = Math.max(0, Math.floor((screen.availHeight - height) / 2))
  const popup = window.open(
    'about:blank',
    '_blank',
    `width=${width},height=${height},left=${left},top=${top},scrollbars=yes,resizable=yes`
  )
  if (popup) popup.opener = null
  return popup
}

export function useUSDTCheckout(demo = false) {
  const mobile = useIsMobile()
  const queryClient = useQueryClient()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const preview =
    demo &&
    import.meta.env.DEV &&
    ['localhost', '127.0.0.1', '[::1]'].includes(window.location.hostname)
  const submitting = useRef(false)
  const create = useMutation({
    retry: false,
    mutationFn: async ({
      amount,
      network,
      bonus,
    }: Request): Promise<USDTOrder> => {
      const request = {
        network,
        asset: 'USDT',
        amount_cny: String(amount),
        ...(bonus !== undefined ? { expected_bonus_usd: bonus } : {}),
      } as const
      if (preview) {
        const { data } = await api.post<ApiResponse<ChainCheckoutQuote>>(
          '/api/user/chain-payment/quote',
          request
        )
        if (!data.success || !data.data) {
          throw createServerError(data, 'USDT recharge is unavailable')
        }
        return {
          ...data.data,
          asset: 'USDT',
          network,
          trade_no: 'LOCAL-PREVIEW',
          address: '',
          amount: data.data.base_amount,
          status: 'pending',
          expires_at: Math.floor(Date.now() / 1000) + 1800,
          tx_hash: '',
          review_required: false,
          review_tx: '',
        }
      }
      const { data } = await api.post<ApiResponse<USDTOrder>>(
        '/api/user/chain-payment',
        request
      )
      if (!data.success || !data.data) {
        throw createServerError(data, 'USDT recharge is unavailable')
      }
      const order = data.data
      if (
        order.network !== network ||
        order.asset !== 'USDT' ||
        !order.trade_no ||
        !/^0x[0-9a-fA-F]{40}$/.test(order.address) ||
        !/^\d{1,6}(?:\.\d{1,6})?$/.test(order.amount) ||
        Number(order.amount) <= 0 ||
        (order.plan_id ?? 0) !== 0 ||
        Number(order.amount_cny) !== amount ||
        order.review_required ||
        order.status !== 'pending' ||
        !(order.expires_at * 1000 > Date.now()) ||
        !isCheckoutURL(order.pay_url)
      ) {
        throw new Error('USDT recharge is unavailable')
      }
      return order
    },
  })
  function start(amount: number, network: USDTCheckoutNetwork) {
    if (submitting.current || create.isPending || create.data) return
    submitting.current = true
    // Reserve the window on the click, before waiting for the gateway. Mobile
    // browsers and blocked popups continue in the current tab, as in sub2.
    let popup: Window | null = null
    if (!mobile && !preview) {
      try {
        popup = openCheckoutWindow()
      } catch {
        // A browser policy can disable popup creation. Use the current tab.
      }
    }
    const quote = queryClient.getQueryData<ChainCheckoutQuote>(
      chainQuoteKey(userId, network, amount)
    )
    create.mutate(
      { amount, network, bonus: quote ? Number(quote.bonus_usd) : undefined },
      {
        onSuccess(order) {
          if (!preview && order.pay_url) {
            if (popup && !popup.closed) popup.location.replace(order.pay_url)
            else window.location.assign(order.pay_url)
          }
        },
        onError() {
          popup?.close()
        },
        onSettled() {
          submitting.current = false
        },
      }
    )
  }
  return {
    start,
    preview,
    order: create.data,
    pending: create.isPending,
    error: create.error,
    reset: create.reset,
  }
}
