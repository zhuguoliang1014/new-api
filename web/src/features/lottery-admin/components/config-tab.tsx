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
  Plus,
  Save,
  Trash2,
  Wallet,
  ChartNoAxesColumn,
  Clock,
  Ticket,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  formatLotteryPercent,
  formatLotteryUSD,
  formatOpenTimeLabel,
} from '@/features/lottery/lib/lottery-format'
import {
  previewDrawRate,
  previewDailyWinRate,
  previewTierFloor,
} from '@/features/lottery/lib/lottery-odds'
import type { LotteryVisibility } from '@/features/lottery/types'
import { useStatus } from '@/hooks/use-status'
import { toIntlLocale } from '@/i18n/languages'
import { handleServerError } from '@/lib/handle-server-error'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { getAdminLotteryConfig, saveAdminLotteryConfig } from '../api'
import type { LotteryConfigView } from '../types'
import { NumberField } from './number-field'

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
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { status } = useStatus()
  const quotaPerUnit = status?.quota_per_unit as number | undefined
  const queryClient = useQueryClient()

  const [draft, setDraft] = useState<LotteryConfigView>(props.initial)
  const [tiers, setTiers] = useState<EditableTier[]>(() =>
    toEditableTiers(props.initial.tiers)
  )
  const [excludeText, setExcludeText] = useState(
    (props.initial.exclude_user_ids ?? []).join(', ')
  )
  const [pendingVisibility, setPendingVisibility] =
    useState<LotteryVisibility | null>(null)

  const saveMutation = useMutation({
    mutationFn: (payload: LotteryConfigView) => saveAdminLotteryConfig(payload),
    onSuccess: (saved) => {
      setDraft(saved)
      setTiers(toEditableTiers(saved.tiers))
      setExcludeText((saved.exclude_user_ids ?? []).join(', '))
      toast.success(t('Lottery configuration saved'))
      void queryClient.invalidateQueries({ queryKey: ['lottery-admin'] })
      void queryClient.invalidateQueries({ queryKey: ['lottery'] })
      void queryClient.invalidateQueries({ queryKey: STATUS_QUERY_KEY })
    },
    onError: (err) => handleServerError(err, t('Failed to save configuration')),
  })

  const [formVersion, setFormVersion] = useState(0)
  const unit = quotaPerUnit || 500000
  const percent = (value: number) => formatLotteryPercent(value, locale)
  const sorted = [...tiers].sort((a, b) => a.min_cash_quota - b.min_cash_quota)
  const bonus = draft.order_bonus_rules
  const editBonus = (fields: Partial<typeof bonus>) =>
    setDraft({ ...draft, order_bonus_rules: { ...bonus, ...fields } })
  const editTier = (row: EditableTier, fields: Partial<EditableTier>) =>
    setTiers(
      tiers.map((item) =>
        item._id === row._id ? { ...item, ...fields } : item
      )
    )
  const excludeIds = excludeText
    .split(/[\s,，]+/)
    .filter(Boolean)
    .map(Number)
  const payload: LotteryConfigView = {
    ...draft,
    tiers: tiers.map(({ name, min_cash_quota, daily_draws }) => ({
      name,
      min_cash_quota,
      daily_draws,
    })),
    exclude_user_ids: excludeIds,
  }
  const dirty =
    JSON.stringify(payload) !==
    JSON.stringify({
      ...props.initial,
      exclude_user_ids: props.initial.exclude_user_ids ?? [],
    })
  let error = ''
  if (draft.base_win_rate > draft.max_win_rate) {
    error = t('The cap cannot be lower than the base win rate.')
  } else if (draft.min_pool_quota > draft.max_pool_quota) {
    error = t('Pool minimum and maximum bounds are invalid')
  } else if (draft.draw_start_hour === 0 && draft.draw_start_minute < 5) {
    error = t('Draw opening time must be at or after 00:05 UTC+8')
  } else if (excludeIds.some((id) => !Number.isSafeInteger(id) || id < 1)) {
    error = t('Invalid user ID')
  } else if (tiers.some((row) => !row.name.trim())) {
    error = t('Invalid consumption tier configuration')
  }
  const visibilityOptions = [
    { value: 'admin_only', label: t('Admin Only (Default)') },
    { value: 'all_users', label: t('Open to All Users') },
    { value: 'disabled', label: t('Disabled / Offline') },
  ] as const
  const sections = [
    {
      key: 'odds',
      icon: ChartNoAxesColumn,
      label: t('Win Probability Settings'),
    },
    { key: 'budget', icon: Wallet, label: t('Budget') },
    { key: 'bonus', icon: Ticket, label: t('Order Bonus Draw Rules') },
    { key: 'access', icon: Clock, label: t('Schedule & visibility') },
  ]
  const rateField = (
    key:
      | 'base_win_rate'
      | 'tier_bonus_step'
      | 'max_win_rate'
      | 'min_win_rate_ratio'
      | 'draw_count_bonus_step'
      | 'fixed_win_decay_step'
      | 'dynamic_win_decay_step'
      | 'pool_ratio',
    label: string
  ) => (
    <NumberField
      label={label}
      value={Number((draft[key] * 100).toFixed(8))}
      onChange={(value) => setDraft({ ...draft, [key]: value / 100 })}
      max={100}
      decimal
    />
  )
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (error || !dirty || saveMutation.isPending) return
        if (draft.visibility !== props.initial.visibility) {
          setPendingVisibility(draft.visibility)
        } else saveMutation.mutate(payload)
      }}
    >
      <fieldset
        key={formVersion}
        disabled={saveMutation.isPending}
        className='min-w-0'
      >
        <Tabs defaultValue='odds' className='gap-4'>
          <div className='bg-background sticky top-0 z-10 flex flex-wrap items-center justify-between gap-3 py-1'>
            <TabsList className='h-auto! max-w-full flex-wrap'>
              {sections.map(({ key, icon: Icon, label }) => (
                <TabsTrigger className='h-9 px-3' key={key} value={key}>
                  <Icon aria-hidden='true' />
                  {label}
                </TabsTrigger>
              ))}
            </TabsList>
            <div className='flex flex-wrap items-center gap-3'>
              {dirty && (
                <>
                  <span className='text-xs font-medium text-amber-700 dark:text-amber-400'>
                    {t('Unsaved changes')}
                  </span>
                  <Button
                    type='button'
                    variant='ghost'
                    onClick={() => {
                      setDraft(props.initial)
                      setTiers(toEditableTiers(props.initial.tiers))
                      setExcludeText(
                        (props.initial.exclude_user_ids ?? []).join(', ')
                      )
                      setFormVersion((version) => version + 1)
                    }}
                  >
                    {t('Discard changes')}
                  </Button>
                </>
              )}
              <Button
                type='submit'
                disabled={!dirty || !!error || saveMutation.isPending}
              >
                <Save aria-hidden='true' />
                {t('Save Configuration')}
              </Button>
            </div>
          </div>
          {error && (
            <p
              role='alert'
              className='text-destructive bg-destructive/5 rounded-lg p-3 text-sm'
            >
              {error}
            </p>
          )}
          <TabsContent value='odds' className='space-y-4'>
            <div className='grid gap-4 lg:grid-cols-[1fr_1.1fr]'>
              <Card>
                <CardHeader>
                  <CardTitle>{t('Win Probability Settings')}</CardTitle>
                  <CardDescription>
                    {t(
                      'Enter 10 for 10%. Each bonus adds percentage points, up to the cap.'
                    )}
                  </CardDescription>
                </CardHeader>
                <CardContent className='grid grid-cols-2 items-end gap-4'>
                  {rateField('base_win_rate', t('Base Win Rate (%)'))}
                  {rateField('max_win_rate', t('Max Win Rate Cap (%)'))}
                  {rateField('tier_bonus_step', t('Tier Bonus Step (%)'))}
                  {rateField(
                    'draw_count_bonus_step',
                    t('Miss Streak Bonus Step (%)')
                  )}
                  {rateField('fixed_win_decay_step', t('Fixed Win Decay (%)'))}
                  {rateField(
                    'dynamic_win_decay_step',
                    t('Dynamic Win Decay (%)')
                  )}
                  {rateField(
                    'min_win_rate_ratio',
                    t('Min Win Rate Floor (% of Tier)')
                  )}
                  <NumberField
                    label={t('Daily Win Limit / User (0 = Unlimited)')}
                    max={100}
                    value={draft.daily_win_limit}
                    onChange={(value) =>
                      setDraft({ ...draft, daily_win_limit: value })
                    }
                  />
                  <div className='col-span-2 space-y-2 border-t pt-4'>
                    <Label>
                      <Switch
                        checked={Boolean(draft.miss_bonus_from_floor)}
                        onCheckedChange={(value) =>
                          setDraft({ ...draft, miss_bonus_from_floor: value })
                        }
                      />
                      {t('Miss Bonus Starts From Floor')}
                    </Label>
                    <p className='text-muted-foreground text-xs'>
                      {t(
                        'When on, win decay floors at the tier minimum first so each consecutive miss increases odds immediately. When off, misses offset accumulated decay first.'
                      )}
                    </p>
                  </div>
                </CardContent>
              </Card>
              <OddsPreview
                draft={draft}
                sorted={sorted}
                unit={unit}
                locale={locale}
              />
            </div>
            <Card>
              <CardHeader className='flex flex-wrap items-center justify-between gap-3'>
                <div className='space-y-1'>
                  <CardTitle>
                    {t('Cash-Equivalent Consumption Tiers')}
                  </CardTitle>
                  <CardDescription>
                    {t(
                      'Yesterday’s eligible spend sets today’s tier. Only the highest qualifying tier applies.'
                    )}
                  </CardDescription>
                </div>
                <Button
                  type='button'
                  variant='outline'
                  onClick={() =>
                    setTiers([
                      ...tiers,
                      {
                        _id: makeTierId(),
                        name: `T${tiers.length + 1}`,
                        min_cash_quota:
                          (sorted.at(-1)?.min_cash_quota ?? 0) + unit,
                        daily_draws: 1,
                      },
                    ])
                  }
                >
                  <Plus aria-hidden='true' />
                  {t('Add Tier')}
                </Button>
              </CardHeader>
              <CardContent className='divide-y'>
                {tiers.map((row) => (
                  <div
                    key={row._id}
                    className='grid grid-cols-2 items-end gap-3 py-3 first:pt-0 last:pb-0 md:grid-cols-[1fr_1.3fr_1fr_auto]'
                  >
                    <div className='space-y-2'>
                      <Label htmlFor={row._id}>{t('Tier Name')}</Label>
                      <Input
                        id={row._id}
                        required
                        value={row.name}
                        onChange={(e) =>
                          editTier(row, { name: e.target.value })
                        }
                      />
                    </div>
                    <NumberField
                      label={t('Min Cash-Equivalent (USD)')}
                      decimal
                      value={row.min_cash_quota / unit}
                      onChange={(value) =>
                        editTier(row, {
                          min_cash_quota: Math.round(value * unit),
                        })
                      }
                    />
                    <NumberField
                      label={t('Daily Draws Granted')}
                      value={row.daily_draws}
                      max={100}
                      onChange={(value) =>
                        editTier(row, { daily_draws: value })
                      }
                    />
                    <div className='flex flex-wrap items-center justify-end gap-1'>
                      <span className='text-muted-foreground min-w-24 text-right text-xs tabular-nums'>
                        {t('Draw #{{n}}', { n: 1 })} ·{' '}
                        {percent(
                          previewDrawRate(draft, sorted.indexOf(row), 1)
                        )}
                      </span>
                      <Button
                        type='button'
                        variant='ghost'
                        size='icon'
                        aria-label={t('Remove tier')}
                        disabled={tiers.length <= 1}
                        onClick={() =>
                          setTiers(tiers.filter((item) => item._id !== row._id))
                        }
                      >
                        <Trash2 aria-hidden='true' />
                      </Button>
                    </div>
                  </div>
                ))}
              </CardContent>
            </Card>
          </TabsContent>
          <TabsContent
            value='budget'
            className='grid gap-4 lg:grid-cols-[1.5fr_1fr]'
          >
            <Card>
              <CardHeader>
                <CardTitle>{t('Budget')}</CardTitle>
                <CardDescription>
                  {t(
                    'Set aside part of yesterday’s net spend. The minimum and maximum apply before carryover and subsidies.'
                  )}
                </CardDescription>
              </CardHeader>
              <CardContent className='grid gap-5 sm:grid-cols-2'>
                {rateField('pool_ratio', t('Pool Ratio (%)'))}
                <NumberField
                  label={t('Dynamic Wins Limit / User / Day')}
                  max={100}
                  value={draft.dynamic_win_limit_daily}
                  onChange={(value) =>
                    setDraft({ ...draft, dynamic_win_limit_daily: value })
                  }
                />
                <NumberField
                  label={t('Minimum Daily Pool (USD)')}
                  decimal
                  value={draft.min_pool_quota / unit}
                  onChange={(value) =>
                    setDraft({
                      ...draft,
                      min_pool_quota: Math.round(value * unit),
                    })
                  }
                />
                <NumberField
                  label={t('Maximum Daily Pool (USD)')}
                  decimal
                  value={draft.max_pool_quota / unit}
                  onChange={(value) =>
                    setDraft({
                      ...draft,
                      max_pool_quota: Math.round(value * unit),
                    })
                  }
                />
                <div className='space-y-2'>
                  <Label>
                    <Switch
                      checked={draft.allow_subsidy}
                      onCheckedChange={(value) =>
                        setDraft({ ...draft, allow_subsidy: value })
                      }
                    />
                    {t('Allow Floor Subsidy')}
                  </Label>
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Only cover a fixed prize shortfall if it fits within this extra budget.'
                    )}
                  </p>
                </div>
                {draft.allow_subsidy && (
                  <NumberField
                    label={t('Max Daily Subsidy (USD)')}
                    decimal
                    value={draft.max_subsidy_quota / unit}
                    onChange={(value) =>
                      setDraft({
                        ...draft,
                        max_subsidy_quota: Math.round(value * unit),
                      })
                    }
                  />
                )}
                <div className='space-y-2 sm:col-span-2'>
                  <Label htmlFor='excluded-lottery-users'>
                    {t('Excluded User IDs (comma-separated)')}
                  </Label>
                  <Input
                    id='excluded-lottery-users'
                    value={excludeText}
                    onChange={(e) => setExcludeText(e.target.value)}
                  />
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Exclude their spending from the pool calculation only.'
                    )}
                  </p>
                </div>
              </CardContent>
            </Card>
            <BudgetPreview draft={draft} unit={unit} locale={locale} />
          </TabsContent>
          <TabsContent value='bonus'>
            <Card>
              <CardHeader>
                <CardTitle>{t('Order Bonus Draw Rules')}</CardTitle>
                <CardDescription>
                  {t('Paid orders use CNY. A plan’s own bonus takes priority.')}
                </CardDescription>
              </CardHeader>
              <CardContent className='space-y-5'>
                <div className='grid items-center gap-4 sm:grid-cols-3'>
                  <Label>
                    <Switch
                      checked={bonus.topup_enabled}
                      onCheckedChange={(value) =>
                        editBonus({ topup_enabled: value })
                      }
                    />
                    {t('Grant on Paid Top-Up')}
                  </Label>
                  {bonus.topup_enabled && (
                    <>
                      <NumberField
                        label={t('Top-Up Min CNY')}
                        decimal
                        value={bonus.topup_min_cny}
                        onChange={(value) =>
                          editBonus({ topup_min_cny: value })
                        }
                      />
                      <NumberField
                        label={t('Top-Up Bonus Draws')}
                        value={bonus.topup_draws}
                        max={100}
                        onChange={(value) => editBonus({ topup_draws: value })}
                      />
                    </>
                  )}
                </div>
                <div className='grid items-center gap-4 border-y py-5 sm:grid-cols-3'>
                  <Label>
                    <Switch
                      checked={bonus.subscription_enabled}
                      onCheckedChange={(value) =>
                        editBonus({ subscription_enabled: value })
                      }
                    />
                    {t('Grant on Paid Subscription')}
                  </Label>
                  {bonus.subscription_enabled && (
                    <>
                      <NumberField
                        label={t('Subscription Min CNY')}
                        decimal
                        value={bonus.subscription_min_cny}
                        onChange={(value) =>
                          editBonus({ subscription_min_cny: value })
                        }
                      />
                      <NumberField
                        label={t('Subscription Bonus Draws')}
                        value={bonus.subscription_draws}
                        max={100}
                        onChange={(value) =>
                          editBonus({ subscription_draws: value })
                        }
                      />
                    </>
                  )}
                </div>
                <div className='max-w-sm'>
                  <NumberField
                    label={t('Bonus Expiry Days (0 = Never)')}
                    value={bonus.bonus_expire_days}
                    max={3650}
                    onChange={(value) =>
                      editBonus({ bonus_expire_days: value })
                    }
                  />
                </div>
              </CardContent>
            </Card>
          </TabsContent>
          <TabsContent value='access'>
            <Card>
              <CardHeader>
                <CardTitle>{t('Schedule & visibility')}</CardTitle>
                <CardDescription>
                  {t(
                    'Takes effect immediately across API endpoints and sidebar navigation.'
                  )}
                </CardDescription>
              </CardHeader>
              <CardContent className='grid gap-5 sm:grid-cols-2'>
                <div className='space-y-2'>
                  <Label htmlFor='lottery-visibility'>
                    {t('Lottery Page Visibility')}
                  </Label>
                  <Select
                    value={draft.visibility}
                    onValueChange={(value) => {
                      if (value) {
                        setDraft({
                          ...draft,
                          visibility: value as LotteryVisibility,
                        })
                      }
                    }}
                  >
                    <SelectTrigger className='w-full' id='lottery-visibility'>
                      <SelectValue>
                        {
                          visibilityOptions.find(
                            (option) => option.value === draft.visibility
                          )?.label
                        }
                      </SelectValue>
                    </SelectTrigger>
                    <SelectContent alignItemWithTrigger={false}>
                      {visibilityOptions.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className='space-y-2'>
                  <Label htmlFor='lottery-time'>
                    {t('Opening time (UTC+8)')}
                  </Label>
                  <Input
                    id='lottery-time'
                    type='time'
                    min='00:05'
                    required
                    value={formatOpenTimeLabel(
                      draft.draw_start_hour,
                      draft.draw_start_minute
                    )}
                    onChange={(e) => {
                      if (!e.target.value) return
                      const [hour, minute] = e.target.value
                        .split(':')
                        .map(Number)
                      setDraft({
                        ...draft,
                        draw_start_hour: hour,
                        draw_start_minute: minute,
                      })
                    }}
                  />
                </div>
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>
      </fieldset>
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
            saveMutation.mutate(payload)
            setPendingVisibility(null)
          }
        }}
      />
    </form>
  )
}

