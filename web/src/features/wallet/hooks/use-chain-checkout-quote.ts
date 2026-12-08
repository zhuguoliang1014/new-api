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
  CryptoAssetId,
  USDTNetworkId,
  USDTRechargeInfo,
} from '../types'

interface CheckoutQuoteInput {
  network: USDTNetworkId
  asset: CryptoAssetId
  creditAmount?: number
  planId?: number
  expectedPriceCNY?: number
}

export interface ChainCheckoutQuote {
  base_amount: string
  credit_usd: string
  market?: Pick<
    USDTRechargeInfo,
    'asset_cny' | 'quote_source' | 'quote_updated_at'
  >
}

export function useChainCheckoutQuote(
  input: CheckoutQuoteInput,
  enabled: boolean
) {
  const userId = useAuthStore((state) => state.auth.user?.id)
  return useQuery({
    queryKey: [
      'merchant-payment-quote',
      userId,
      input.network,
      input.asset,
      input.planId,
      input.expectedPriceCNY,
      input.creditAmount,
    ],
    enabled,
    staleTime: 30_000,
    refetchInterval: 60_000,
    queryFn: async ({ signal }) => {
      const request = {
        network: input.network,
        asset: input.asset,
        ...(input.planId
          ? {
              plan_id: input.planId,
              expected_price_cny: input.expectedPriceCNY,
            }
          : { credit_amount: String(input.creditAmount ?? 0) }),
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
        Number(data.data.base_amount) <= 0
      ) {
        throw createServerError(data, 'Could not load exchange rate')
      }
      return data.data
    },
  })
}
