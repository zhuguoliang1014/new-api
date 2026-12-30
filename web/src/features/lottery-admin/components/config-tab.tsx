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
import { Eye, Plus, Save, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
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
  quotaToUSDInput,
  usdInputToQuota,
} from '@/features/lottery/lib/lottery-format'
import type { LotteryVisibility } from '@/features/lottery/types'
import { useStatus } from '@/hooks/use-status'
import { handleServerError } from '@/lib/handle-server-error'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { getAdminLotteryConfig, saveAdminLotteryConfig } from '../api'
import type { LotteryConfigView } from '../types'

export function ConfigTab() {
  const { t } = useTranslation()
  const configQuery = useQuery({
    queryKey: ['lottery-admin', 'config'],
    queryFn: getAdminLotteryConfig,
  })

  if (configQuery.isLoading) {
    return <LoadingState message={t('Loading configuration...')} />
  }
  if (configQuery.error || !configQuery.data?.config) {
    return (
      <ErrorState
        title={t('Failed to load configuration')}
        onRetry={() => void configQuery.refetch()}
      />
    )
  }

  return (
    <ConfigForm
      key={String(configQuery.data.config.updated_at ?? 'default')}
      initial={configQuery.data.config}
    />
  )
}

type EditableTier = LotteryConfigView['tiers'][number] & { _id: string }

let nextTierRowId = 1

function makeTierId(): string {
  const id = `tier-${nextTierRowId}`
  nextTierRowId += 1
  return id
}

function toEditableTiers(tiers: LotteryConfigView['tiers']): EditableTier[] {
  return tiers.map((tier) => ({ ...tier, _id: makeTierId() }))
}

