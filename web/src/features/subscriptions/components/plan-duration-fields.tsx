import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import { getDurationUnitOptions } from '../constants'
import { formatDuration, type PlanCreateFormValues } from '../lib'

export function PlanDurationFields(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const form = useFormContext<PlanCreateFormValues>()
  const durationUnit = form.watch('duration_unit')
  const durationUnitOpts = getDurationUnitOptions(t)
  const durationValue = form.watch('duration_value')
  const customSeconds = form.watch('custom_seconds') || 0
  const summary =
    durationUnit === 'custom'
      ? `${formatNumber(customSeconds, locale)} ${t('seconds')}`
      : formatDuration(
          { duration_unit: durationUnit, duration_value: durationValue },
          t
        )
  return (
    <Collapsible
      open={props.open}
      onOpenChange={props.onOpenChange}
      className='border-t pt-3'
    >
      <div className='flex items-center justify-between gap-3'>
        <p className='text-muted-foreground text-xs'>
          {t('Plan validity')}
          <span className='text-foreground ml-2 font-medium'>{summary}</span>
        </p>
        <CollapsibleTrigger
          render={
            <Button
              type='button'
              variant='ghost'
              size='sm'
              aria-label={t('Edit {{name}}', { name: t('Plan validity') })}
            />
          }
        >
          {props.open ? t('Close') : t('Edit')}
        </CollapsibleTrigger>
      </div>
      <CollapsibleContent className='pt-3'>
        <div className='grid grid-cols-1 gap-3 sm:grid-cols-2'>
          <FormField
            control={form.control}
            name='duration_unit'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Duration Unit')}</FormLabel>
                <Select
                  items={durationUnitOpts.map((o) => ({
                    value: o.value,
                    label: o.label,
                  }))}
                  onValueChange={field.onChange}
                  value={field.value}
                >
                  <FormControl>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent alignItemWithTrigger={false}>
                    <SelectGroup>
                      {durationUnitOpts.map((o) => (
                        <SelectItem key={o.value} value={o.value}>
                          {o.label}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
                <FormMessage />
              </FormItem>
            )}
          />

          {durationUnit === 'custom' ? (
            <FormField
              control={form.control}
              name='custom_seconds'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Custom Seconds')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      type='number'
                      min={1}
                      onChange={(e) =>
                        field.onChange(Number.parseInt(e.target.value, 10) || 0)
                      }
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          ) : (
            <FormField
              control={form.control}
              name='duration_value'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Duration Value')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      type='number'
                      min={1}
                      onChange={(e) =>
                        field.onChange(Number.parseInt(e.target.value, 10) || 0)
                      }
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          )}
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}