interface PreviewProps {
  draft: LotteryConfigView
  unit: number
  locale: string | undefined
}
type OddsPreviewMode =
  | 'daily'
  | 1
  | 2
  | 3
  | 5
  | 10
  | 'after_1_fixed'
  | 'after_2_fixed'
  | 'after_1_dynamic'
  | 'after_1_dynamic_2_miss'

function OddsPreview(props: PreviewProps & { sorted: EditableTier[] }) {
  const { t } = useTranslation()
  const { draft, unit, locale, sorted } = props
  const [mode, setMode] = useState<OddsPreviewMode>(1)
  const percent = (value: number) => formatLotteryPercent(value, locale)
  const usd = (quota: number) => formatLotteryUSD(quota, unit, locale)
  const isPostWin =
    mode === 'after_1_fixed' ||
    mode === 'after_2_fixed' ||
    mode === 'after_1_dynamic' ||
    mode === 'after_1_dynamic_2_miss'
  const showFloor =
    draft.fixed_win_decay_step > 0 || draft.dynamic_win_decay_step > 0
  let description = t('These odds apply when an eligible prize is in stock.')
  if (mode === 'daily') {
    description = t(
      'Chance of at least one win with daily draws only, assuming eligible prizes stay in stock.'
    )
  } else if (isPostWin) {
    description = t(
      'After a win, the miss streak resets and win decay applies down to the tier floor.'
    )
  }
  const winButtons: { value: OddsPreviewMode; label: string }[] = [
    { value: 'after_1_fixed', label: t('After 1 fixed win') },
    { value: 'after_2_fixed', label: t('After 2 fixed wins') },
    { value: 'after_1_dynamic', label: t('After 1 dynamic win') },
    { value: 'after_1_dynamic_2_miss', label: t('After 1 dynamic + 2 misses') },
  ]
  return (
    <Card className='border-teal-500/25 bg-linear-to-br from-teal-500/7 to-transparent'>
      <CardHeader>
        <CardTitle>{t('Win rate preview')}</CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent className='space-y-4'>
        <div className='flex flex-wrap gap-1.5'>
          <Button
            size='sm'
            variant={mode === 'daily' ? 'default' : 'outline'}
            type='button'
            aria-pressed={mode === 'daily'}
            onClick={() => setMode('daily')}
          >
            {t('At least one win')}
          </Button>
          {([1, 2, 3, 5, 10] as const).map((n) => (
            <Button
              size='sm'
              variant={n === mode ? 'default' : 'outline'}
              type='button'
              key={n}
              aria-pressed={n === mode}
              onClick={() => setMode(n)}
            >
              {t('Draw #{{n}}', { n })}
            </Button>
          ))}
        </div>
        <div className='flex flex-wrap gap-1.5'>
          {winButtons.map((btn) => (
            <Button
              size='sm'
              variant={mode === btn.value ? 'default' : 'outline'}
              type='button'
              key={btn.value}
              aria-pressed={mode === btn.value}
              onClick={() => setMode(btn.value)}
            >
              {btn.label}
            </Button>
          ))}
        </div>
        <div className='space-y-3' aria-live='polite'>
          {sorted.map((row, index) => {
            let rate = 0
            if (mode === 'daily') {
              rate = previewDailyWinRate(draft, index, row.daily_draws)
            } else if (mode === 'after_1_fixed') {
              rate = previewDrawRate(draft, index, 1, { fixedWins: 1 })
            } else if (mode === 'after_2_fixed') {
              rate = previewDrawRate(draft, index, 1, { fixedWins: 2 })
            } else if (mode === 'after_1_dynamic') {
              rate = previewDrawRate(draft, index, 1, { dynamicWins: 1 })
            } else if (mode === 'after_1_dynamic_2_miss') {
              rate = previewDrawRate(draft, index, 3, { dynamicWins: 1 })
            } else {
              rate = previewDrawRate(draft, index, mode)
            }
            return (
              <div
                className='grid grid-cols-[minmax(5.5rem,1fr)_1.7fr_auto] items-center gap-3'
                key={row._id}
              >
                <span className='min-w-0'>
                  <strong className='block truncate font-medium'>
                    {row.name}
                  </strong>
                  <span className='text-muted-foreground block text-xs tabular-nums'>
                    {usd(row.min_cash_quota)} ·{' '}
                    {t('{{count}} draws', { count: row.daily_draws })}
                    {showFloor
                      ? ` · ${t('Floor {{rate}}', { rate: percent(previewTierFloor(draft, index)) })}`
                      : ''}
                  </span>
                </span>
                <div className='h-2.5 overflow-hidden rounded-full bg-teal-500/10'>
                  <div
                    className='h-full rounded-full bg-linear-to-r from-teal-500 to-emerald-400 motion-safe:transition-all'
                    style={{ width: `${rate * 100}%` }}
                  />
                </div>
                <strong className='min-w-14 text-right tabular-nums'>
                  {mode === 'daily' && row.daily_draws === 0
                    ? '—'
                    : percent(rate)}
                </strong>
              </div>
            )
          })}
        </div>
      </CardContent>
    </Card>
  )
}

