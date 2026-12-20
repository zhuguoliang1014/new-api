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
import type { USDTNetwork, USDTNetworkId, USDTCheckoutNetwork } from '../types'

const NETWORKS: USDTNetwork[] = [
  { id: 'bep20', name: 'BSC', label: 'BEP20', enabled: false },
  { id: 'erc20', name: 'Ethereum', label: 'ERC20', enabled: false },
  { id: 'polygon', name: 'Polygon', label: 'PoS', enabled: false },
  { id: 'arbitrum', name: 'Arbitrum One', label: 'Arbitrum', enabled: false },
]

export function getUSDTNetworks(ids: USDTCheckoutNetwork[]): USDTNetwork[] {
  return NETWORKS.filter((n) => ids.includes(n.id)).map((n) => ({
    ...n,
    enabled: true,
  }))
}

export function isCheckoutURL(value?: string): value is string {
  if (!value) return false
  try {
    const url = new URL(value)
    return (
      url.protocol === 'https:' &&
      !url.username &&
      !url.password &&
      !url.search &&
      !url.hash &&
      /^\/pay\/checkout\/[A-Za-z0-9]{18}$/.test(url.pathname)
    )
  } catch {
    return false
  }
}

export function getUSDTTransactionURL(
  network: USDTNetworkId,
  hash: string
): string {
  const explorers: Record<USDTNetworkId, string> = {
    bep20: 'https://bscscan.com/tx/',
    erc20: 'https://etherscan.io/tx/',
    polygon: 'https://polygonscan.com/tx/',
    arbitrum: 'https://arbiscan.io/tx/',
    trc20: 'https://tronscan.org/#/transaction/',
  }
  return explorers[network] + encodeURIComponent(hash)
}
