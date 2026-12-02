import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { DateTimePicker } from '@/components/datetime-picker'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

import type { PlanCreateFormValues } from '../lib'

export function PlanSalesFields() {
  const { t } = useTranslation()
  const form = useFormContext<PlanCreateFormValues>()
  return (
    <div className='space-y-4'>
      <FormField
        control={form.control}
        name='limited_sale'
        render={({ field }) => (
          <FormItem className='flex items-center justify-between gap-4'>
            <div>
              <FormLabel>{t('Limited edition')}</FormLabel>
              <FormDescription>
                {t(
                  'Enable only when you want to control the total number sold.'
                )}
              </FormDescription>
            </div>
            <FormControl>
              <Switch
                checked={field.value}
                onCheckedChange={(checked) => {
                  field.onChange(checked)
                  if (!checked) {
                    form.setValue('sales_limit', 0, {
                      shouldDirty: true,
                    })
                  }
                }}
              />
            </FormControl>
          </FormItem>
        )}
      />
      <div className='grid grid-cols-1 gap-4 sm:grid-cols-2'>
        {form.watch('limited_sale') && (
          <FormField
            control={form.control}
            name='sales_limit'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Total Sales Limit')}</FormLabel>
                <FormControl>
                  <Input
                    {...field}
                    type='number'
                    min={0}
                    max={2147483647}
                    step={1}
                    onChange={(e) =>
                      field.onChange(
                        e.target.value === '' ? 0 : Number(e.target.value)
                      )
                    }
                  />
                </FormControl>
                <FormDescription>
                  {form.watch('limited_sale')
                    ? t(
                        'For limited editions, 0 means no stock. Paid orders, pending payments and display sales count toward the total.'
                      )
                    : t(
                        '0 means unlimited. Paid orders, pending payments and display sales count toward this limit; gifts do not.'
                      )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
        )}
        <FormField
          control={form.control}
          name='max_purchase_per_user'
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('Purchase Limit')}</FormLabel>
              <FormControl>
                <Input
                  {...field}
                  type='number'
                  min={0}
                  step={1}
                  onChange={(event) =>
                    field.onChange(Number(event.target.value))
                  }
                />
              </FormControl>
              <FormDescription>{t('0 means unlimited')}</FormDescription>
              <FormMessage />
            </FormItem>
          )}
        />
      </div>
      <div className='space-y-3'>
        <p className='text-muted-foreground text-xs'>
          {t(
            'These dates control when purchases are allowed. Set promotion dates above to restore the regular price automatically.'
          )}
        </p>
        <div className='grid grid-cols-1 gap-4 sm:grid-cols-2'>
          <FormField
            control={form.control}
            name='starts_at'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Sale Start Time')}</FormLabel>
                <FormControl>
                  <DateTimePicker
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
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='expires_at'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Sale End Time')}</FormLabel>
                <FormControl>
                  <DateTimePicker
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
                <FormMessage />
              </FormItem>
            )}
          />
        </div>
      </div>
    </div>
  )
}
