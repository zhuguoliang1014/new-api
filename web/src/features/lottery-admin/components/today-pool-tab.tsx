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
import {
  Calculator,
  PlusCircle,
  RefreshCw,
  ChartNoAxesColumn,
  Wallet,
  Coins,
  Ticket,
} from 'lucide-react'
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
  previewReplenishLotteryPool,
  replenishAdminLotteryPool,
  simulateAdminLotteryPool,
} from '../api'
import type { PoolSimulationResult } from '../types'

const BAR_COLORS = [
  'bg-blue-500',
  'bg-emerald-500',
  'bg-amber-500',
  'bg-teal-500',
  'bg-rose-500',
  'bg-cyan-500',
  'bg-orange-500',
  'bg-lime-500',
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
  const [replenishOpen, setReplenishOpen] = useState(false)
  const [replenishBudgetUSD, setReplenishBudgetUSD] = useState('50')
  const [replenishPreview, setReplenishPreview] =
    useState<PoolSimulationResult | null>(null)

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

  const replenishQuota = usdInputToQuota(replenishBudgetUSD, quotaPerUnit)
  const replenishPreviewMutation = useMutation({
    mutationFn: () => previewReplenishLotteryPool(replenishQuota),
    onSuccess: (res) => setReplenishPreview(res),
    onError: (err) =>
      handleServerError(err, t('Failed to preview replenishment')),
  })

  const replenishMutation = useMutation({
    mutationFn: () =>
      replenishAdminLotteryPool({
        period_date: selectedDate === todayDate ? undefined : selectedDate,
        budget_quota: replenishQuota,
      }),
    onSuccess: () => {
      toast.success(t('Prize pool replenished'))
      setReplenishOpen(false)
      setReplenishPreview(null)
      void queryClient.invalidateQueries({ queryKey: ['lottery-admin'] })
      void queryClient.invalidateQueries({ queryKey: ['lottery'] })
    },
    onError: (err) => handleServerError(err, t('Failed to replenish pool')),
  })

  const openReplenishDialog = () => {
    setReplenishPreview(null)
    setReplenishOpen(true)
  }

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

  const usd = (value: number) => formatLotteryUSD(value, quotaPerUnit, locale)
  const issued = detail.issued_dynamic_quota + detail.issued_fixed_quota
  const actualRate =
    detail.total_draws > 0
      ? formatLotteryPercent(detail.total_wins / detail.total_draws, locale)
      : '—'
  const metrics = pool
    ? [
        {
          icon: ChartNoAxesColumn,
          title: t('Actual win rate'),
          value: actualRate,
          hint: t('{{wins}} wins in {{draws}} draws', {
            wins: detail.total_wins,
            draws: detail.total_draws,
          }),
          tone: 'text-teal-600 dark:text-teal-300',
        },
        {
          icon: Wallet,
          title: t('Total Available Budget'),
          value: usd(detail.budget_plus_subsidy),
          hint: t('Carryover in {{in}} · Subsidy {{sub}}', {
            in: usd(pool.carryover_in_quota),
            sub: usd(pool.subsidy_used_quota),
          }),
          tone: 'text-blue-600 dark:text-blue-300',
        },
        {
          icon: Ticket,
          title: t('Issued cost'),
          value: usd(issued),
          hint: t('Allocated: {{amount}}', {
            amount: usd(pool.allocated_quota),
          }),
          tone: 'text-emerald-600 dark:text-emerald-300',
        },
        {
          icon: Coins,
          title: t('Yesterday Net Cash'),
          value: usd(pool.yesterday_net_cash_quota),
          hint: t('Ratio {{ratio}}', {
            ratio: formatLotteryPercent(pool.pool_ratio, locale),
          }),
          tone: 'text-amber-600 dark:text-amber-300',
        },
      ]
    : []
  return (
    <div className='space-y-5'>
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
          {pool && detail.reconciliation_diff !== 0 ? (
            <Badge variant='destructive'>
              {t('Reconciliation diff: {{amount}}', {
                amount: formatLotteryUSD(
                  detail.reconciliation_diff,
                  quotaPerUnit,
                  locale
                ),
              })}
            </Badge>
          ) : null}
          {selectedDate === todayDate && (
            <Badge variant='outline'>
              {t('Status: {{status}}', { status: openStatusLabel })}
            </Badge>
          )}
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          <Button onClick={() => setSimOpen(true)}>
            <Calculator className='mr-2 size-4' aria-hidden='true' />
            {t('Simulate Budget')}
          </Button>
          {pool && detail.can_replenish ? (
            <Button
              variant={detail.is_exhausted ? 'default' : 'outline'}
              onClick={openReplenishDialog}
            >
              <PlusCircle className='mr-2 size-4' aria-hidden='true' />
              {t('Replenish Pool')}
            </Button>
          ) : null}
          <Button
            variant='outline'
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

      {pool && detail.can_replenish && detail.is_exhausted ? (
        <Alert className='flex flex-wrap items-center justify-between gap-3 border-amber-500/40 bg-amber-500/10 text-amber-800 dark:text-amber-200'>
          <AlertDescription className='text-sm text-inherit'>
            {t(
              "Today's prize pool is exhausted. Replenish it with an additional budget to resume draws."
            )}
          </AlertDescription>
          <Button size='sm' onClick={openReplenishDialog}>
            <PlusCircle className='mr-2 size-4' aria-hidden='true' />
            {t('Replenish Pool')}
          </Button>
        </Alert>
      ) : null}

      {!pool ? (
        <EmptyState
          title={t('No pool snapshot generated for today yet')}
          description={t(
            'The scheduled job runs automatically after 00:05 UTC+8. You can also generate it manually now.'
          )}
        />
      ) : (
        <>
          <dl className='grid grid-cols-2 gap-3 lg:grid-cols-4'>
            {metrics.map(({ icon: Icon, title, value, hint, tone }) => (
              <div
                key={title}
                className='bg-card flex min-w-0 flex-col gap-2 rounded-xl border p-4 first:border-teal-500/30 first:bg-teal-500/5'
              >
                <dt className='text-muted-foreground flex items-center gap-2 text-sm'>
                  <Icon
                    className={`size-4 shrink-0 ${tone}`}
                    aria-hidden='true'
                  />
                  {title}
                </dt>
                <dd className='text-2xl font-bold wrap-anywhere tabular-nums'>
                  {value}
                </dd>
                <dd className='text-muted-foreground text-xs'>{hint}</dd>
              </div>
            ))}
          </dl>
          <Card className='gap-4'>
            <CardHeader className='flex flex-wrap items-center justify-between gap-2'>
              <CardTitle className='text-base'>
                {t('Prize Allocation & Stock Breakdown')}
              </CardTitle>
              <span className='text-muted-foreground text-xs'>
                {t('Next carryover {{out}}', {
                  out: usd(pool.next_carryover_quota),
                })}
              </span>
            </CardHeader>
            <CardContent>
              {detail.items.length === 0 && (
                <p className='text-muted-foreground'>
                  {t('No prizes allocated into today pool.')}
                </p>
              )}
              <div className='divide-y'>
                {detail.items.map((item, index) => {
                  let status = t('Available')
                  if (item.status === 'expired') status = t('Expired')
                  if (item.status === 'sold_out') status = t('Exhausted')
                  const color = BAR_COLORS[index % BAR_COLORS.length]
                  return (
                    <div
                      key={item.id}
                      className='grid grid-cols-2 items-center gap-x-5 gap-y-3 py-4 first:pt-0 last:pb-0 lg:grid-cols-[1.4fr_1fr_1fr_.65fr]'
                    >
                      <div className='col-span-2 min-w-0 lg:col-span-1'>
                        <div className='flex flex-wrap items-center gap-2'>
                          <strong className='wrap-anywhere'>{item.name}</strong>
                          <Badge variant='outline'>{status}</Badge>
                          {item.is_highlight && (
                            <Badge variant='secondary'>{t('Highlight')}</Badge>
                          )}
                        </div>
                        <p className='text-muted-foreground mt-1 text-xs'>
                          {item.category === 'DYNAMIC'
                            ? t('Dynamic Prize')
                            : t('Fixed Prize')}{' '}
                          · {t('Unit Cost')} {usd(item.cost_value_quota)}
                        </p>
                      </div>
                      <div className='space-y-1.5'>
                        <div className='flex flex-wrap justify-between gap-1 text-xs'>
                          <span className='text-muted-foreground'>
                            {t('Budget Share')}
                          </span>
                          <strong>
                            {formatLotteryPercent(
                              item.budget_share_pct / 100,
                              locale
                            )}
                          </strong>
                        </div>
                        <div className='bg-muted h-2 overflow-hidden rounded-full'>
                          <div
                            className={`h-full rounded-full ${color}`}
                            style={{ width: `${item.budget_share_pct}%` }}
                          />
                        </div>
                      </div>
                      <div className='text-right tabular-nums'>
                        <p className='text-muted-foreground text-xs'>
                          {t('Total / Issued / Left')}
                        </p>
                        <p className='mt-1 font-semibold'>
                          {item.total_qty} / {item.issued_qty} /{' '}
                          {item.remaining_qty}
                        </p>
                      </div>
                      <div className='col-span-2 flex justify-between gap-1 text-right tabular-nums lg:col-span-1 lg:block'>
                        <p className='text-muted-foreground text-xs'>
                          {t('Issued cost')}
                        </p>
                        <strong>{usd(item.issued_cost_quota)}</strong>
                      </div>
                    </div>
                  )
                })}
              </div>
            </CardContent>
          </Card>
          <details className='bg-card rounded-xl border px-5 py-4 text-sm'>
            <summary className='cursor-pointer font-medium'>
              {t('Generation & Degradation Notes')}
            </summary>
            <div className='text-muted-foreground mt-4 space-y-2 text-xs'>
              <p>
                {t('Reconciliation diff: {{amount}}', {
                  amount: usd(detail.reconciliation_diff),
                })}
              </p>
              {detail.items.map((item) => (
                <p key={item.id}>
                  <strong>{item.name}</strong> · {t('Active Weight')}{' '}
                  {formatLotteryPercent(
                    item.active_weight_share_pct / 100,
                    locale
                  )}{' '}
                  · {item.allocation_reason}
                </p>
              ))}
              {detail.notes?.map((note) => (
                <p key={note}>{note}</p>
              ))}
            </div>
          </details>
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
              <Label htmlFor='lottery-sim-cash'>
                {t('Yesterday Net Cash (USD)')}
              </Label>
              <Input
                id='lottery-sim-cash'
                type='number'
                min='0'
                value={simCashUSD}
                disabled={simMutation.isPending}
                onChange={(e) => {
                  setSimResult(null)
                  setSimCashUSD(e.target.value)
                }}
              />
            </div>
            <div className='space-y-1'>
              <Label htmlFor='lottery-sim-carry'>
                {t('Carryover In (USD)')}
              </Label>
              <Input
                id='lottery-sim-carry'
                type='number'
                min='0'
                value={simCarryUSD}
                disabled={simMutation.isPending}
                onChange={(e) => {
                  setSimResult(null)
                  setSimCarryUSD(e.target.value)
                }}
              />
            </div>
            <div className='flex items-end'>
              <Button
                className='w-full'
                disabled={
                  simMutation.isPending ||
                  !simCashUSD ||
                  !simCarryUSD ||
                  Number(simCashUSD) < 0 ||
                  Number(simCarryUSD) < 0
                }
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
                      <th className='px-3 py-2 text-left'>{t('Allocated')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {simResult.items?.map((item) => (
                      <tr
                        key={`${item.prize_id}-${item.name}-${item.category}`}
                        className='border-b last:border-0'
                      >
                        <td className='px-3 py-2 font-medium'>{item.name}</td>
                        <td className='px-3 py-2 text-right'>
                          {item.total_qty}
                        </td>
                        <td className='text-muted-foreground px-3 py-2'>
                          {usd(item.cost_value_quota * item.total_qty)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {simResult.notes?.length > 0 ||
              simResult.skipped_items?.length ? (
                <details className='text-muted-foreground space-y-1 text-xs'>
                  <summary className='cursor-pointer'>
                    {t('Generation & Degradation Notes')}
                  </summary>
                  {[
                    ...(simResult.items ?? []),
                    ...(simResult.skipped_items ?? []),
                  ].map((item) => (
                    <p key={item.prize_id}>
                      {item.name} · {item.allocation_reason}
                    </p>
                  ))}
                  {simResult.notes?.map((n) => (
                    <div key={n}>• {n}</div>
                  ))}
                </details>
              ) : null}
            </div>
          ) : null}
        </DialogContent>
      </Dialog>

      <Dialog
        open={replenishOpen}
        onOpenChange={(open) => {
          setReplenishOpen(open)
          if (!open) setReplenishPreview(null)
        }}
      >
        <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-xl'>
          <DialogHeader>
            <DialogTitle>{t("Replenish Today's Pool")}</DialogTitle>
            <DialogDescription>
              {t(
                "Allocate additional prizes into today's pool from an extra budget. Issued prizes remain intact and any unallocated remainder is discarded."
              )}
            </DialogDescription>
          </DialogHeader>
          <div className='grid items-end gap-3 sm:grid-cols-[minmax(0,1fr)_auto]'>
            <div className='space-y-1'>
              <Label htmlFor='lottery-replenish-budget'>
                {t('Additional Budget (USD)')}
              </Label>
              <Input
                id='lottery-replenish-budget'
                type='number'
                min='0'
                step='0.01'
                value={replenishBudgetUSD}
                disabled={
                  replenishPreviewMutation.isPending ||
                  replenishMutation.isPending
                }
                onChange={(e) => {
                  setReplenishPreview(null)
                  setReplenishBudgetUSD(e.target.value)
                }}
              />
            </div>
            <Button
              variant='outline'
              disabled={
                replenishPreviewMutation.isPending ||
                replenishMutation.isPending ||
                replenishQuota <= 0
              }
              onClick={() => replenishPreviewMutation.mutate()}
            >
              {t('Preview Allocation')}
            </Button>
          </div>

          {replenishPreview ? (
            <div className='space-y-3 pt-2 text-sm'>
              <div className='flex flex-wrap gap-2 text-xs'>
                <Badge variant='outline'>
                  {t('Input: {{amount}}', {
                    amount: usd(replenishPreview.total_budget_quota),
                  })}
                </Badge>
                <Badge variant='outline'>
                  {t('Allocated: {{amount}}', {
                    amount: usd(replenishPreview.allocated_quota),
                  })}
                </Badge>
                <Badge variant='secondary'>
                  {t('Unused (discarded): {{amount}}', {
                    amount: usd(
                      Math.max(
                        0,
                        replenishPreview.total_budget_quota -
                          replenishPreview.allocated_quota
                      )
                    ),
                  })}
                </Badge>
              </div>
              {replenishPreview.allocated_quota <= 0 ? (
                <Alert variant='destructive'>
                  <AlertDescription className='text-xs'>
                    {t(
                      'Replenish budget is too small to allocate any active prize'
                    )}
                  </AlertDescription>
                </Alert>
              ) : (
                <div className='overflow-x-auto rounded-md border'>
                  <table className='w-full text-xs'>
                    <thead className='bg-muted/50 border-b'>
                      <tr>
                        <th className='px-3 py-2 text-left'>{t('Prize')}</th>
                        <th className='px-3 py-2 text-right'>{t('+Qty')}</th>
                        <th className='px-3 py-2 text-right'>
                          {t('Allocated')}
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {replenishPreview.items?.map((item) => (
                        <tr
                          key={`${item.prize_id}-${item.name}-${item.category}`}
                          className='border-b last:border-0'
                        >
                          <td className='px-3 py-2 font-medium'>{item.name}</td>
                          <td className='px-3 py-2 text-right tabular-nums'>
                            +{item.total_qty}
                          </td>
                          <td className='text-muted-foreground px-3 py-2 text-right tabular-nums'>
                            {usd(item.cost_value_quota * item.total_qty)}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
              <div className='flex justify-end gap-2 pt-1'>
                <Button
                  variant='ghost'
                  disabled={replenishMutation.isPending}
                  onClick={() => {
                    setReplenishOpen(false)
                    setReplenishPreview(null)
                  }}
                >
                  {t('Cancel')}
                </Button>
                <Button
                  disabled={
                    replenishMutation.isPending ||
                    replenishPreview.allocated_quota <= 0
                  }
                  onClick={() => replenishMutation.mutate()}
                >
                  {t('Confirm Replenish')}
                </Button>
              </div>
            </div>
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  )
}
