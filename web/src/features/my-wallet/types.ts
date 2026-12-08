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
import type { TopupInfo } from '@/features/wallet/types'

export type * from '@/features/wallet/types'

export interface MyWalletTopupInfo extends TopupInfo {
  enable_hupijiao_topup?: boolean
  hupijiao_min_topup?: number
  hupijiao_min_recharge_amount?: number
  hupijiao_price?: number
  hupijiao_amount_options?: number[] | string
  hupijiao_discount?: Record<number, number> | string
}

export type HupijiaoPaymentData = {
  order_id?: string
  qrcode_url?: string
  pay_url?: string
  trade_no?: string
  create_time?: number
  paid?: boolean
}

export type HupijiaoPaymentResponse = {
  success?: boolean
  message?: string
  data?: HupijiaoPaymentData
}

export type HupijiaoOrderStatusResponse = {
  success?: boolean
  message?: string
  data?: {
    status?: string
    paid?: boolean
  }
}
