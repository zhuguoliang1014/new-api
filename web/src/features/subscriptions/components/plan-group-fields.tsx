import { Plus } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import {
  FormControl,
  FormField,
  FormItem,
  FormMessage,
} from '@/components/ui/form'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import {
  changeSubscriptionGroups,
  type GroupBillingRules,
} from '../lib/group-billing'
import { PlanGroupRuleRow } from './plan-group-rule-row'

type GroupFormValues = {
  allowed_groups: string[]
  group_billing_rules?: GroupBillingRules
  billing_ratio?: number | null
  price_cny?: number
  quota_reset_period?: string
}

const EMPTY_GROUPS: string[] = []

export function PlanGroupFields(props: {
  groupOptions: string[]
  quotaUSD?: number
}) {
  const { t, i18n } = useTranslation()
  const form = useFormContext<GroupFormValues>()
  const groups = form.watch('allowed_groups') ?? EMPTY_GROUPS
  const ratio = form.watch('billing_ratio') ?? 1
  const priceCny = form.watch('price_cny') ?? 0
  const resetPeriod = form.watch('quota_reset_period')
  const quotaUSD = props.quotaUSD ?? 0
  const quotaPerYuan =
    priceCny > 0 && quotaUSD > 0 && resetPeriod === 'never'
      ? quotaUSD / priceCny
      : undefined
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const formattedRatio = new Intl.NumberFormat(locale, {
    maximumSignificantDigits: 8,
  }).format(ratio)
  const [adding, setAdding] = useState(false)
  const addButton = useRef<HTMLButtonElement>(null)
  const groupPicker = useRef<HTMLInputElement>(null)
  const focusAddButton = useRef(false)
  const available = [...new Set(props.groupOptions)].filter(
    (group) => !groups.includes(group)
  )
  const disabled = form.formState.isSubmitting

  useEffect(() => {
    if (focusAddButton.current) {
      focusAddButton.current = false
      addButton.current?.focus()
    } else if (adding) {
      groupPicker.current?.focus()
    }
  }, [groups, adding])

  function updateGroups(next: string[]) {
    form.setValue(
      'group_billing_rules',
      changeSubscriptionGroups(
        groups,
        next,
        form.getValues('group_billing_rules')
      ),
      {
        shouldDirty: true,
        shouldValidate: true,
      }
    )
    form.setValue('allowed_groups', next, {
      shouldDirty: true,
      shouldValidate: true,
    })
    focusAddButton.current = true
    setAdding(false)
  }

  return (
    <FormField
      control={form.control}
      name='allowed_groups'
      render={({ field }) => (
        <FormItem className='gap-3'>
          <div className='flex items-center justify-between gap-3'>
            <p className='text-muted-foreground text-xs' aria-live='polite'>
              {t('{{count}} groups added', {
                count: formatNumber(groups.length, locale),
              })}
            </p>
            <FormControl>
              <Button
                type='button'
                variant='outline'
                size='sm'
                ref={(element) => {
                  addButton.current = element
                  field.ref(element)
                }}
                onBlur={field.onBlur}
                disabled={disabled}
                onClick={() => setAdding(true)}
                aria-expanded={adding}
              >
                <Plus className='size-3.5' aria-hidden='true' />
                {t('Add group')}
              </Button>
            </FormControl>
          </div>
          {adding && (
            <div className='bg-muted/30 space-y-2 rounded-lg border p-3'>
              {available.length > 0 ? (
                <Combobox
                  ref={groupPicker}
                  options={available.map((group) => ({
                    value: group,
                    label: group,
                  }))}
                  value={null}
                  onValueChange={(group: string | null) => {
                    if (group && available.includes(group)) {
                      updateGroups([...groups, group])
                    }
                  }}
                  placeholder={t('Choose a group to add')}
                  aria-label={t('Choose a group to add')}
                  className='w-full'
                  disabled={disabled}
                  openOnFocus
                />
              ) : (
                <p className='text-muted-foreground text-xs'>
                  {t('All available groups have been added.')}
                </p>
              )}
              <Button
                type='button'
                variant='ghost'
                size='sm'
                aria-label={t('Cancel adding group')}
                disabled={disabled}
                onClick={() => {
                  focusAddButton.current = true
                  setAdding(false)
                }}
              >
                {t('Cancel')}
              </Button>
            </div>
          )}
          <FormMessage />
          <FormField
            control={form.control}
            name='group_billing_rules'
            render={({ field: rules }) => (
              <FormItem>
                {groups.length > 0 ? (
                  <div className='overflow-hidden rounded-lg border'>
                    {groups.map((group) => (
                      <PlanGroupRuleRow
                        key={group}
                        group={group}
                        mode={
                          Object.hasOwn(rules.value ?? {}, group)
                            ? (rules.value?.[group] ?? 'plan')
                            : 'plan'
                        }
                        billingRatio={ratio}
                        formattedRatio={formattedRatio}
                        quotaPerYuan={quotaPerYuan}
                        disabled={disabled}
                        onModeChange={(mode) =>
                          rules.onChange({ ...rules.value, [group]: mode })
                        }
                        onRemove={() =>
                          updateGroups(
                            groups.filter((selected) => selected !== group)
                          )
                        }
                      />
                    ))}
                  </div>
                ) : (
                  <p className='text-muted-foreground rounded-lg border border-dashed px-4 py-6 text-center text-sm'>
                    {t('No subscription groups added')}
                  </p>
                )}
                <FormMessage />
              </FormItem>
            )}
          />
        </FormItem>
      )}
    />
  )
}
