import i18next from 'i18next'
import { useCallback, useState } from 'react'

import { handleServerError } from '@/lib/handle-server-error'

import { isApiSuccess, requestHupijiaoPayment } from '../api'
import type { RechargeExpectation } from '../types'

export function useHupijiaoPayment() {
  const [processing, setProcessing] = useState(false)

  const processHupijiaoPayment = useCallback(
    async (topupAmount: number, expected?: RechargeExpectation) => {
      try {
        setProcessing(true)
        const response = await requestHupijiaoPayment({
          amount: topupAmount,
          ...expected,
        })

        if (!isApiSuccess(response) || !response.data) {
          handleServerError(response, i18next.t('Payment request failed'))
          return null
        }

        return response.data
      } catch (error) {
        handleServerError(error, i18next.t('Payment request failed'))
        return null
      } finally {
        setProcessing(false)
      }
    },
    []
  )

  return { processing, processHupijiaoPayment }
}
