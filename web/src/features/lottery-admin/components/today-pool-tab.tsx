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
import { Calculator, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  formatLotteryPercent,
  formatLotteryUSD,
  usdInputToQuota,
} from '@/features/lottery/lib/lottery-format'
import { useStatus } from '@/hooks/use-status'
import { toIntlLocale } from '@/i18n/languages'
import { handleServerError } from '@/lib/handle-server-error'

import {
  generateAdminLotteryPool,
  getAdminLotteryPoolToday,
  simulateAdminLotteryPool,
} from '../api'
import type { PoolSimulationResult } from '../types'

const BAR_COLORS = [
  'bg-blue-500',
  'bg-emerald-500',
  'bg-amber-500',
  'bg-violet-500',
  'bg-rose-500',
  'bg-cyan-500',
  'bg-indigo-500',
  'bg-teal-500',
]

function getTodayUTC8Date(): string {
  return new Date(Date.now() + 8 * 3600 * 1000).toISOString().slice(0, 10)
}

export function TodayPoolTab() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { status } = useStatus()
  const quotaPerUnit = status?.quota_per_unit as number | undefined
  const queryClient = useQueryClient()

  const [todayDate, setTodayDate] = useState(getTodayUTC8Date)
  const [selectedDate, setSelectedDate] = useState(todayDate)
  const resetToToday = () => {
    const nextToday = getTodayUTC8Date()
    setTodayDate(nextToday)
    setSelectedDate(nextToday)
  }
  const [regenConfirmOpen, setRegenConfirmOpen] = useState(false)
  const [simOpen, setSimOpen] = useState(false)
  const [simCashUSD, setSimCashUSD] = useState('1000')
  const [simCarryUSD, setSimCarryUSD] = useState('0')
  const [simResult, setSimResult] = useState<PoolSimulationResult | null>(null)

  const poolQuery = useQuery({
    queryKey: ['lottery-admin', 'pool-today', selectedDate],
    queryFn: () =>
      getAdminLotteryPoolToday(
        selectedDate === todayDate ? undefined : selectedDate
      ),
  })

  const generateMutation = useMutation({
    mutationFn: (force: boolean) =>
      generateAdminLotteryPool({
        period_date: selectedDate === todayDate ? undefined : selectedDate,
        force,
      }),
    onSuccess: () => {
      toast.success(t('Daily pool snapshot updated'))
      setRegenConfirmOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['lottery-admin'] })
      void queryClient.invalidateQueries({ queryKey: ['lottery'] })
    },
    onError: (err) => handleServerError(err, t('Failed to generate pool')),
  })

  const simMutation = useMutation({
    mutationFn: () =>
      simulateAdminLotteryPool({
        yesterday_net_cash_quota: usdInputToQuota(simCashUSD, quotaPerUnit),
        carryover_in_quota: usdInputToQuota(simCarryUSD, quotaPerUnit),
      }),
    onSuccess: (res) => setSimResult(res),
    onError: (err) => handleServerError(err, t('Failed to simulate pool')),
  })

  if (poolQuery.isLoading) {
    return <LoadingState message={t("Loading today's prize pool...")} />
  }
  if (poolQuery.error || !poolQuery.data) {
    return (
      <ErrorState
        title={t('Failed to load pool distribution')}
        onRetry={() => void poolQuery.refetch()}
      />
    )
  }

  const detail = poolQuery.data
  const pool = detail.pool
  let openStatusLabel = t('Open for draws')
  if (detail.open_status === 'settling') {
    openStatusLabel = t('Settling')
  } else if (detail.open_status === 'waiting_open') {
    openStatusLabel = t('Waiting')
  }

  return (
    <div className='space-y-6'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-2'>
          <Input
            type='date'
            aria-label={t('Select pool date')}
            className='w-40'
            value={selectedDate}
            onChange={(e) => {
              if (e.target.value) {
                setSelectedDate(e.target.value)
              } else {
                resetToToday()
              }
            }}
          />
          {selectedDate !== todayDate ? (
            <Button variant='ghost' size='sm' onClick={resetToToday}>
              {t('Today')}
            </Button>
          ) : null}
          {pool ? (
            <Badge
              variant={
                detail.reconciliation_diff === 0 ? 'default' : 'destructive'
              }
            >
              {t('Reconciliation diff: {{amount}}', {
                amount: formatLotteryUSD(
                  detail.reconciliation_diff,
                  quotaPerUnit,
                  locale
                ),
              })}
            </Badge>
          ) : null}
          <Badge variant='outline'>
            {t('Status: {{status}}', { status: openStatusLabel })}
          </Badge>
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          <Button variant='outline' onClick={() => setSimOpen(true)}>
            <Calculator className='mr-2 size-4' aria-hidden='true' />
            {t('Simulate Budget')}
          </Button>
          <Button
            variant='default'
            disabled={
              generateMutation.isPending ||
              (pool !== null && !detail.can_regenerate)
            }
            onClick={() => {
              if (pool) {
                setRegenConfirmOpen(true)
              } else {
                generateMutation.mutate(false)
              }
            }}
          >
            <RefreshCw className='mr-2 size-4' aria-hidden='true' />
            {pool ? t('Regenerate Pool') : t('Generate Today Pool')}
          </Button>
        </div>
      </div>

      {!pool ? (
        <EmptyState
          title={t('No pool snapshot generated for today yet')}
          description={t(
            'The scheduled job runs automatically after 00:05 UTC+8. You can also generate it manually now.'
          )}
        />
      ) : (
        <>
          <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
            <Card>
              <CardHeader className='pb-2'>
                <CardTitle className='text-muted-foreground text-xs font-medium'>
                  {t('Yesterday Net Cash')}
                </CardTitle>
              </CardHeader>
              <CardContent>
                <div className='text-xl font-bold tabular-nums'>
                  {formatLotteryUSD(
                    pool.yesterday_net_cash_quota,
                    quotaPerUnit,
                    locale
                  )}
                </div>
                <p className='text-muted-foreground text-xs'>
                  {t('Ratio {{ratio}}', {
                    ratio: formatLotteryPercent(pool.pool_ratio, locale),
                  })}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardHeader className='pb-2'>
                <CardTitle className='text-muted-foreground text-xs font-medium'>
                  {t('Total Available Budget')}
                </CardTitle>
              </CardHeader>
              <CardContent>
                <div className='text-xl font-bold tabular-nums'>
                  {formatLotteryUSD(
                    detail.budget_plus_subsidy,
                    quotaPerUnit,
                    locale
                  )}
                </div>
                <p className='text-muted-foreground text-xs'>
                  {t('Carryover in {{in}} · Subsidy {{sub}}', {
                    in: formatLotteryUSD(
                      pool.carryover_in_quota,
                      quotaPerUnit,
                      locale
                    ),
                    sub: formatLotteryUSD(
                      pool.subsidy_used_quota,
                      quotaPerUnit,
                      locale
                    ),
                  })}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardHeader className='pb-2'>
                <CardTitle className='text-muted-foreground text-xs font-medium'>
                  {t('Allocated / Carryover Out')}
                </CardTitle>
              </CardHeader>
              <CardContent>
                <div className='text-xl font-bold tabular-nums'>
                  {formatLotteryUSD(pool.allocated_quota, quotaPerUnit, locale)}
                </div>
                <p className='text-muted-foreground text-xs'>
                  {t('Next carryover {{out}}', {
                    out: formatLotteryUSD(
                      pool.next_carryover_quota,
                      quotaPerUnit,
                      locale
                    ),
                  })}
                </p>
              </CardContent>
            </Card>
            <Card>
              <CardHeader className='pb-2'>
                <CardTitle className='text-muted-foreground text-xs font-medium'>
                  {t('Draws / Wins Today')}
                </CardTitle>
              </CardHeader>
              <CardContent>
                <div className='text-xl font-bold tabular-nums'>
                  {detail.total_draws} / {detail.total_wins}
                </div>
                <p className='text-muted-foreground text-xs'>
                  {t('Issued {{amount}}', {
                    amount: formatLotteryUSD(
                      detail.issued_fixed_quota + detail.issued_dynamic_quota,
                      quotaPerUnit,
                      locale
                    ),
                  })}
                </p>
              </CardContent>
            </Card>
          </div>

          <Card>
            <CardHeader>
              <CardTitle className='text-base'>
                {t('Budget Distribution by Prize')}
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-4'>
              {detail.items.length === 0 ? (
                <p className='text-muted-foreground text-sm'>
                  {t('No prizes allocated into today pool.')}
                </p>
              ) : (
                <>
                  <div className='flex h-6 w-full overflow-hidden rounded-full border'>
                    {detail.items.map((item, idx) => (
                      <div
                        key={item.id}
                        className={BAR_COLORS[idx % BAR_COLORS.length]}
                        style={{
                          width: `${Math.max(item.budget_share_pct, 0)}%`,
                        }}
                        title={`${item.name}: ${item.budget_share_pct.toFixed(1)}%`}
                      />
                    ))}
                  </div>
                  <div className='flex flex-wrap gap-3 text-xs'>
                    {detail.items.map((item, idx) => (
                      <div key={item.id} className='flex items-center gap-1.5'>
                        <span
                          className={`inline-block size-2.5 rounded-full ${BAR_COLORS[idx % BAR_COLORS.length]}`}
                        />
                        <span>
                          {item.name} ({item.budget_share_pct.toFixed(1)}%)
                        </span>
                      </div>
                    ))}
                  </div>
                </>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className='text-base'>
                {t('Prize Allocation & Stock Breakdown')}
              </CardTitle>
            </CardHeader>
            <CardContent>
              <div className='overflow-x-auto rounded-md border'>
                <table className='w-full text-sm'>
                  <thead className='bg-muted/50 border-b text-xs'>
                    <tr>
                      <th className='px-3 py-2 text-left font-medium'>
                        {t('Prize')}
                      </th>
                      <th className='px-3 py-2 text-left font-medium'>
                        {t('Category')}
                      </th>
                      <th className='px-3 py-2 text-right font-medium'>
                        {t('Unit Cost')}
                      </th>
                      <th className='px-3 py-2 text-right font-medium'>
                        {t('Total / Issued / Left')}
                      </th>
                      <th className='px-3 py-2 text-right font-medium'>
                        {t('Budget Share')}
                      </th>
                      <th className='px-3 py-2 text-right font-medium'>
                        {t('Active Weight')}
                      </th>
                      <th className='px-3 py-2 text-left font-medium'>
                        {t('Status')}
                      </th>
                      <th className='px-3 py-2 text-left font-medium'>
                        {t('Allocation Reason')}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {detail.items.map((item) => (
                      <tr
                        key={item.id}
                        className='hover:bg-muted/30 border-b transition-colors last:border-0'
                      >
                        <td className='px-3 py-2 font-medium'>
                          {item.name}
                          {item.is_highlight ? (
                            <Badge variant='outline' className='ml-2'>
                              {t('Highlight')}
                            </Badge>
                          ) : null}
                        </td>
                        <td className='px-3 py-2'>
                          <Badge
                            variant={
                              item.category === 'DYNAMIC'
                                ? 'default'
                                : 'secondary'
                            }
                          >
                            {item.category === 'DYNAMIC'
                              ? t('Dynamic Prize')
                              : t('Fixed Prize')}
                          </Badge>
                        </td>
                        <td className='px-3 py-2 text-right tabular-nums'>
                          {formatLotteryUSD(
                            item.cost_value_quota,
                            quotaPerUnit,
                            locale
                          )}
                        </td>
                        <td className='px-3 py-2 text-right font-mono tabular-nums'>
                          {item.total_qty} / {item.issued_qty} /{' '}
                          {item.remaining_qty}
                        </td>
                        <td className='px-3 py-2 text-right tabular-nums'>
                          {item.budget_share_pct.toFixed(1)}%
                        </td>
                        <td className='px-3 py-2 text-right tabular-nums'>
                          {item.active_weight_share_pct.toFixed(1)}%
                        </td>
                        <td className='px-3 py-2'>
                          <Badge
                            variant={
                              item.status === 'available'
                                ? 'default'
                                : 'secondary'
                            }
                          >
                            {item.status === 'available'
                              ? t('Available')
                              : t('Exhausted')}
                          </Badge>
                        </td>
                        <td className='text-muted-foreground px-3 py-2 text-xs'>
                          {item.allocation_reason}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </CardContent>
          </Card>

          {detail.notes.length > 0 ? (
            <Alert>
              <AlertDescription className='space-y-1 text-xs'>
                <div className='font-semibold'>
                  {t('Generation & Degradation Notes')}
                </div>
                {detail.notes.map((note) => (
                  <div key={note}>• {note}</div>
                ))}
              </AlertDescription>
            </Alert>
          ) : null}
        </>
      )}

      <ConfirmDialog
        open={regenConfirmOpen}
        onOpenChange={setRegenConfirmOpen}
        title={t("Regenerate Today's Pool?")}
        desc={t(
          'This replaces the current pool snapshot using live config and prizes. Allowed only before the first draw of the day.'
        )}
        confirmText={t('Regenerate')}
        isLoading={generateMutation.isPending}
        handleConfirm={() => generateMutation.mutate(true)}
      />

      <Dialog open={simOpen} onOpenChange={setSimOpen}>
        <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-2xl'>
          <DialogHeader>
            <DialogTitle>{t('Budget Distribution Simulator')}</DialogTitle>
            <DialogDescription>
              {t(
                'Preview how live active prizes allocate under a hypothetical yesterday net cash-equivalent consumption.'
              )}
            </DialogDescription>
          </DialogHeader>
          <div className='grid items-end gap-4 sm:grid-cols-3'>
            <div className='space-y-1'>
              <Label>{t('Yesterday Net Cash (USD)')}</Label>
              <Input
                type='number'
                min='0'
                value={simCashUSD}
                onChange={(e) => setSimCashUSD(e.target.value)}
              />
            </div>
            <div className='space-y-1'>
              <Label>{t('Carryover In (USD)')}</Label>
              <Input
                type='number'
                min='0'
                value={simCarryUSD}
                onChange={(e) => setSimCarryUSD(e.target.value)}
              />
            </div>
            <div className='flex items-end'>
              <Button
                className='w-full'
                disabled={simMutation.isPending}
                onClick={() => simMutation.mutate()}
              >
                {t('Run Simulation')}
              </Button>
            </div>
          </div>

          {simResult ? (
            <div className='space-y-3 pt-2 text-sm'>
              <div className='flex flex-wrap gap-3 text-xs'>
                <Badge variant='outline'>
                  {t('Budget: {{amount}}', {
                    amount: formatLotteryUSD(
                      simResult.total_budget_quota,
                      quotaPerUnit,
                      locale
                    ),
                  })}
                </Badge>
                <Badge variant='outline'>
                  {t('Subsidy: {{amount}}', {
                    amount: formatLotteryUSD(
                      simResult.subsidy_used_quota,
                      quotaPerUnit,
                      locale
                    ),
                  })}
                </Badge>
                <Badge variant='outline'>
                  {t('Allocated: {{amount}}', {
                    amount: formatLotteryUSD(
                      simResult.allocated_quota,
                      quotaPerUnit,
                      locale
                    ),
                  })}
                </Badge>
                <Badge variant='outline'>
                  {t('Carryover Out: {{amount}}', {
                    amount: formatLotteryUSD(
                      simResult.next_carryover_quota,
                      quotaPerUnit,
                      locale
                    ),
                  })}
                </Badge>
              </div>
              <div className='overflow-x-auto rounded-md border'>
                <table className='w-full text-xs'>
                  <thead className='bg-muted/50 border-b'>
                    <tr>
                      <th className='px-3 py-2 text-left'>{t('Prize')}</th>
                      <th className='px-3 py-2 text-right'>{t('Qty')}</th>
                      <th className='px-3 py-2 text-left'>{t('Reason')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {simResult.items.map((item) => (
                      <tr
                        key={`${item.prize_id}-${item.name}-${item.category}`}
                        className='border-b last:border-0'
                      >
                        <td className='px-3 py-2 font-medium'>{item.name}</td>
                        <td className='px-3 py-2 text-right'>
                          {item.total_qty}
                        </td>
                        <td className='text-muted-foreground px-3 py-2'>
                          {item.allocation_reason}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {simResult.notes.length > 0 ? (
                <div className='text-muted-foreground space-y-1 text-xs'>
                  {simResult.notes.map((n) => (
                    <div key={n}>• {n}</div>
                  ))}
                </div>
              ) : null}
            </div>
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  )
}
