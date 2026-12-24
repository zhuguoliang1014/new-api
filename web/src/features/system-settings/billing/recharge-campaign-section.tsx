import { zodResolver } from '@hookform/resolvers/zod'
import { useFieldArray, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { DateTimePicker } from '@/components/datetime-picker'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

import { FormDirtyIndicator } from '../components/form-dirty-indicator'
import { FormNavigationGuard } from '../components/form-navigation-guard'
import {
  SettingsControlGroup,
  SettingsForm,
  SettingsFormGrid,
  SettingsSwitchField,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import {
  parseCampaign,
  rechargeCampaignSchema,
  type RechargeCampaign,
} from './lib/recharge-campaign'

export function RechargeCampaignSection(props: { value: string }) {
  const { t } = useTranslation()
  const initial = parseCampaign(props.value)
  const invalid = t(
    'Invalid recharge campaign. Check the dates, payment methods and bonus tiers.'
  )
  if (!initial) {
    return (
      <Alert variant='destructive'>
        <AlertDescription>{invalid}</AlertDescription>
      </Alert>
    )
  }
  return <CampaignForm key={props.value} initial={initial} invalid={invalid} />
}

function CampaignForm(props: { initial: RechargeCampaign; invalid: string }) {
  const { t } = useTranslation()
  const update = useUpdateOption()
  const switches = [
    { name: 'enabled', label: t('Enable campaign') },
    { name: 'fiat', label: t('CNY top-ups') },
    { name: 'usdt', label: t('USDT') },
  ] as const
  const form = useForm<RechargeCampaign>({
    defaultValues: props.initial,
    resolver: zodResolver(rechargeCampaignSchema),
  })
  const { fields, append, remove, replace } = useFieldArray({
    control: form.control,
    name: 'tiers',
  })
  const { isDirty, isSubmitting, errors } = form.formState
  const save = form.handleSubmit(async (values) => {
    try {
      await update.mutateAsync({
        key: 'RechargeCampaign',
        value: JSON.stringify(values),
      })
      form.reset(values)
    } catch {
      // useUpdateOption reports the server error. Keep the unsaved draft.
    }
  })
  return (
    <SettingsSection title={t('Recharge bonus campaign')}>
      <FormDirtyIndicator isDirty={isDirty} />
      <FormNavigationGuard when={isDirty} />
      <Form {...form}>
        <SettingsForm onSubmit={save} noValidate>
          <SettingsPageFormActions
            onSave={save}
            onReset={() => form.reset()}
            isSaving={isSubmitting}
            isSaveDisabled={!isDirty}
            isResetDisabled={!isDirty}
          />
          <SettingsControlGroup>
            {switches.map(({ name, label }) => (
              <FormField
                key={name}
                name={name}
                control={form.control}
                render={({ field }) => (
                  <SettingsSwitchField
                    controlId={`recharge-${name}`}
                    label={label}
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                )}
              />
            ))}
          </SettingsControlGroup>
          <SettingsFormGrid>
            {(['starts_at', 'ends_at'] as const).map((name) => (
              <FormField
                key={name}
                name={name}
                control={form.control}
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>
                      {name === 'starts_at' ? t('Start Time') : t('End Time')}
                    </FormLabel>
                    <FormControl>
                      <DateTimePicker
                        placeholder={t('Unlimited')}
                        value={
                          field.value ? new Date(field.value * 1000) : undefined
                        }
                        onChange={(date) =>
                          field.onChange(
                            date ? Math.floor(date.getTime() / 1000) : 0
                          )
                        }
                      />
                    </FormControl>
                  </FormItem>
                )}
              />
            ))}
          </SettingsFormGrid>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Use local time. The end time is exclusive. Leave a date blank for no limit.'
            )}
          </p>
          <FormField
            control={form.control}
            name='subscription_freeze_cards'
            render={({ field }) => (
              <FormItem>
                <FormLabel>
                  {t('Subscription')} · {t('Bonus freeze cards')}
                </FormLabel>
                <FormControl>
                  <Input
                    {...field}
                    className='max-w-48'
                    type='number'
                    min={0}
                    max={1000000}
                    step={1}
                    value={Number.isFinite(field.value) ? field.value : ''}
                    onChange={(e) => field.onChange(e.target.valueAsNumber)}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Granted after each successful purchase. Cards can freeze any active subscription; 0 means no bonus cards.'
                  )}
                </FormDescription>
              </FormItem>
            )}
          />
          <SettingsControlGroup>
            <p className='text-muted-foreground text-sm'>
              {t(
                'The highest eligible CNY tier applies to the whole top-up. It replaces preset discounts and the regular USDT bonus for selected methods.'
              )}
            </p>
            {fields.map((row, index) => (
              <div
                key={row.id}
                className='grid grid-cols-2 items-end gap-3 sm:grid-cols-[1fr_1fr_auto]'
              >
                {(['min_amount', 'bonus_percent'] as const).map((name) => (
                  <FormField
                    key={name}
                    control={form.control}
                    name={`tiers.${index}.${name}`}
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>
                          {name === 'min_amount'
                            ? t('Minimum payment (CNY)')
                            : t('Bonus (%)')}
                        </FormLabel>
                        <FormControl>
                          <Input
                            {...field}
                            type='number'
                            min={0}
                            max={name === 'bonus_percent' ? 100 : 1e10}
                            step='0.01'
                            value={
                              Number.isFinite(field.value) ? field.value : ''
                            }
                            onChange={(e) =>
                              field.onChange(e.target.valueAsNumber)
                            }
                          />
                        </FormControl>
                      </FormItem>
                    )}
                  />
                ))}
                <Button
                  variant='outline'
                  type='button'
                  onClick={() => remove(index)}
                >
                  {t('Remove tier')}
                </Button>
              </div>
            ))}
            <div className='flex flex-wrap gap-2'>
              <Button
                variant='outline'
                type='button'
                disabled={fields.length >= 20}
                onClick={() => append({ min_amount: 0, bonus_percent: 0 })}
              >
                {t('Add tier')}
              </Button>
              {fields.length === 0 && (
                <Button
                  type='button'
                  variant='secondary'
                  onClick={() =>
                    replace([
                      { min_amount: 0, bonus_percent: 5 },
                      { min_amount: 100.01, bonus_percent: 10 },
                      { min_amount: 2000, bonus_percent: 15 },
                    ])
                  }
                >
                  {t('Use 5% / 10% / 15% example')}
                </Button>
              )}
            </div>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Enter increasing thresholds and bonuses from 0 to 100%, with up to two decimal places.'
              )}
            </p>
          </SettingsControlGroup>
          {Object.keys(errors).length > 0 && (
            <Alert variant='destructive'>
              <AlertDescription>{props.invalid}</AlertDescription>
            </Alert>
          )}
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
