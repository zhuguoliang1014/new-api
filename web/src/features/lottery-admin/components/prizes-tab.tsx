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
import { Edit, Plus, Trash2 } from 'lucide-react'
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
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import {
  formatLotteryUSD,
  quotaToUSDInput,
  usdInputToQuota,
} from '@/features/lottery/lib/lottery-format'
import type {
  LotteryPrizeCategory,
  LotteryPrizeType,
} from '@/features/lottery/types'
import { useStatus } from '@/hooks/use-status'
import { toIntlLocale } from '@/i18n/languages'
import { handleServerError } from '@/lib/handle-server-error'

import {
  createAdminLotteryPrize,
  deleteAdminLotteryPrize,
  listAdminLotteryPrizes,
  updateAdminLotteryPrize,
} from '../api'
import type { LotteryPrize, LotteryPrizePayload } from '../types'

const EMPTY_FORM: LotteryPrizePayload = {
  category: 'FIXED',
  prize_type: 'GIFT_BALANCE',
  sku_code: '',
  name: '',
  plan_id: 0,
  face_value_quota: 0,
  cost_value_quota: 0,
  max_quantity: 0,
  min_quantity: 0,
  budget_ratio: 0,
  weight: 10,
  is_active: true,
  sort_order: 0,
  min_yesterday_cash_quota: 0,
  exclude_bonus_draw: false,
}

