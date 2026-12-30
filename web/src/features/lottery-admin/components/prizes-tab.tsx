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
  SelectItem,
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
    })
    setDialogOpen(true)
  }

  const handleSubmit = (confirmed = false) => {
    const needsConfirm =
      form.category === 'DYNAMIC' &&
      form.prize_type === 'GIFT_BALANCE' &&
      form.cost_value_quota > 0 &&
      form.cost_value_quota < form.face_value_quota
    if (needsConfirm && !confirmed) {
      setConfirmLowCost(true)
      return
    }
    saveMutation.mutate({ ...form, confirm_below_face_value: confirmed })
  }

  const selectedPlan = plans.find((pl) => pl.id === form.plan_id)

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
                    <th className='px-3 py-2 text-right'>{t('Weight')}</th>
                    <th className='px-3 py-2 text-left'>{t('Active')}</th>
                    <th className='px-3 py-2 text-right'>{t('Actions')}</th>
                  </tr>
                </thead>
                <tbody>
                  {prizes.map((p) => (
                    <tr key={p.id} className='border-b last:border-0'>
                      <td className='px-3 py-2 font-medium'>{p.name}</td>
                      <td className='px-3 py-2'>
                        <Badge
                          variant={
                            p.category === 'DYNAMIC' ? 'default' : 'secondary'
                          }
                        >
                          {p.category}
                        </Badge>
                      </td>
                      <td className='px-3 py-2 text-xs'>{p.prize_type}</td>
                      <td className='px-3 py-2 text-right'>
                        {p.prize_type === 'GIFT_BALANCE'
                          ? formatLotteryUSD(
                              p.face_value_quota,
                              quotaPerUnit,
                              locale
                            )
                          : '-'}
                      </td>
                      <td className='px-3 py-2 text-right'>
                        {formatLotteryUSD(
                          p.cost_value_quota,
                          quotaPerUnit,
                          locale
                        )}
                      </td>
                      <td className='px-3 py-2 text-right text-xs'>
                        {p.category === 'DYNAMIC'
                          ? `max ${p.max_quantity}`
                          : `min ${p.min_quantity} · ${(p.budget_ratio * 100).toFixed(0)}%`}
                      </td>
                      <td className='px-3 py-2 text-right'>{p.weight}</td>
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
                  ))}
                </tbody>
              </table>
            </div>
          </CardContent>
        </Card>
      )}

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className='max-w-lg'>
          <DialogHeader>
            <DialogTitle>
              {editingId !== null ? t('Edit Prize') : t('Create Prize')}
            </DialogTitle>
          </DialogHeader>
          <div className='space-y-4'>
            <div className='grid grid-cols-2 gap-3'>
              <div className='space-y-1'>
                <Label>{t('Category')}</Label>
                <Select
                  value={form.category}
                  onValueChange={(v) => {
                    if (!v) return
                    const cat = v as LotteryPrizeCategory
                    setForm({
                      ...form,
                      category: cat,
                      prize_type:
                        cat === 'FIXED' ? 'GIFT_BALANCE' : form.prize_type,
                    })
                  }}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value='DYNAMIC'>DYNAMIC</SelectItem>
                    <SelectItem value='FIXED'>FIXED</SelectItem>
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
                    setForm({ ...form, prize_type: v as LotteryPrizeType })
                  }}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value='GIFT_BALANCE'>GIFT_BALANCE</SelectItem>
                    <SelectItem value='SUBSCRIPTION'>SUBSCRIPTION</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className='grid grid-cols-2 gap-3'>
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
                  <SelectTrigger>
                    <SelectValue placeholder={t('Select a plan')} />
                  </SelectTrigger>
                  <SelectContent>
                    {plans.map((pl) => (
                      <SelectItem key={pl.id} value={String(pl.id)}>
                        {pl.title} (¥{pl.price_cny})
                      </SelectItem>
                    ))}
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

            <div className='grid grid-cols-2 gap-3'>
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
            ) : (
              <div className='grid grid-cols-2 gap-3'>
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
              </div>
            )}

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