function BudgetPreview(props: PreviewProps) {
  const { t } = useTranslation()
  const { draft, unit, locale } = props
  const [exampleCash, setExampleCash] = useState(1000)
  const percent = (value: number) => formatLotteryPercent(value, locale)
  const usd = (quota: number) => formatLotteryUSD(quota, unit, locale)
  const rawCents = exampleCash * draft.pool_ratio * 100
  const exampleQuota = Math.floor(
    (Math.floor(rawCents + Number.EPSILON * rawCents) * unit) / 100
  )
  const clamped = Math.min(
    Math.max(exampleQuota, draft.min_pool_quota),
    draft.max_pool_quota || Infinity
  )
  return (
    <Card className='h-fit border-teal-500/25 bg-teal-500/5'>
      <CardHeader>
        <CardTitle>{t('Budget preview')}</CardTitle>
      </CardHeader>
      <CardContent className='space-y-4'>
        <NumberField
          label={t('Yesterday Net Cash (USD)')}
          decimal
          value={exampleCash}
          onChange={setExampleCash}
        />
        <p className='text-muted-foreground text-sm tabular-nums'>
          {usd(exampleCash * unit)} × {percent(draft.pool_ratio)} ={' '}
          {usd(exampleQuota)}
        </p>
        <div className='space-y-1 border-t pt-4'>
          <p>{t('Budget after limits')}</p>
          <strong className='text-3xl tabular-nums'>{usd(clamped)}</strong>
        </div>
        <p className='text-muted-foreground text-xs'>
          {t('Max Daily Subsidy (USD)')} ·{' '}
          {usd(draft.allow_subsidy ? draft.max_subsidy_quota : 0)}
        </p>
      </CardContent>
    </Card>
  )
}
