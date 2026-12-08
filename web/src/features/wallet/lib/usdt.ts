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
import type {
  CryptoAsset,
  CryptoAssetId,
  USDTNetwork,
  USDTNetworkId,
  USDTRechargeInfo,
} from '../types'

const NETWORKS: USDTNetwork[] = [
  { id: 'bep20', name: 'BNB Smart Chain', label: 'BEP20', enabled: false },
  { id: 'erc20', name: 'Ethereum', label: 'ERC20', enabled: false },
  { id: 'polygon', name: 'Polygon PoS', label: 'Polygon', enabled: false },
  { id: 'trc20', name: 'TRON', label: 'TRC20', enabled: false },
]

export function getUSDTNetworks(info?: USDTRechargeInfo): USDTNetwork[] {
  return NETWORKS.map((network) => {
    const configured = info?.networks?.find((item) => item.id === network.id)
    if (configured) return configured
    // Only a legacy response without a networks field can enable BEP20.
    return {
      ...network,
      enabled: !info?.networks && network.id === 'bep20' && !!info?.enabled,
    }
  })
}

export function getCryptoAssets(
  network: USDTNetworkId,
  info?: USDTRechargeInfo
): CryptoAsset[] {
  let ids: CryptoAssetId[] = ['USDT', 'USDC']
  if (network === 'trc20') ids = ['USDT']
  return ids.map(
    (id) =>
      info?.assets?.find((item) => item.id === id) ?? {
        id,
        symbol: id,
        enabled: !info?.assets && id === 'USDT' && !!info?.enabled,
        precision: 3,
        min: info?.min ?? 0.001,
        max: info?.max ?? 1000,
      }
  )
}

export function getUSDTTransactionURL(
  network: USDTNetworkId,
  hash: string
): string {
  const explorers: Record<USDTNetworkId, string> = {
    bep20: 'https://bscscan.com/tx/',
    erc20: 'https://etherscan.io/tx/',
    polygon: 'https://polygonscan.com/tx/',
    trc20: 'https://tronscan.org/#/transaction/',
  }
  return explorers[network] + encodeURIComponent(hash)
}