function ConfigForm(props: { initial: LotteryConfigView }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const quotaPerUnit = status?.quota_per_unit as number | undefined
  const queryClient = useQueryClient()

  const [draft, setDraft] = useState<LotteryConfigView>(props.initial)
  const [tiers, setTiers] = useState<EditableTier[]>(() =>
    toEditableTiers(props.initial.tiers)
  )
  const [excludeText, setExcludeText] = useState(
    props.initial.exclude_user_ids.join(', ')
  )
  const [pendingVisibility, setPendingVisibility] =
    useState<LotteryVisibility | null>(null)

  const saveMutation = useMutation({
    mutationFn: (payload: LotteryConfigView) => saveAdminLotteryConfig(payload),
    onSuccess: (saved) => {
      setDraft(saved)
      setTiers(toEditableTiers(saved.tiers))
      setExcludeText(saved.exclude_user_ids.join(', '))
      toast.success(t('Lottery configuration saved'))
      void queryClient.invalidateQueries({ queryKey: ['lottery-admin'] })
      void queryClient.invalidateQueries({ queryKey: ['lottery'] })
      void queryClient.invalidateQueries({ queryKey: STATUS_QUERY_KEY })
    },
    onError: (err) => handleServerError(err, t('Failed to save configuration')),
  })

  const submitDraft = (overrideVisibility?: LotteryVisibility) => {
    const excludeIds = excludeText
      .split(/[\s,]+/)
      .map((s) => Number.parseInt(s.trim(), 10))
      .filter((n) => Number.isFinite(n) && n > 0)
    saveMutation.mutate({
      ...draft,
      tiers: tiers.map(({ name, min_cash_quota, daily_draws }) => ({
        name,
        min_cash_quota,
        daily_draws,
      })),
      visibility: overrideVisibility ?? draft.visibility,
      exclude_user_ids: excludeIds,
    })
  }

  let visibilityLabel = t('Admin Only (Default)')
  let visibilityVariant: 'default' | 'secondary' | 'destructive' = 'secondary'
  if (draft.visibility === 'all_users') {
    visibilityLabel = t('Open to All Users')
    visibilityVariant = 'default'
  } else if (draft.visibility === 'disabled') {
    visibilityLabel = t('Disabled / Offline')
    visibilityVariant = 'destructive'
  }

  return (
    <div className='space-y-6'>
      <Card className='border-primary/40'>
        <CardHeader>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div>
              <CardTitle className='flex items-center gap-2 text-base'>
                <Eye className='text-primary size-4' aria-hidden='true' />
                {t('Lottery Page Visibility')}
              </CardTitle>
              <CardDescription>
                {t(
                  'Control who can see and access the Daily Lottery tab. Defaults to Admin Only for safe rollout.'
                )}
              </CardDescription>
            </div>
            <Badge variant={visibilityVariant}>{visibilityLabel}</Badge>
          </div>
        </CardHeader>
        <CardContent className='flex flex-wrap items-center gap-3'>
          <Select
            value={draft.visibility}
            onValueChange={(val) => {
              if (!val) return
              const next = val as LotteryVisibility
              if (next !== draft.visibility) {
                setPendingVisibility(next)
              }
            }}
          >
            <SelectTrigger className='w-64'>
              <SelectValue>{visibilityLabel}</SelectValue>
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectItem value='admin_only'>
                {t('Admin Only (Default)')}
              </SelectItem>
              <SelectItem value='all_users'>
                {t('Open to All Users')}
              </SelectItem>
              <SelectItem value='disabled'>
                {t('Disabled / Offline')}
              </SelectItem>
            </SelectContent>
          </Select>
          <p className='text-muted-foreground text-xs'>
            {t(
              'Takes effect immediately across API endpoints and sidebar navigation.'
            )}
          </p>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className='text-base'>
            {t('Schedule & Pool Formula')}
          </CardTitle>
        </CardHeader>
        <CardContent className='grid items-end gap-4 sm:grid-cols-2 lg:grid-cols-3'>
          <div className='space-y-1'>
            <Label>{t('Open Hour (UTC+8)')}</Label>
            <Input
              type='number'
              min='0'
              max='23'
              value={draft.draw_start_hour}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  draw_start_hour: Number.parseInt(e.target.value, 10) || 0,
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Open Minute (UTC+8)')}</Label>
            <Input
              type='number'
              min='0'
              max='59'
              value={draft.draw_start_minute}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  draw_start_minute: Number.parseInt(e.target.value, 10) || 0,
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Pool Ratio (%)')}</Label>
            <Input
              type='number'
              step='0.1'
              min='0'
              max='100'
              value={Number((draft.pool_ratio * 100).toFixed(2))}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  pool_ratio: (Number.parseFloat(e.target.value) || 0) / 100,
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Minimum Daily Pool (USD)')}</Label>
            <Input
              type='number'
              min='0'
              value={quotaToUSDInput(draft.min_pool_quota, quotaPerUnit)}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  min_pool_quota: usdInputToQuota(e.target.value, quotaPerUnit),
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Maximum Daily Pool (USD)')}</Label>
            <Input
              type='number'
              min='0'
              value={quotaToUSDInput(draft.max_pool_quota, quotaPerUnit)}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  max_pool_quota: usdInputToQuota(e.target.value, quotaPerUnit),
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Dynamic Wins Limit / User / Day')}</Label>
            <Input
              type='number'
              min='0'
              max='100'
              value={draft.dynamic_win_limit_daily}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  dynamic_win_limit_daily:
                    Number.parseInt(e.target.value, 10) || 0,
                })
              }
            />
          </div>
          <div className='flex items-center gap-3 pt-4'>
            <Switch
              checked={draft.allow_subsidy}
              onCheckedChange={(checked) =>
                setDraft({ ...draft, allow_subsidy: checked })
              }
            />
            <Label>{t('Allow Floor Subsidy')}</Label>
          </div>
          <div className='space-y-1'>
            <Label>{t('Max Daily Subsidy (USD)')}</Label>
            <Input
              type='number'
              min='0'
              value={quotaToUSDInput(draft.max_subsidy_quota, quotaPerUnit)}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  max_subsidy_quota: usdInputToQuota(
                    e.target.value,
                    quotaPerUnit
                  ),
                })
              }
            />
          </div>
          <div className='space-y-1 sm:col-span-2 lg:col-span-3'>
            <Label>{t('Excluded User IDs (comma-separated)')}</Label>
            <Input
              placeholder='1, 2, 3'
              value={excludeText}
              onChange={(e) => setExcludeText(e.target.value)}
            />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className='text-base'>
            {t('Win Probability Settings')}
          </CardTitle>
          <CardDescription>
            {t(
              'Step 1 win rate = min(base + tier_index × step + drawn_today × draw_step, max).'
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className='grid items-end gap-4 sm:grid-cols-2 lg:grid-cols-4'>
          <div className='space-y-1'>
            <Label>{t('Base Win Rate (%)')}</Label>
            <Input
              type='number'
              step='1'
              min='0'
              max='100'
              value={Number((draft.base_win_rate * 100).toFixed(2))}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  base_win_rate: (Number.parseFloat(e.target.value) || 0) / 100,
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Tier Bonus Step (%)')}</Label>
            <Input
              type='number'
              step='1'
              min='0'
              max='100'
              value={Number((draft.tier_bonus_step * 100).toFixed(2))}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  tier_bonus_step:
                    (Number.parseFloat(e.target.value) || 0) / 100,
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Max Win Rate Cap (%)')}</Label>
            <Input
              type='number'
              step='1'
              min='0'
              max='100'
              value={Number((draft.max_win_rate * 100).toFixed(2))}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  max_win_rate: (Number.parseFloat(e.target.value) || 0) / 100,
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Per-Draw Bonus Step (%)')}</Label>
            <Input
              type='number'
              step='1'
              min='0'
              max='100'
              value={Number((draft.draw_count_bonus_step * 100).toFixed(2))}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  draw_count_bonus_step:
                    (Number.parseFloat(e.target.value) || 0) / 100,
                })
              }
            />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className='flex flex-row items-center justify-between gap-2'>
          <div>
            <CardTitle className='text-base'>
              {t('Cash-Equivalent Consumption Tiers')}
            </CardTitle>
            <CardDescription>
              {t(
                'Users reaching T1 or higher yesterday receive daily bucket draws today.'
              )}
            </CardDescription>
          </div>
          <Button
            variant='outline'
            size='sm'
            onClick={() => {
              setTiers([
                ...tiers,
                {
                  _id: makeTierId(),
                  name: `T${tiers.length + 1}`,
                  min_cash_quota: 0,
                  daily_draws: 1,
                },
              ])
            }}
          >
            <Plus className='mr-1 size-4' aria-hidden='true' />
            {t('Add Tier')}
          </Button>
        </CardHeader>
        <CardContent className='space-y-2'>
          {tiers.map((tier) => (
            <div
              key={tier._id}
              className='grid items-end gap-3 rounded-md border p-3 sm:grid-cols-4'
            >
              <div className='space-y-1'>
                <Label>{t('Tier Name')}</Label>
                <Input
                  value={tier.name}
                  onChange={(e) =>
                    setTiers(
                      tiers.map((item) =>
                        item._id === tier._id
                          ? { ...item, name: e.target.value }
                          : item
                      )
                    )
                  }
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('Min Cash-Equivalent (USD)')}</Label>
                <Input
                  type='number'
                  min='0'
                  value={quotaToUSDInput(tier.min_cash_quota, quotaPerUnit)}
                  onChange={(e) =>
                    setTiers(
                      tiers.map((item) =>
                        item._id === tier._id
                          ? {
                              ...item,
                              min_cash_quota: usdInputToQuota(
                                e.target.value,
                                quotaPerUnit
                              ),
                            }
                          : item
                      )
                    )
                  }
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('Daily Draws Granted')}</Label>
                <Input
                  type='number'
                  min='0'
                  max='100'
                  value={tier.daily_draws}
                  onChange={(e) =>
                    setTiers(
                      tiers.map((item) =>
                        item._id === tier._id
                          ? {
                              ...item,
                              daily_draws:
                                Number.parseInt(e.target.value, 10) || 0,
                            }
                          : item
                      )
                    )
                  }
                />
              </div>
              <div className='flex justify-end'>
                <Button
                  variant='ghost'
                  size='icon'
                  aria-label={t('Remove tier')}
                  disabled={tiers.length <= 1}
                  onClick={() =>
                    setTiers(tiers.filter((item) => item._id !== tier._id))
                  }
                >
                  <Trash2 className='size-4' aria-hidden='true' />
                </Button>
              </div>
            </div>
          ))}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className='text-base'>
            {t('Order Bonus Draw Rules')}
          </CardTitle>
        </CardHeader>
        <CardContent className='grid items-end gap-4 sm:grid-cols-2 lg:grid-cols-3'>
          <div className='flex items-center gap-3'>
            <Switch
              checked={draft.order_bonus_rules.topup_enabled}
              onCheckedChange={(checked) =>
                setDraft({
                  ...draft,
                  order_bonus_rules: {
                    ...draft.order_bonus_rules,
                    topup_enabled: checked,
                  },
                })
              }
            />
            <Label>{t('Grant on Paid Top-Up')}</Label>
          </div>
          <div className='space-y-1'>
            <Label>{t('Top-Up Min CNY')}</Label>
            <Input
              type='number'
              min='0'
              value={draft.order_bonus_rules.topup_min_cny}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  order_bonus_rules: {
                    ...draft.order_bonus_rules,
                    topup_min_cny: Number.parseFloat(e.target.value) || 0,
                  },
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Top-Up Bonus Draws')}</Label>
            <Input
              type='number'
              min='0'
              value={draft.order_bonus_rules.topup_draws}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  order_bonus_rules: {
                    ...draft.order_bonus_rules,
                    topup_draws: Number.parseInt(e.target.value, 10) || 0,
                  },
                })
              }
            />
          </div>
          <div className='flex items-center gap-3'>
            <Switch
              checked={draft.order_bonus_rules.subscription_enabled}
              onCheckedChange={(checked) =>
                setDraft({
                  ...draft,
                  order_bonus_rules: {
                    ...draft.order_bonus_rules,
                    subscription_enabled: checked,
                  },
                })
              }
            />
            <Label>{t('Grant on Paid Subscription')}</Label>
          </div>
          <div className='space-y-1'>
            <Label>{t('Subscription Min CNY')}</Label>
            <Input
              type='number'
              min='0'
              value={draft.order_bonus_rules.subscription_min_cny}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  order_bonus_rules: {
                    ...draft.order_bonus_rules,
                    subscription_min_cny:
                      Number.parseFloat(e.target.value) || 0,
                  },
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Subscription Bonus Draws')}</Label>
            <Input
              type='number'
              min='0'
              value={draft.order_bonus_rules.subscription_draws}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  order_bonus_rules: {
                    ...draft.order_bonus_rules,
                    subscription_draws:
                      Number.parseInt(e.target.value, 10) || 0,
                  },
                })
              }
            />
          </div>
          <div className='space-y-1'>
            <Label>{t('Bonus Expiry Days (0 = Never)')}</Label>
            <Input
              type='number'
              min='0'
              max='3650'
              value={draft.order_bonus_rules.bonus_expire_days}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  order_bonus_rules: {
                    ...draft.order_bonus_rules,
                    bonus_expire_days: Number.parseInt(e.target.value, 10) || 0,
                  },
                })
              }
            />
          </div>
        </CardContent>
      </Card>

      <div className='flex justify-end'>
        <Button
          size='lg'
          disabled={saveMutation.isPending}
          onClick={() => submitDraft()}
        >
          <Save className='mr-2 size-4' aria-hidden='true' />
          {t('Save Configuration')}
        </Button>
      </div>

      <ConfirmDialog
        open={pendingVisibility !== null}
        onOpenChange={(open) => {
          if (!open) setPendingVisibility(null)
        }}
        title={t('Change Lottery Visibility?')}
        desc={t(
          'This immediately updates who can access the Daily Lottery tab and API endpoints.'
        )}
        confirmText={t('Confirm Change')}
        isLoading={saveMutation.isPending}
        handleConfirm={() => {
          if (pendingVisibility) {
            submitDraft(pendingVisibility)
            setPendingVisibility(null)
          }
        }}
      />
    </div>
  )
}
