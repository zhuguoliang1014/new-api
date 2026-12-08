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
import type { CryptoAsset, USDTNetworkId, USDTOrder } from '../types'

export function getCryptoPreviewAddress(network: USDTNetworkId): string {
  return network === 'trc20'
    ? 'T9yD14Nj9j7xAB4dbGeiX9h8unkKHxuWwb'
    : '0x0000000000000000000000000000000000000000'
}

export function createUSDTPreviewOrder(
  amount: string,
  network: USDTNetworkId,
  asset: CryptoAsset,
  rate: string
): USDTOrder {
  return {
    trade_no: `LOCAL-PREVIEW-${network}-${asset.id}-${Date.now()}`,
    network,
    asset: asset.id,
    address: getCryptoPreviewAddress(network),
    amount: Number(amount).toFixed(asset.precision),
    credit_usd: (Number(amount) * Number(rate)).toFixed(6),
    status: 'pending',
    expires_at: Math.floor(Date.now() / 1000) + 1800,
    tx_hash: '',
    review_required: false,
    review_tx: '',
  }
}
