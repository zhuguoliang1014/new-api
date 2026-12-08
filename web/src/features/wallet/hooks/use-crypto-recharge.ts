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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'

import { api } from '@/lib/api'

import { getCryptoAssets, getUSDTNetworks } from '../lib/usdt'
import { createUSDTPreviewOrder } from '../lib/usdt-preview'
import type {
  ApiResponse,
  CryptoAssetId,
  USDTNetworkId,
  USDTOrder,
  USDTRechargeInfo,
} from '../types'

export function useCryptoRecharge(props: {
  userId: number
  preview: boolean
  refreshBalance: () => Promise<void>
}) {
  const userId = props.userId
  const preview = props.preview
  const refreshBalance = props.refreshBalance
  const [selection, setSelection] = useState<{
    network: USDTNetworkId
    asset: CryptoAssetId
  }>({ network: 'bep20', asset: 'USDT' })
  const [amount, setAmount] = useState(preview ? '25' : '')
  const queryClient = useQueryClient()
  const queryKey = [
    preview ? 'wallet-usdt-preview' : 'wallet-usdt-recharge',
    userId,
    selection.network,
    selection.asset,
  ]
  const info = useQuery<USDTRechargeInfo>({
    queryKey,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<ApiResponse<USDTRechargeInfo>>(
        `/api/user/topup/usdt?network=${selection.network}&asset=${selection.asset}`,
        { signal, disableDuplicate: true }
      )
      if (
        !data.success ||
        !data.data ||
        (data.data.asset ?? 'USDT') !== selection.asset
      ) {
        throw new Error('Could not load crypto recharge')
      }
      const order = data.data.order
      if (
        order &&
        ((order.network ?? 'bep20') !== selection.network ||
          (order.asset ?? 'USDT') !== selection.asset)
      ) {
        throw new Error('Could not load crypto recharge')
      }
      if (preview) {
        return {
          ...data.data,
          order:
            queryClient.getQueryData<USDTRechargeInfo>(queryKey)?.order ?? null,
        }
      }
      return data.data
    },
    // Keep the network list during a switch, without another coin's quote or address.
    placeholderData: (previous) =>
      previous
        ? {
            ...previous,
            enabled: false,
            assets: undefined,
            order: null,
            rate: '0',
          }
        : undefined,
    refetchOnMount: preview ? false : 'always',
    refetchOnWindowFocus: preview ? false : 'always',
    refetchInterval: (query) => {
      if (preview) return false
      if (query.state.data?.order?.status === 'pending') return 5000
      return query.state.data?.enabled ? 30_000 : 10_000
    },
  })
  const networks = getUSDTNetworks(info.data)
  const network =
    networks.find((item) => item.id === selection.network) ?? networks[0]
  const assets = getCryptoAssets(selection.network, info.data)
  const asset = assets.find((item) => item.id === selection.asset)
  const availableNetwork = networks.find((item) => item.enabled)?.id
  const availableAsset = assets.find((item) => item.enabled)?.id
  const hasOrder = !!info.data?.order
  const assetEnabled = !!asset?.enabled
  const hasInfo = !!info.data
  useEffect(() => {
    if (info.isError || info.isPlaceholderData || !hasInfo || hasOrder) return
    if (
      !network.enabled &&
      availableNetwork &&
      availableNetwork !== selection.network
    ) {
      setSelection({ network: availableNetwork, asset: 'USDT' })
    } else if (
      network.enabled &&
      !assetEnabled &&
      availableAsset &&
      availableAsset !== selection.asset
    ) {
      setSelection({ network: selection.network, asset: availableAsset })
    }
  }, [
    info.isError,
    info.isPlaceholderData,
    hasInfo,
    hasOrder,
    network.enabled,
    availableNetwork,
    assetEnabled,
    availableAsset,
    selection.network,
    selection.asset,
  ])

  const createOrder = useMutation({
    mutationFn: async (request: {
      amount: string
      network: USDTNetworkId
      asset: CryptoAssetId
    }) => {
      if (preview) {
        if (!asset) throw new Error('Crypto recharge is unavailable')
        return createUSDTPreviewOrder(
          request.amount,
          request.network,
          asset,
          info.data?.rate ?? '0'
        )
      }
      const { data } = await api.post<ApiResponse<USDTOrder>>(
        '/api/user/topup/usdt',
        request
      )
      if (!data.success || !data.data) {
        throw new Error('Crypto recharge is unavailable')
      }
      if (
        (data.data.network ?? 'bep20') !== request.network ||
        (data.data.asset ?? 'USDT') !== request.asset
      ) {
        throw new Error('Could not load crypto recharge')
      }
      return data.data
    },
    onSuccess: async (order, request) => {
      const orderKey = [
        preview ? 'wallet-usdt-preview' : 'wallet-usdt-recharge',
        userId,
        request.network,
        request.asset,
      ]
      await queryClient.cancelQueries({ queryKey: orderKey })
      queryClient.setQueryData<USDTRechargeInfo>(orderKey, (current) =>
        current ? { ...current, order } : current
      )
      setAmount('')
    },
  })
  const order = info.data?.order
  const paidTrade = order?.status === 'success' ? order.trade_no : ''
  const refreshedOrders = useRef(new Set<string>())
  useEffect(() => {
    const identity = `${userId}:${paidTrade}`
    if (preview || !paidTrade || refreshedOrders.current.has(identity)) {
      return
    }
    refreshedOrders.current.add(identity)
    void refreshBalance()
  }, [paidTrade, userId, preview, refreshBalance])

  const precision = info.data?.precision ?? asset?.precision ?? 3
  const min = info.data?.min ?? asset?.min
  const max = info.data?.max ?? asset?.max
  const quoteError = !!info.data?.rate_error
  const validAmount =
    !!info.data?.enabled &&
    network.enabled &&
    assetEnabled &&
    !quoteError &&
    !info.isError &&
    !info.isPlaceholderData &&
    Number.isFinite(Number(info.data.rate)) &&
    Number(info.data.rate) > 0 &&
    min !== undefined &&
    max !== undefined &&
    Number(amount) >= min &&
    Number(amount) <= max &&
    Number.isInteger(precision) &&
    precision === 3 &&
    new RegExp(`^\\d+(?:\\.\\d{1,${precision}})?$`).test(amount)
  const pending = order?.status === 'pending' && !info.isError
  let estimate = null
  if (pending) estimate = Number(order.credit_usd)
  else if (validAmount) estimate = Number(amount) * Number(info.data?.rate)
  let displayRate = info.data?.enabled ? Number(info.data.rate) : null
  if (pending && Number(order.amount) > 0) {
    displayRate = Number(order.credit_usd) / Number(order.amount)
  }

  const selectNetwork = (network: USDTNetworkId) => {
    const asset = network === 'trc20' ? 'USDT' : selection.asset
    setSelection({ network, asset })
    setAmount('')
    createOrder.reset()
  }
  const selectAsset = (asset: CryptoAssetId) => {
    setSelection({ network: selection.network, asset })
    setAmount('')
    createOrder.reset()
  }
  const setPreviewStatus = (status: 'success' | 'restart') => {
    if (!preview) return
    queryClient.setQueryData<USDTRechargeInfo>(queryKey, (current) => {
      if (!current) return current
      return {
        ...current,
        order:
          status === 'restart' || !current.order
            ? null
            : { ...current.order, status: 'success' },
      }
    })
    if (status === 'restart') setAmount('25')
  }
  return {
    selection,
    selectNetwork,
    selectAsset,
    info,
    networks,
    network,
    assets,
    asset,
    amount,
    setAmount,
    precision,
    min,
    max,
    quoteError,
    validAmount,
    createOrder,
    order,
    pending,
    estimate,
    displayRate,
    setPreviewStatus,
  }
}
