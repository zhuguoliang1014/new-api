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
export const USDT_PREVIEW_NETWORKS = [
  {
    id: 'bep20',
    name: 'BNB Smart Chain',
    label: 'BEP20',
    address: '0x0000000000000000000000000000000000000000',
  },
  {
    id: 'trc20',
    name: 'TRON',
    label: 'TRC20',
    address: 'T9yD14Nj9j7xAB4dbGeiX9h8unkKHxuWwb',
  },
  {
    id: 'erc20',
    name: 'Ethereum',
    label: 'ERC20',
    address: '0x0000000000000000000000000000000000000000',
  },
] as const

export const USDT_PREVIEW_INFO = {
  enabled: true,
  rate: '0',
  min: 1,
  max: 100,
  order: null,
}

export function createUSDTPreviewOrder(
  amount: string,
  network: (typeof USDT_PREVIEW_NETWORKS)[number],
  rate: string
) {
  return {
    trade_no: `LOCAL-PREVIEW-${network.label}-${Date.now()}`,
    address: network.address,
    amount: Number(amount).toFixed(2),
    credit_usd: (Number(amount) * Number(rate)).toFixed(2),
    status: 'pending' as const,
    expires_at: Math.floor(Date.now() / 1000) + 1800,
    tx_hash: '',
    review_required: false,
    review_tx: '',
  }
}
