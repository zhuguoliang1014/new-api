import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Combobox } from '@/components/ui/combobox'
import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

import type { PlanCreateFormValues } from '../lib'

export function PlanPaymentFields(props: { groupOptions: string[] }) {
  const { t } = useTranslation()
  const form = useFormContext<PlanCreateFormValues>()
  return (
    <section className='space-y-4 border-t pt-4'>
      <h3 className='text-sm font-medium'>{t('Third-party Payment Config')}</h3>
      <div className='grid gap-4 sm:grid-cols-2'>
        <FormField
          control={form.control}
          name='stripe_price_id'
          render={({ field }) => (
            <FormItem>
              <FormLabel>Stripe Price ID</FormLabel>
              <FormControl>
                <Input
                  {...field}
                  value={field.value ?? ''}
                  placeholder='price_...'
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />
        <FormField
          control={form.control}
          name='creem_product_id'
          render={({ field }) => (
            <FormItem>
              <FormLabel>Creem Product ID</FormLabel>
              <FormControl>
                <Input
                  {...field}
                  value={field.value ?? ''}
                  placeholder='prod_...'
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />
      </div>
      <FormField
        control={form.control}
        name='waffo_pancake_product_id'
        render={({ field }) => (
          <FormItem>
            <FormLabel>Waffo Pancake Product ID</FormLabel>
            <FormControl>
              <Input
                {...field}
                value={field.value ?? ''}
                placeholder='prod_...'
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormField
        control={form.control}
        name='downgrade_group'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('Downgrade Group')}</FormLabel>
            <FormControl>
              <Combobox
                options={[
                  {
                    value: '__none__',
                    label: t('Downgrade to pre-purchase group'),
                  },
                  ...[
                    ...new Set([
                      ...props.groupOptions,
                      ...(field.value ? [field.value] : []),
                    ]),
                  ].map((group) => ({ value: group, label: group })),
                ]}
                value={field.value || '__none__'}
                onValueChange={(value) =>
                  field.onChange(value === '__none__' ? '' : value)
                }
                className='w-full'
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormField
        control={form.control}
        name='allow_balance_pay'
        render={({ field }) => (
          <FormItem className='flex items-center justify-between gap-4'>
            <FormLabel>{t('Allow balance redemption')}</FormLabel>
            <FormControl>
              <Switch
                checked={field.value ?? false}
                onCheckedChange={field.onChange}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormField
        control={form.control}
        name='allow_wallet_overflow'
        render={({ field }) => (
          <FormItem className='flex items-center justify-between gap-4'>
            <FormLabel>
              {t('Allow wallet balance after quota used up')}
            </FormLabel>
            <FormControl>
              <Switch
                checked={field.value ?? true}
                onCheckedChange={field.onChange}
              />
            </FormControl>
            <FormMessage />
          </FormItem>
        )}
      />
    </section>
  )
}
