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
import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { api } from '@/lib/api'

import { getUSDTNetworks } from '../lib/usdt'
import type { ApiResponse, USDTOrder } from '../types'
import { USDTRechargeCard } from './usdt-recharge-card'

export function ChainPaymentDialog(props: {
  order: USDTOrder
  onClose: () => void
  onPaid?: () => void
  preview?: boolean
}) {
  const { t } = useTranslation()
  const { order } = props
  const paid = useRef('')
  const onPaidRef = useRef(props.onPaid)
  onPaidRef.current = props.onPaid
  const poll = useQuery<USDTOrder>({
    queryKey: ['merchant-payment-order', order.trade_no],
    enabled: !!order && !props.preview,
    refetchInterval: (q) =>
      (q.state.data ?? order).status !== 'pending' ||
      Date.now() >= order.expires_at * 1000
        ? false
        : 5000,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<ApiResponse<USDTOrder>>(
        `/api/user/chain-payment/${encodeURIComponent(order.trade_no)}`,
        { signal, disableDuplicate: true }
      )
      if (
        !data.success ||
        !data.data ||
        data.data.trade_no !== order.trade_no ||
        data.data.network !== order.network ||
        data.data.asset !== order.asset ||
        data.data.address !== order.address ||
        data.data.amount !== order.amount ||
        (data.data.pay_url && data.data.pay_url !== order.pay_url) ||
        data.data.expires_at !== order.expires_at
      ) {
        throw new Error('Could not load crypto recharge')
      }
      return data.data
    },
  })
  const current = poll.data ?? order
  useEffect(() => {
    if (current?.status === 'success' && paid.current !== current.trade_no) {
      paid.current = current.trade_no
      onPaidRef.current?.()
    }
  }, [current?.status, current?.trade_no])
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={t('U payment')}
      contentClassName='sm:max-w-md'
    >
      {props.preview && (
        <Alert>
          <AlertDescription>
            {t(
              'Local payment preview. Networks, addresses and payment results are simulated. Do not transfer funds.'
            )}
          </AlertDescription>
        </Alert>
      )}
      <USDTRechargeCard
        order={current}
        networks={getUSDTNetworks(['bep20', 'erc20', 'polygon', 'arbitrum'])}
        preview={!!props.preview}
      />
    </Dialog>
  )
}
