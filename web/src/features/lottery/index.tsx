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
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { useStatus } from '@/hooks/use-status'
import { handleServerError } from '@/lib/handle-server-error'
import { useAuthStore } from '@/stores/auth-store'

import { executeLotteryDraw, getLotteryMe, getLotteryPoolToday } from './api'
import { DrawBoard } from './components/draw-board'
import type { LotteryDrawRecord, LotteryMeResponse } from './types'

export function DailyLottery() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const queryClient = useQueryClient()
  const submitting = useRef(false)
  const [lastResult, setLastResult] = useState<LotteryDrawRecord | null>(null)

  const quotaPerUnit = status?.quota_per_unit as number | undefined

  const poolQuery = useQuery({
    queryKey: ['lottery', 'pool', 'today'],
    queryFn: getLotteryPoolToday,
    refetchInterval: (query) => {
      const pool = query.state.data
      if (!pool || pool.open_status === 'open') return 60000
      const untilOpen = pool.opens_at_unix * 1000 - Date.now()
      return untilOpen > 0 ? Math.min(60000, untilOpen + 300) : 10000
    },
  })
  const meQuery = useQuery({
    queryKey: ['lottery', 'me', userId],
    queryFn: getLotteryMe,
    refetchInterval: 60000,
  })

  const period = poolQuery.data?.period_date
  useEffect(() => {
    if (!period) return
    const untilMidnight =
      Date.parse(`${period}T00:00:00+08:00`) + 86400000 - Date.now()
    if (!Number.isFinite(untilMidnight) || untilMidnight <= 0) return
    const timer = window.setTimeout(() => {
      void queryClient.invalidateQueries({ queryKey: ['lottery'] })
    }, untilMidnight + 100)
    return () => window.clearTimeout(timer)
  }, [period, queryClient])

  const drawMutation = useMutation({
    mutationFn: async () => {
      const reduced = window.matchMedia?.(
        '(prefers-reduced-motion: reduce)'
      ).matches
      const [result] = await Promise.all([
        executeLotteryDraw(),
        new Promise((resolve) =>
          window.setTimeout(resolve, reduced ? 0 : 1450)
        ),
      ])
      return result
    },
    retry: false,
    onSuccess: (res) => {
      queryClient.setQueryData<LotteryMeResponse>(
        ['lottery', 'me', userId],
        (me) => {
          if (!me || me.state.period_date !== res.record.period_date) return me
          return {
            ...me,
            state: {
              ...me.state,
              daily_quota: res.daily_quota,
              bonus_quota: res.bonus_quota,
              effective_win_rate: res.next_effective_win_rate,
              drawn_count_today: res.record.draw_seq,
            },
          }
        }
      )
      setLastResult(res.record)
    },
    onSettled: async () => {
      try {
        await queryClient.invalidateQueries({ queryKey: ['lottery'] })
      } finally {
        submitting.current = false
      }
    },
    onError: (err) => {
      handleServerError(err, t('Failed to draw lottery'))
    },
  })

  const isLoading = poolQuery.isLoading || meQuery.isLoading

  let body: React.ReactNode
  if (isLoading) {
    body = <LoadingState message={t('Loading lottery pool...')} />
  } else if (!poolQuery.data || !meQuery.data) {
    body = (
      <ErrorState
        title={t('Failed to load lottery')}
        onRetry={() => {
          void poolQuery.refetch()
          void meQuery.refetch()
        }}
      />
    )
  } else {
    body = (
      <DrawBoard
        pool={poolQuery.data}
        state={meQuery.data.state}
        quotaPerUnit={quotaPerUnit}
        isDrawing={drawMutation.isPending}
        lastResult={lastResult}
        onDismiss={() => setLastResult(null)}
        onDraw={() => {
          if (submitting.current) return
          submitting.current = true
          drawMutation.mutate()
        }}
        recentWinners={meQuery.data.recent_winners ?? []}
      />
    )
  }

  return (
    <SectionPageLayout hideHeader>
      <SectionPageLayout.Content>{body}</SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