export function PrizesTab() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { status } = useStatus()
  const quotaPerUnit = status?.quota_per_unit as number | undefined
  const queryClient = useQueryClient()

  const prizesQuery = useQuery({
    queryKey: ['lottery-admin', 'prizes'],
    queryFn: listAdminLotteryPrizes,
  })

  const [dialogOpen, setDialogOpen] = useState(false)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [form, setForm] = useState<LotteryPrizePayload>(EMPTY_FORM)
  const [confirmLowCost, setConfirmLowCost] = useState(false)
  const [deletingPrize, setDeletingPrize] = useState<LotteryPrize | null>(null)

  const saveMutation = useMutation({
    mutationFn: (payload: LotteryPrizePayload) => {
      if (editingId !== null) {
        return updateAdminLotteryPrize(editingId, payload)
      }
      return createAdminLotteryPrize(payload)
    },
    onSuccess: () => {
      toast.success(t('Prize saved'))
      setDialogOpen(false)
      setConfirmLowCost(false)
      setEditingId(null)
      void queryClient.invalidateQueries({ queryKey: ['lottery-admin'] })
    },
    onError: (err) => handleServerError(err, t('Failed to save prize')),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => deleteAdminLotteryPrize(id),
    onSuccess: () => {
      toast.success(t('Prize deleted'))
      setDeletingPrize(null)
      void queryClient.invalidateQueries({ queryKey: ['lottery-admin'] })
    },
    onError: (err) => handleServerError(err, t('Failed to delete prize')),
  })

  if (prizesQuery.isLoading) {
    return <LoadingState message={t('Loading prizes...')} />
  }
  if (prizesQuery.error || !prizesQuery.data) {
    return (
      <ErrorState
        title={t('Failed to load prizes')}
        onRetry={() => void prizesQuery.refetch()}
      />
    )
  }

  const { prizes, plans } = prizesQuery.data
  const fixedRatioSum = prizes
    .filter((p) => p.category === 'FIXED' && p.is_active)
    .reduce((acc, p) => acc + p.budget_ratio, 0)

  const openCreate = (category: LotteryPrizeCategory) => {
    setEditingId(null)
    setForm({
      ...EMPTY_FORM,
      category,
      prize_type: category === 'FIXED' ? 'GIFT_BALANCE' : 'SUBSCRIPTION',
    })
    setDialogOpen(true)
  }

  const openEdit = (p: LotteryPrize) => {
    setEditingId(p.id)
    setForm({
      category: p.category,
      prize_type: p.prize_type,
      sku_code: p.sku_code,
      name: p.name,
      plan_id: p.plan_id,
      face_value_quota: p.face_value_quota,
      cost_value_quota: p.cost_value_quota,
      max_quantity: p.max_quantity,
      min_quantity: p.min_quantity,
      budget_ratio: p.budget_ratio,
      weight: p.weight,
      is_active: p.is_active,
      sort_order: p.sort_order,
      min_yesterday_cash_quota: p.min_yesterday_cash_quota ?? 0,
      exclude_bonus_draw: p.exclude_bonus_draw ?? false,
    })
    setDialogOpen(true)
  }

  const handleSubmit = (confirmed = false) => {
    const sanitized: LotteryPrizePayload = {
      ...form,
      plan_id: form.prize_type === 'SUBSCRIPTION' ? form.plan_id : 0,
      face_value_quota:
        form.prize_type === 'GIFT_BALANCE' ? form.face_value_quota : 0,
      max_quantity: form.category === 'DYNAMIC' ? form.max_quantity : 0,
      min_quantity: form.category === 'FIXED' ? form.min_quantity : 0,
      budget_ratio: form.category === 'FIXED' ? form.budget_ratio : 0,
    }
    const needsConfirm =
      sanitized.category === 'DYNAMIC' &&
      sanitized.prize_type === 'GIFT_BALANCE' &&
      sanitized.cost_value_quota > 0 &&
      sanitized.cost_value_quota < sanitized.face_value_quota
    if (needsConfirm && !confirmed) {
      setConfirmLowCost(true)
      return
    }
    saveMutation.mutate({ ...sanitized, confirm_below_face_value: confirmed })
  }

  const formatPlanOption = (pl: (typeof plans)[number]) =>
    pl.enabled
      ? `${pl.title} (¥${pl.price_cny})`
      : `${pl.title} (¥${pl.price_cny}) · ${t('Disabled')}`

  const planById = new Map(plans.map((pl) => [pl.id, pl]))
  const enabledPlans = plans.filter((pl) => pl.enabled)
  const disabledPlans = plans.filter((pl) => !pl.enabled)
  const selectedPlan = planById.get(form.plan_id)

  const categoryLabel =
    form.category === 'DYNAMIC' ? t('Dynamic Prize') : t('Fixed Prize')
  const prizeTypeLabel =
    form.prize_type === 'SUBSCRIPTION' ? t('Subscription') : t('Gift Balance')

  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex items-center gap-2'>
          <Button onClick={() => openCreate('DYNAMIC')}>
            <Plus className='mr-2 size-4' aria-hidden='true' />
            {t('Add Dynamic Prize')}
          </Button>
          <Button variant='outline' onClick={() => openCreate('FIXED')}>
            <Plus className='mr-2 size-4' aria-hidden='true' />
            {t('Add Fixed Prize')}
          </Button>
        </div>
        {Math.abs(fixedRatioSum - 1) > 1e-4 && fixedRatioSum > 0 ? (
          <Badge variant='secondary'>
            {t('Fixed ratio sum: {{pct}}% (auto-normalized)', {
              pct: (fixedRatioSum * 100).toFixed(1),
            })}
          </Badge>
        ) : null}
      </div>

      {prizes.length === 0 ? (
        <EmptyState
          title={t('No prizes configured yet')}
          description={t(
            'Add fixed gift balance prizes and optional limited dynamic prizes.'
          )}
        />
      ) : (
        <Card>
          <CardHeader>
            <CardTitle className='text-base'>{t('Prize Templates')}</CardTitle>
          </CardHeader>
          <CardContent>
            <div className='overflow-x-auto rounded-md border'>
              <table className='w-full text-sm'>
                <thead className='bg-muted/50 border-b text-xs'>
                  <tr>
                    <th className='px-3 py-2 text-left'>{t('Name')}</th>
                    <th className='px-3 py-2 text-left'>{t('Category')}</th>
                    <th className='px-3 py-2 text-left'>{t('Type')}</th>
                    <th className='px-3 py-2 text-right'>{t('Face Value')}</th>
                    <th className='px-3 py-2 text-right'>{t('Cost Value')}</th>
                    <th className='px-3 py-2 text-right'>{t('Qty Rule')}</th>
                    <th className='px-3 py-2 text-left'>{t('Eligibility')}</th>
                    <th className='px-3 py-2 text-right'>{t('Weight')}</th>
                    <th className='px-3 py-2 text-left'>{t('Active')}</th>
                    <th className='px-3 py-2 text-right'>{t('Actions')}</th>
                  </tr>
                </thead>
                <tbody>
                  {prizes.map((p) => {
                    const matchedPlan =
                      p.prize_type === 'SUBSCRIPTION'
                        ? planById.get(p.plan_id)
                        : undefined
                    return (
                      <tr
                        key={p.id}
                        className='hover:bg-muted/30 border-b transition-colors last:border-0'
                      >
                        <td className='px-3 py-2 font-medium'>{p.name}</td>
                        <td className='px-3 py-2'>
                          <Badge
                            variant={
                              p.category === 'DYNAMIC' ? 'default' : 'secondary'
                            }
                          >
                            {p.category === 'DYNAMIC'
                              ? t('Dynamic Prize')
                              : t('Fixed Prize')}
                          </Badge>
                        </td>
                        <td className='px-3 py-2'>
                          <Badge variant='outline' className='text-xs'>
                            {p.prize_type === 'SUBSCRIPTION'
                              ? t('Subscription')
                              : t('Gift Balance')}
                          </Badge>
                        </td>
                        <td className='px-3 py-2 text-right tabular-nums'>
                          {p.prize_type === 'GIFT_BALANCE' ? (
                            formatLotteryUSD(
                              p.face_value_quota,
                              quotaPerUnit,
                              locale
                            )
                          ) : (
                            <span className='text-muted-foreground text-xs'>
                              {matchedPlan ? matchedPlan.title : '-'}
                            </span>
                          )}
                        </td>
                        <td className='px-3 py-2 text-right tabular-nums'>
                          {formatLotteryUSD(
                            p.cost_value_quota,
                            quotaPerUnit,
                            locale
                          )}
                        </td>
                        <td className='px-3 py-2 text-right text-xs tabular-nums'>
                          {p.category === 'DYNAMIC'
                            ? `max ${p.max_quantity}`
                            : `min ${p.min_quantity} · ${(p.budget_ratio * 100).toFixed(0)}%`}
                        </td>
                        <td className='px-3 py-2'>
                          {p.min_yesterday_cash_quota > 0 ||
                          p.exclude_bonus_draw ? (
                            <div className='flex flex-wrap gap-1'>
                              {p.min_yesterday_cash_quota > 0 ? (
                                <Badge variant='outline' className='text-xs'>
                                  {t('Min {{amount}}', {
                                    amount: formatLotteryUSD(
                                      p.min_yesterday_cash_quota,
                                      quotaPerUnit,
                                      locale
                                    ),
                                  })}
                                </Badge>
                              ) : null}
                              {p.exclude_bonus_draw ? (
                                <Badge variant='secondary' className='text-xs'>
                                  {t('Daily Draws Only')}
                                </Badge>
                              ) : null}
                            </div>
                          ) : (
                            <span className='text-muted-foreground text-xs'>
                              -
                            </span>
                          )}
                        </td>
                        <td className='px-3 py-2 text-right tabular-nums'>
                          {p.weight}
                        </td>
                        <td className='px-3 py-2'>
                          <Badge variant={p.is_active ? 'default' : 'outline'}>
                            {p.is_active ? t('On') : t('Off')}
                          </Badge>
                        </td>
                        <td className='px-3 py-2 text-right'>
                          <div className='inline-flex items-center gap-1'>
                            <Button
                              variant='ghost'
                              size='icon'
                              aria-label={t('Edit prize')}
                              onClick={() => openEdit(p)}
                            >
                              <Edit className='size-4' aria-hidden='true' />
                            </Button>
                            <Button
                              variant='ghost'
                              size='icon'
                              aria-label={t('Delete prize')}
                              onClick={() => setDeletingPrize(p)}
                            >
                              <Trash2 className='size-4' aria-hidden='true' />
                            </Button>
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          </CardContent>
        </Card>
      )}

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className='sm:max-w-lg'>
          <DialogHeader>
            <DialogTitle>
              {editingId !== null ? t('Edit Prize') : t('Create Prize')}
            </DialogTitle>
          </DialogHeader>
          <div className='space-y-4'>
            <div className='grid grid-cols-2 items-end gap-3'>
              <div className='space-y-1'>
                <Label>{t('Category')}</Label>
                <Select
                  value={form.category}
                  onValueChange={(v) => {
                    if (!v) return
                    const cat = v as LotteryPrizeCategory
                    if (cat === 'FIXED') {
                      setForm({
                        ...form,
                        category: cat,
                        prize_type: 'GIFT_BALANCE',
                        plan_id: 0,
                        max_quantity: 0,
                        cost_value_quota: form.face_value_quota,
                      })
                    } else {
                      setForm({
                        ...form,
                        category: cat,
                        min_quantity: 0,
                        budget_ratio: 0,
                      })
                    }
                  }}
                >
                  <SelectTrigger className='w-full'>
                    <SelectValue>{categoryLabel}</SelectValue>
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectItem value='DYNAMIC'>
                      {t('Dynamic Prize')}
                    </SelectItem>
                    <SelectItem value='FIXED'>{t('Fixed Prize')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className='space-y-1'>
                <Label>{t('Type')}</Label>
                <Select
                  value={form.prize_type}
                  disabled={form.category === 'FIXED'}
                  onValueChange={(v) => {
                    if (!v) return
                    const nextType = v as LotteryPrizeType
                    if (nextType === 'GIFT_BALANCE') {
                      setForm({
                        ...form,
                        prize_type: nextType,
                        plan_id: 0,
                      })
                    } else {
                      setForm({
                        ...form,
                        prize_type: nextType,
                        face_value_quota: 0,
                      })
                    }
                  }}
                >
                  <SelectTrigger className='w-full'>
                    <SelectValue>{prizeTypeLabel}</SelectValue>
                  </SelectTrigger>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectItem value='GIFT_BALANCE'>
                      {t('Gift Balance')}
                    </SelectItem>
                    <SelectItem value='SUBSCRIPTION'>
                      {t('Subscription')}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className='grid grid-cols-2 items-end gap-3'>
              <div className='space-y-1'>
                <Label>{t('Prize Name')}</Label>
                <Input
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('SKU Code')}</Label>
                <Input
                  value={form.sku_code}
                  onChange={(e) =>
                    setForm({ ...form, sku_code: e.target.value })
                  }
                />
              </div>
            </div>

            {form.prize_type === 'SUBSCRIPTION' ? (
              <div className='space-y-1'>
                <Label>{t('Subscription Plan')}</Label>
                <Select
                  value={form.plan_id > 0 ? String(form.plan_id) : ''}
                  onValueChange={(v) => {
                    const pid = Number.parseInt(String(v), 10) || 0
                    const ref = plans.find((pl) => pl.id === pid)
                    setForm({
                      ...form,
                      plan_id: pid,
                      name: form.name || ref?.title || '',
                      cost_value_quota:
                        form.cost_value_quota > 0
                          ? form.cost_value_quota
                          : (ref?.suggested_cost_quota ?? 0),
                    })
                  }}
                >
                  <SelectTrigger className='w-full'>
                    <SelectValue placeholder={t('Select a plan')}>
                      {selectedPlan
                        ? formatPlanOption(selectedPlan)
                        : undefined}
                    </SelectValue>
                  </SelectTrigger>
                  <SelectContent
                    alignItemWithTrigger={false}
                    className='max-h-72'
                  >
                    {enabledPlans.length > 0 ? (
                      <SelectGroup>
                        <SelectLabel>{t('Enabled Plans')}</SelectLabel>
                        {enabledPlans.map((pl) => (
                          <SelectItem key={pl.id} value={String(pl.id)}>
                            {formatPlanOption(pl)}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    ) : null}
                    {enabledPlans.length > 0 && disabledPlans.length > 0 ? (
                      <SelectSeparator />
                    ) : null}
                    {disabledPlans.length > 0 ? (
                      <SelectGroup>
                        <SelectLabel>{t('Disabled Plans')}</SelectLabel>
                        {disabledPlans.map((pl) => (
                          <SelectItem key={pl.id} value={String(pl.id)}>
                            {formatPlanOption(pl)}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    ) : null}
                  </SelectContent>
                </Select>
                {selectedPlan ? (
                  <p className='text-muted-foreground text-xs'>
                    {t('Suggested cost from plan price: {{amount}}', {
                      amount: formatLotteryUSD(
                        selectedPlan.suggested_cost_quota,
                        quotaPerUnit,
                        locale
                      ),
                    })}
                  </p>
                ) : null}
              </div>
            ) : (
              <div className='space-y-1'>
                <Label>{t('Face Value (USD)')}</Label>
                <Input
                  type='number'
                  min='0'
                  step='0.01'
                  value={quotaToUSDInput(form.face_value_quota, quotaPerUnit)}
                  onChange={(e) => {
                    const q = usdInputToQuota(e.target.value, quotaPerUnit)
                    setForm({
                      ...form,
                      face_value_quota: q,
                      cost_value_quota:
                        form.category === 'FIXED' ? q : form.cost_value_quota,
                    })
                  }}
                />
              </div>
            )}

            <div className='grid grid-cols-2 items-end gap-3'>
              <div className='space-y-1'>
                <Label>{t('Pool Cost Value (USD)')}</Label>
                <Input
                  type='number'
                  min='0'
                  step='0.01'
                  disabled={form.category === 'FIXED'}
                  value={quotaToUSDInput(form.cost_value_quota, quotaPerUnit)}
                  onChange={(e) =>
                    setForm({
                      ...form,
                      cost_value_quota: usdInputToQuota(
                        e.target.value,
                        quotaPerUnit
                      ),
                    })
                  }
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('Weight')}</Label>
                <Input
                  type='number'
                  min='0'
                  value={form.weight}
                  onChange={(e) =>
                    setForm({
                      ...form,
                      weight: Number.parseInt(e.target.value, 10) || 0,
                    })
                  }
                />
              </div>
            </div>

            {form.category === 'DYNAMIC' &&
            form.prize_type === 'GIFT_BALANCE' &&
            form.cost_value_quota > 0 &&
            form.cost_value_quota < form.face_value_quota ? (
              <Alert variant='destructive'>
                <AlertDescription className='text-xs'>
                  {t(
                    'Warning: cost value is lower than face value. Saving requires explicit confirmation.'
                  )}
                </AlertDescription>
              </Alert>
            ) : null}

            {form.category === 'DYNAMIC' ? (
              <div className='grid grid-cols-2 items-end gap-3'>
                <div className='space-y-1'>
                  <Label>{t('Max Daily Quantity')}</Label>
                  <Input
                    type='number'
                    min='0'
                    value={form.max_quantity}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        max_quantity: Number.parseInt(e.target.value, 10) || 0,
                      })
                    }
                  />
                </div>
                <div className='space-y-1'>
                  <Label>{t('Sort Order')}</Label>
                  <Input
                    type='number'
                    value={form.sort_order}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        sort_order: Number.parseInt(e.target.value, 10) || 0,
                      })
                    }
                  />
                </div>
              </div>
            ) : (
              <div className='grid items-end gap-3 sm:grid-cols-3'>
                <div className='space-y-1'>
                  <Label>{t('Min Floor Quantity')}</Label>
                  <Input
                    type='number'
                    min='0'
                    value={form.min_quantity}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        min_quantity: Number.parseInt(e.target.value, 10) || 0,
                      })
                    }
                  />
                </div>
                <div className='space-y-1'>
                  <Label>{t('Expansion Ratio (%)')}</Label>
                  <Input
                    type='number'
                    min='0'
                    step='1'
                    value={Number((form.budget_ratio * 100).toFixed(2))}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        budget_ratio:
                          (Number.parseFloat(e.target.value) || 0) / 100,
                      })
                    }
                  />
                </div>
                <div className='space-y-1'>
                  <Label>{t('Sort Order')}</Label>
                  <Input
                    type='number'
                    value={form.sort_order}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        sort_order: Number.parseInt(e.target.value, 10) || 0,
                      })
                    }
                  />
                </div>
              </div>
            )}

            <div className='bg-muted/30 space-y-3 rounded-lg border p-3'>
              <div className='space-y-1'>
                <Label htmlFor='lottery-prize-min-spend'>
                  {t('Min Yesterday Spend (USD, 0 = Any)')}
                </Label>
                <Input
                  id='lottery-prize-min-spend'
                  type='number'
                  min='0'
                  step='0.01'
                  value={quotaToUSDInput(
                    form.min_yesterday_cash_quota,
                    quotaPerUnit
                  )}
                  onChange={(e) =>
                    setForm({
                      ...form,
                      min_yesterday_cash_quota: usdInputToQuota(
                        e.target.value,
                        quotaPerUnit
                      ),
                    })
                  }
                />
              </div>
              <div className='flex items-start justify-between gap-3'>
                <div className='space-y-0.5'>
                  <Label htmlFor='lottery-prize-allow-bonus'>
                    {t('Allow Bonus Draws')}
                  </Label>
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'When off, only daily consumption draws can win this prize.'
                    )}
                  </p>
                </div>
                <Switch
                  id='lottery-prize-allow-bonus'
                  checked={!form.exclude_bonus_draw}
                  onCheckedChange={(checked) =>
                    setForm({ ...form, exclude_bonus_draw: !checked })
                  }
                />
              </div>
            </div>

            <div className='flex items-center justify-between pt-2'>
              <div className='flex items-center gap-2'>
                <Switch
                  checked={form.is_active}
                  onCheckedChange={(checked) =>
                    setForm({ ...form, is_active: checked })
                  }
                />
                <Label>{t('Active')}</Label>
              </div>
              <Button
                disabled={saveMutation.isPending}
                onClick={() => handleSubmit(false)}
              >
                {t('Save Prize')}
              </Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={confirmLowCost}
        onOpenChange={setConfirmLowCost}
        title={t('Confirm Cost Below Face Value')}
        desc={t(
          'This gift balance prize deducts less from the pool budget than the balance actually credited to winners. Are you sure you want to save?'
        )}
        confirmText={t('Confirm & Save')}
        destructive
        isLoading={saveMutation.isPending}
        handleConfirm={() => handleSubmit(true)}
      />

      <ConfirmDialog
        open={deletingPrize !== null}
        onOpenChange={(open) => {
          if (!open) setDeletingPrize(null)
        }}
        title={t('Delete Prize?')}
        desc={t(
          'Historical daily pool snapshots will remain intact. Future pools will no longer include this prize.'
        )}
        confirmText={t('Delete')}
        destructive
        isLoading={deleteMutation.isPending}
        handleConfirm={() => {
          if (deletingPrize) deleteMutation.mutate(deletingPrize.id)
        }}
      />
    </div>
  )
}
