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
import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'
import { createServerError } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import type {
  ApiResponse,
  USDTCheckoutNetwork,
  USDTRechargeInfo,
} from '../types'

interface CheckoutQuoteInput {
  network: USDTCheckoutNetwork
  amountCNY: number
}

export interface ChainCheckoutQuote {
  base_amount: string
  credit_usd: string
  bonus_usd: string
  amount_cny: string
  market?: Pick<
    USDTRechargeInfo,
    'asset_cny' | 'quote_source' | 'quote_updated_at'
  >
}

export function chainQuoteKey(
  userId: number | undefined,
  network: USDTCheckoutNetwork,
  amountCNY: number
) {
  return ['merchant-payment-quote', userId, network, amountCNY] as const
}

export function useChainCheckoutQuote(
  input: CheckoutQuoteInput,
  enabled: boolean
) {
  const userId = useAuthStore((state) => state.auth.user?.id)
  return useQuery({
    queryKey: chainQuoteKey(userId, input.network, input.amountCNY),
    enabled,
    staleTime: 30_000,
    refetchInterval: 60_000,
    queryFn: async ({ signal }) => {
      const request = {
        network: input.network,
        asset: 'USDT',
        amount_cny: String(input.amountCNY),
      }
      const { data } = await api.post<ApiResponse<ChainCheckoutQuote>>(
        '/api/user/chain-payment/quote',
        request,
        { signal }
      )
      if (
        !data.success ||
        !data.data ||
        !Number.isFinite(Number(data.data.base_amount)) ||
        Number(data.data.base_amount) <= 0 ||
        Number(data.data.amount_cny) !== input.amountCNY ||
        !Number.isFinite(Number(data.data.credit_usd)) ||
        Number(data.data.credit_usd) <= 0 ||
        !Number.isFinite(Number(data.data.bonus_usd)) ||
        Number(data.data.bonus_usd) < 0
      ) {
        throw createServerError(data, 'Could not load exchange rate')
      }
      return data.data
    },
  })
}
