import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'

import type { GroupBillingMode } from '../lib/group-billing'
import { SubscriptionQuotaExample } from './subscription-quota-example'

export function PlanGroupRuleRow(props: {
  group: string
  mode: GroupBillingMode
  billingRatio: number
  formattedRatio: string
  quotaPerYuan?: number
  disabled: boolean
  onModeChange: (mode: GroupBillingMode) => void
  onRemove: () => void
}) {
  const { t } = useTranslation()
  const id = useId()

  return (
    <section
      aria-labelledby={`${id}-name`}
      className='border-border space-y-3 border-b p-3 last:border-b-0 sm:p-4'
    >
      <div className='flex items-start justify-between gap-3'>
        <h4
          id={`${id}-name`}
          className='min-w-0 pt-1 text-sm font-semibold break-words'
        >
          {props.group}
        </h4>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          disabled={props.disabled}
          onClick={props.onRemove}
          aria-label={t('Remove {{name}}', { name: props.group })}
          className='text-muted-foreground shrink-0'
        >
          {t('Remove')}
        </Button>
      </div>
      <div className='space-y-2'>
        <Label
          htmlFor={`${id}-mode`}
          className='text-muted-foreground text-xs font-normal'
        >
          {t('Quota deduction')}
        </Label>
        <NativeSelect
          id={`${id}-mode`}
          className='w-full sm:max-w-sm'
          disabled={props.disabled}
          aria-label={t('Charging for {{group}}', { group: props.group })}
          aria-describedby={`${id}-description`}
          value={props.mode}
          onChange={(event) => {
            if (
              event.target.value === 'plan' ||
              event.target.value === 'wallet'
            ) {
              props.onModeChange(event.target.value)
            }
          }}
        >
          <NativeSelectOption value='plan'>
            {props.billingRatio === 1
              ? t('Model list price')
              : t('Plan rate ×{{ratio}}', { ratio: props.formattedRatio })}
          </NativeSelectOption>
          <NativeSelectOption value='wallet'>
            {t('Wallet price with special rates')}
          </NativeSelectOption>
        </NativeSelect>
        <div
          id={`${id}-description`}
          className='bg-muted/50 space-y-1 rounded-md px-3 py-2 text-xs leading-5'
        >
          {props.mode === 'wallet' && (
            <p className='text-muted-foreground'>
              {t(
                'Use the user’s wallet price, including any special rate, and deduct from the plan quota.'
              )}
            </p>
          )}
          {props.mode === 'plan' || props.quotaPerYuan != null ? (
            <p className='font-medium'>
              {props.mode === 'wallet' && (
                <span className='text-muted-foreground block font-normal'>
                  {t('Example at the regular cash price')}
                </span>
              )}
              <SubscriptionQuotaExample
                mode={props.mode}
                billingRatio={props.billingRatio}
                quotaPerYuan={props.quotaPerYuan}
              />
            </p>
          ) : null}
        </div>
      </div>
    </section>
  )
}
