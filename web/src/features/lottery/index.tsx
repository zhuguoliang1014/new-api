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
import { FileText } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { useStatus } from '@/hooks/use-status'
import { handleServerError } from '@/lib/handle-server-error'

import { executeLotteryDraw, getLotteryMe, getLotteryPoolToday } from './api'
import { DrawBoard } from './components/draw-board'
import { PoolOverviewCard } from './components/pool-overview-card'
import { RulesDialog } from './components/rules-dialog'
import { WinnerFeed } from './components/winner-feed'
import type { LotteryDrawRecord } from './types'

export function DailyLottery() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const queryClient = useQueryClient()
  const [rulesOpen, setRulesOpen] = useState(false)
  const [lastResult, setLastResult] = useState<LotteryDrawRecord | null>(null)

  const quotaPerUnit = status?.quota_per_unit as number | undefined

  const poolQuery = useQuery({
    queryKey: ['lottery', 'pool', 'today'],
    queryFn: getLotteryPoolToday,
  })
  const meQuery = useQuery({
    queryKey: ['lottery', 'me'],
    queryFn: getLotteryMe,
  })

  const drawMutation = useMutation({
    mutationFn: executeLotteryDraw,
    onSuccess: (res) => {
      setLastResult(res.record)
      if (res.record.won) {
        toast.success(
          t('Congratulations! You won {{prize}}.', {
            prize: res.record.prize_name,
          })
        )
      } else {
        toast.info(t('Thank you for participating! Better luck next draw.'))
      }
      void queryClient.invalidateQueries({ queryKey: ['lottery'] })
    },
    onError: (err) => {
      handleServerError(err, t('Failed to draw lottery'))
    },
  })

  const isLoading = poolQuery.isLoading || meQuery.isLoading
  const error = poolQuery.error || meQuery.error

  let body: React.ReactNode
  if (isLoading) {
    body = <LoadingState message={t('Loading lottery pool...')} />
  } else if (error || !poolQuery.data || !meQuery.data) {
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
      <div className='space-y-6'>
        <PoolOverviewCard
          pool={poolQuery.data}
          state={meQuery.data.state}
          quotaPerUnit={quotaPerUnit}
        />
        <DrawBoard
          pool={poolQuery.data}
          state={meQuery.data.state}
          quotaPerUnit={quotaPerUnit}
          isDrawing={drawMutation.isPending}
          lastResult={lastResult}
          onDraw={() => drawMutation.mutate()}
        />
        <WinnerFeed
          myRecords={meQuery.data.my_records}
          recentWinners={meQuery.data.recent_winners}
        />
        <RulesDialog
          open={rulesOpen}
          onOpenChange={setRulesOpen}
          pool={poolQuery.data}
          quotaPerUnit={quotaPerUnit}
        />
      </div>
    )
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Daily Lottery')}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Button
          variant='outline'
          onClick={() => setRulesOpen(true)}
          disabled={!poolQuery.data}
        >
          <FileText className='mr-2 size-4' aria-hidden='true' />
          {t('Activity Rules')}
        </Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>{body}</SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
