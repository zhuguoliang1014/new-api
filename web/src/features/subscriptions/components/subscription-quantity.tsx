import { Minus, Plus } from 'lucide-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { isValidSubscriptionQuantity } from '../lib/sales'

export function SubscriptionQuantity(props: {
  label: string
  value: string
  max: number
  onChange: (value: string) => void
  disabled?: boolean
  hint?: string
}) {
  const { t, i18n } = useTranslation()
  const id = useId()
  const quantity = Number(props.value)
  const valid = isValidSubscriptionQuantity(props.value, props.max)
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  function step(delta: number) {
    props.onChange(
      String(Math.max(1, Math.min(props.max, Math.trunc(quantity) + delta)))
    )
  }
  return (
    <div className='space-y-1.5'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='space-y-1'>
          <Label htmlFor={id}>{props.label}</Label>
          {props.hint && (
            <p className='text-muted-foreground text-xs tabular-nums'>
              {props.hint}
            </p>
          )}
        </div>
        <div className='border-input bg-background inline-flex shrink-0 items-center rounded-xl border p-0.5 shadow-xs'>
          <Button
            type='button'
            variant='ghost'
            size='icon-lg'
            aria-label={t('Decrease quantity')}
            disabled={props.disabled || quantity <= 1}
            onClick={() => step(-1)}
          >
            <Minus aria-hidden='true' />
          </Button>
          <Input
            id={id}
            type='number'
            min={1}
            max={props.max}
            step={1}
            inputMode='numeric'
            className={cn(
              'h-9 [appearance:textfield] border-0 px-0 text-center font-semibold tabular-nums [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none',
              props.max >= 10000 ? 'w-20' : 'w-14'
            )}
            aria-invalid={!valid}
            aria-describedby={valid ? undefined : `${id}-error`}
            disabled={props.disabled}
            value={props.value}
            onFocus={(e) => e.currentTarget.select()}
            onChange={(e) => props.onChange(e.currentTarget.value)}
            onKeyDown={(event) => {
              if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
                event.preventDefault()
                step(event.key === 'ArrowUp' ? 1 : -1)
              }
            }}
          />
          <Button
            type='button'
            variant='ghost'
            size='icon-lg'
            aria-label={t('Increase quantity')}
            disabled={props.disabled || quantity >= props.max}
            onClick={() => step(1)}
          >
            <Plus aria-hidden='true' />
          </Button>
        </div>
      </div>
      {!valid && (
        <p id={`${id}-error`} role='alert' className='text-destructive text-xs'>
          {t('Enter a whole number from 1 to {{max}}.', {
            max: formatNumber(props.max, locale),
          })}
        </p>
      )}
    </div>
  )
}
