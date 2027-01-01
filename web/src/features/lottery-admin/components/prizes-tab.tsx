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
import { Edit, Plus, Trash2, Crown, Coins } from 'lucide-react'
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
  formatLotteryPercent,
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
import { NumberField } from './number-field'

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

  const prizes = prizesQuery.data.prizes ?? []
  const plans = prizesQuery.data.plans ?? []
  const fixedRatioSum = prizes
    .filter((p) => p.category === 'FIXED' && p.is_active)
    .reduce((acc, p) => acc + p.budget_ratio, 0)

  const openCreate = (category: LotteryPrizeCategory) => {
    setEditingId(null)
    setForm({
      ...EMPTY_FORM,
      max_quantity: category === 'DYNAMIC' ? 1 : 0,
      min_quantity: category === 'FIXED' ? 1 : 0,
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
      release_schedule_json: p.release_schedule_json,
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

  const unit = quotaPerUnit || 500000
  const usd = (value: number) => formatLotteryUSD(value, quotaPerUnit, locale)
  const limited = form.category === 'DYNAMIC'
  const unitCost = form.cost_value_quota || form.face_value_quota
  const quantity = limited ? form.max_quantity : form.min_quantity
  const eligibleWeight = prizes.reduce(
    (total, p) =>
      p.id !== editingId && p.is_active ? total + p.weight : total,
    0
  )
  const weightShare =
    form.weight > 0 ? form.weight / (eligibleWeight + form.weight) : 0
  const cannotSave =
    saveMutation.isPending ||
    !form.name.trim() ||
    (form.prize_type === 'SUBSCRIPTION' && !form.plan_id) ||
    (form.is_active && unitCost <= 0) ||
    (form.is_active &&
      form.prize_type === 'GIFT_BALANCE' &&
      form.face_value_quota <= 0)
  const categories = [
    {
      key: 'FIXED',
      title: t('Fixed Prize'),
      hint: t('Reserve gift balances first. Split any extra budget by ratio.'),
      action: t('Add Fixed Prize'),
    },
    {
      key: 'DYNAMIC',
      title: t('Dynamic Prize'),
      hint: t(
        'Use the remaining budget for subscriptions or balances, up to the daily limit.'
      ),
      action: t('Add Dynamic Prize'),
    },
  ] as const
  return (
    <div className='space-y-5'>
      <div className='grid gap-4 lg:grid-cols-2'>
        {categories.map((category) => (
          <div
            key={category.key}
            className='bg-card flex flex-wrap items-center justify-between gap-3 rounded-xl border p-4'
          >
            <p className='text-muted-foreground min-w-40 flex-1 text-sm leading-relaxed'>
              {category.hint}
            </p>
            <Button
              variant={category.key === 'FIXED' ? 'default' : 'outline'}
              onClick={() => openCreate(category.key)}
            >
              <Plus aria-hidden='true' />
              {category.action}
            </Button>
          </div>
        ))}
      </div>
      {Math.abs(fixedRatioSum - 1) > 1e-4 && fixedRatioSum > 0 && (
        <p className='text-muted-foreground text-xs'>
          {t('Fixed ratio sum: {{pct}}% (auto-normalized)', {
            pct: (fixedRatioSum * 100).toFixed(1),
          })}
        </p>
      )}
      {prizes.length === 0 ? (
        <EmptyState
          title={t('No prizes configured yet')}
          description={t(
            'Add fixed gift balance prizes and optional limited dynamic prizes.'
          )}
        />
      ) : (
        categories.map((category) => {
          const items = prizes.filter((p) => p.category === category.key)
          if (!items.length) return null
          return (
            <section key={category.key} className='space-y-3'>
              <div className='flex items-center gap-2'>
                <h3 className='font-semibold'>{category.title}</h3>
                <Badge variant='secondary'>{items.length}</Badge>
              </div>
              <ul className='bg-card divide-y rounded-xl border'>
                {items.map((p) => {
                  const subscription = p.prize_type === 'SUBSCRIPTION'
                  const Icon = subscription ? Crown : Coins
                  return (
                    <li
                      key={p.id}
                      className='grid grid-cols-[1fr_auto] items-center gap-4 px-4 py-4 lg:grid-cols-[1.4fr_1.2fr_1fr_auto]'
                    >
                      <div className='flex min-w-0 items-center gap-3'>
                        <span
                          className={
                            subscription
                              ? 'rounded-xl bg-teal-500/10 p-2.5 text-teal-500'
                              : 'rounded-xl bg-amber-500/10 p-2.5 text-amber-500'
                          }
                        >
                          <Icon className='size-5' aria-hidden='true' />
                        </span>
                        <div className='min-w-0'>
                          <div className='flex flex-wrap items-center gap-2'>
                            <strong className='wrap-anywhere'>{p.name}</strong>
                            <Badge
                              variant={p.is_active ? 'secondary' : 'outline'}
                            >
                              {p.is_active ? t('On') : t('Off')}
                            </Badge>
                          </div>
                          <p className='text-muted-foreground mt-1 text-xs wrap-anywhere'>
                            <span>
                              {subscription
                                ? t('Subscription')
                                : t('Gift Balance')}
                            </span>{' '}
                            ·{' '}
                            {subscription
                              ? planById.get(p.plan_id)?.title
                              : usd(p.face_value_quota)}
                          </p>
                        </div>
                      </div>
                      <div className='space-y-1 text-xs tabular-nums'>
                        <p>
                          {t('Unit Cost')} {usd(p.cost_value_quota)} ·{' '}
                          {t('Weight')} {p.weight}
                        </p>
                        <p className='text-muted-foreground'>
                          {p.category === 'DYNAMIC'
                            ? t('Max Daily Quantity')
                            : t('Min Floor Quantity')}{' '}
                          {p.category === 'DYNAMIC'
                            ? p.max_quantity
                            : p.min_quantity}{' '}
                          {p.category === 'FIXED' &&
                            ` · ${formatLotteryPercent(p.budget_ratio, locale)}`}
                        </p>
                      </div>
                      <div className='flex flex-wrap gap-1 text-xs'>
                        {p.min_yesterday_cash_quota > 0 && (
                          <Badge variant='outline'>
                            {t('Min {{amount}}', {
                              amount: usd(p.min_yesterday_cash_quota),
                            })}
                          </Badge>
                        )}
                        {p.exclude_bonus_draw && (
                          <Badge variant='secondary'>
                            {t('Daily Draws Only')}
                          </Badge>
                        )}
                        {p.min_yesterday_cash_quota === 0 &&
                          !p.exclude_bonus_draw && (
                            <span className='text-muted-foreground'>
                              {t('No restrictions')}
                            </span>
                          )}
                      </div>
                      <div className='flex justify-end gap-1'>
                        <Button
                          aria-label={t('Edit prize')}
                          variant='outline'
                          size='sm'
                          onClick={() => openEdit(p)}
                        >
                          <Edit aria-hidden='true' />
                          {t('Edit')}
                        </Button>
                        <Button
                          variant='ghost'
                          size='icon'
                          aria-label={t('Delete prize')}
                          onClick={() => setDeletingPrize(p)}
                        >
                          <Trash2 aria-hidden='true' />
                        </Button>
                      </div>
                    </li>
                  )
                })}
              </ul>
            </section>
          )
        })
      )}
      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className='flex max-h-[90dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl'>
          <DialogHeader className='border-b px-5 py-4'>
            <DialogTitle>
              {editingId !== null ? t('Edit Prize') : t('Create Prize')}
            </DialogTitle>
          </DialogHeader>
          <form
            className='flex min-h-0 flex-col'
            onSubmit={(e) => {
              e.preventDefault()
              if (!cannotSave) handleSubmit(false)
            }}
          >
            <div className='min-h-0 space-y-4 overflow-y-auto p-5 text-sm'>
              <div className='grid grid-cols-2 items-end gap-3'>
                <div className='space-y-1'>
                  <Label htmlFor='lottery-category'>{t('Category')}</Label>
                  <Select
                    value={form.category}
                    onValueChange={(v) => {
                      if (!v) return
                      const cat = v as LotteryPrizeCategory
                      if (cat === form.category) return
                      if (cat === 'FIXED') {
                        setForm({
                          ...form,
                          category: cat,
                          prize_type: 'GIFT_BALANCE',
                          plan_id: 0,
                          max_quantity: 0,
                          cost_value_quota: form.face_value_quota,
                          min_quantity: 1,
                        })
                      } else {
                        setForm({
                          ...form,
                          category: cat,
                          max_quantity: 1,
                          min_quantity: 0,
                          budget_ratio: 0,
                        })
                      }
                    }}
                  >
                    <SelectTrigger id='lottery-category' className='w-full'>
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
                  <Label htmlFor='lottery-type'>{t('Type')}</Label>
                  <Select
                    value={form.prize_type}
                    disabled={form.category === 'FIXED'}
                    onValueChange={(v) => {
                      if (!v) return
                      const nextType = v as LotteryPrizeType
                      if (nextType === form.prize_type) return
                      if (nextType === 'GIFT_BALANCE') {
                        setForm({
                          ...form,
                          prize_type: nextType,
                          cost_value_quota: 0,
                          plan_id: 0,
                        })
                      } else {
                        setForm({
                          ...form,
                          prize_type: nextType,
                          cost_value_quota: 0,
                          face_value_quota: 0,
                        })
                      }
                    }}
                  >
                    <SelectTrigger id='lottery-type' className='w-full'>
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
                  <Label htmlFor='lottery-prize-name'>{t('Prize Name')}</Label>
                  <Input
                    id='lottery-prize-name'
                    value={form.name}
                    onChange={(e) => setForm({ ...form, name: e.target.value })}
                  />
                </div>
                <div className='space-y-1'>
                  <Label htmlFor='lottery-sku-code'>{t('SKU Code')}</Label>
                  <Input
                    id='lottery-sku-code'
                    value={form.sku_code}
                    onChange={(e) =>
                      setForm({ ...form, sku_code: e.target.value })
                    }
                  />
                </div>
              </div>

              {form.prize_type === 'SUBSCRIPTION' ? (
                <div className='space-y-1'>
                  <Label htmlFor='lottery-subscription-plan'>
                    {t('Subscription Plan')}
                  </Label>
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
                          form.cost_value_quota > 0 &&
                          form.cost_value_quota !==
                            selectedPlan?.suggested_cost_quota
                            ? form.cost_value_quota
                            : (ref?.suggested_cost_quota ?? 0),
                      })
                    }}
                  >
                    <SelectTrigger
                      id='lottery-subscription-plan'
                      className='w-full'
                    >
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
                <NumberField
                  decimal
                  label={t('Face Value (USD)')}
                  value={form.face_value_quota / unit}
                  onChange={(value) => {
                    const face = Math.round(value * unit)
                    setForm({
                      ...form,
                      face_value_quota: face,
                      cost_value_quota:
                        !limited ||
                        form.cost_value_quota === form.face_value_quota
                          ? face
                          : form.cost_value_quota,
                    })
                  }}
                />
              )}
              <h4 className='border-t pt-4 text-sm font-semibold'>
                {t('Budget')} · {t('Qty Rule')}
              </h4>
              <div className='grid grid-cols-2 items-end gap-3'>
                <NumberField
                  decimal
                  label={t('Pool Cost Value (USD)')}
                  disabled={!limited}
                  value={form.cost_value_quota / unit}
                  onChange={(value) =>
                    setForm({
                      ...form,
                      cost_value_quota: Math.round(value * unit),
                    })
                  }
                />
                <NumberField
                  label={t('Prize weight')}
                  value={form.weight}
                  onChange={(weight) => setForm({ ...form, weight })}
                />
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

              <div className='grid grid-cols-2 items-end gap-3 sm:flex [&>*]:flex-1'>
                {limited ? (
                  <NumberField
                    label={t('Max Daily Quantity')}
                    value={form.max_quantity}
                    onChange={(max_quantity) =>
                      setForm({ ...form, max_quantity })
                    }
                  />
                ) : (
                  <>
                    <NumberField
                      label={t('Min Floor Quantity')}
                      value={form.min_quantity}
                      onChange={(min_quantity) =>
                        setForm({ ...form, min_quantity })
                      }
                    />
                    <NumberField
                      decimal
                      label={t('Expansion Ratio (%)')}
                      value={Number((form.budget_ratio * 100).toFixed(8))}
                      onChange={(ratio) =>
                        setForm({ ...form, budget_ratio: ratio / 100 })
                      }
                    />
                  </>
                )}
                <NumberField
                  label={t('Sort Order')}
                  value={form.sort_order}
                  min={Number.MIN_SAFE_INTEGER}
                  onChange={(sort_order) => setForm({ ...form, sort_order })}
                />
              </div>
              <div className='space-y-1 rounded-xl bg-teal-500/7 p-3 text-sm'>
                <p className='font-medium'>
                  {limited ? t('Max Daily Quantity') : t('Min Floor Quantity')}{' '}
                  · {quantity} × {usd(unitCost)} = {usd(quantity * unitCost)}
                </p>
                <p className='text-muted-foreground text-xs leading-relaxed'>
                  {limited ? categories[1].hint : categories[0].hint}
                </p>
                {form.is_active && (
                  <p className='text-muted-foreground text-xs leading-relaxed'>
                    {t(
                      'Per-unit weight share is {{rate}} among active prizes; actual draw odds scale by weight × remaining stock.',
                      { rate: formatLotteryPercent(weightShare, locale) }
                    )}
                  </p>
                )}
              </div>
              <h4 className='text-sm font-semibold'>{t('Eligibility')}</h4>
              <div className='bg-muted/30 space-y-3 rounded-lg border p-3'>
                <NumberField
                  label={t('Min Yesterday Spend (USD, 0 = Any)')}
                  decimal
                  value={form.min_yesterday_cash_quota / unit}
                  onChange={(amount) =>
                    setForm({
                      ...form,
                      min_yesterday_cash_quota: Math.round(amount * unit),
                    })
                  }
                />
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
            </div>
            <div className='flex shrink-0 items-center justify-between border-t px-5 py-3'>
              <div className='flex items-center gap-2'>
                <Switch
                  id='lottery-active'
                  checked={form.is_active}
                  onCheckedChange={(checked) =>
                    setForm({ ...form, is_active: checked })
                  }
                />
                <Label htmlFor='lottery-active'>{t('Active')}</Label>
              </div>
              <Button type='submit' disabled={cannotSave}>
                {t('Save Prize')}
              </Button>
            </div>
          </form>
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
