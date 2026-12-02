import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'

import type { GroupBillingMode } from '../lib/group-billing'

export function PlanGroupRuleRow(props: {
  group: string
  mode: GroupBillingMode
  formattedRatio: string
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
            {t('Model price ×{{ratio}}', { ratio: props.formattedRatio })}
          </NativeSelectOption>
          <NativeSelectOption value='wallet'>
            {t('Convert wallet price to quota')}
          </NativeSelectOption>
        </NativeSelect>
        <p
          id={`${id}-description`}
          className='text-muted-foreground text-xs leading-5'
        >
          {props.mode === 'plan'
            ? t('Model list price × {{ratio}} is deducted from quota.', {
                ratio: props.formattedRatio,
              })
            : t(
                "Uses the user's current group price, including special pricing. Quota is converted using the original purchase value."
              )}
        </p>
      </div>
    </section>
  )
}
