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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'

import { saveFinanceEntry } from '../api'
import {
  financeCategories,
  financeCents,
  financeKindLabel,
  financeToday,
} from '../lib'
import type {
  FinanceCategory,
  FinanceEntry,
  FinanceInput,
  FinanceKind,
} from '../types'

const schema = z.object({
  date: z.string(),
  month: z.string().regex(/^\d{4}-\d{2}$/, 'Invalid financial month or amount'),
  amount: z.string(),
  currency: z.enum(['CNY', 'USDT', 'USDC']),
  wallet_amount: z.string(),
  wallet_ref: z.string().max(120),
  fee: z
    .string()
    .refine((value) => financeCents(value) !== null, 'Invalid payment fee'),
  category: z.string().max(80),
  counterparty: z.string().max(120),
  payer: z.string().max(80),
  method: z.string().max(50),
  note: z.string().max(3000),
  source_ref: z.string().max(255),
  reason: z.string().max(500),
})
type Form = z.infer<typeof schema>
export function FinanceEntryDialog(props: {
  categories: FinanceCategory[]
  kind: FinanceKind
  entry?: FinanceEntry
  related?: FinanceEntry
  wallet?: boolean
  onClose: () => void
}): React.JSX.Element {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [requestID] = useState(() => crypto.randomUUID())
  const [error, setError] = useState('')
  const entry = props.entry
  const opening = props.kind === 'opening_balance'
  const exchange = props.kind === 'wallet_exchange'
  const chooseCurrency =
    !entry &&
    (props.wallet ||
      opening ||
      (!props.wallet && (props.kind === 'income' || props.kind === 'expense')))
  const initialWallet = props.wallet || !!entry?.wallet_amount
  let initialCurrency: Form['currency'] = initialWallet ? 'USDT' : 'CNY'
  if (entry && ['CNY', 'USDT', 'USDC'].includes(entry.currency)) {
    initialCurrency = entry.currency as Form['currency']
  }
  const form = useForm<Form>({
    resolver: zodResolver(schema),
    defaultValues: {
      date: entry?.date ?? financeToday(),
      month: entry?.month ?? financeToday().slice(0, 7),
      amount: entry ? (entry.amount_cents / 100).toFixed(2) : '',
      currency: initialCurrency,
      wallet_amount: entry?.wallet_amount ?? '',
      wallet_ref: entry?.wallet_ref ?? '',
      fee: ((entry?.fee_cents ?? 0) / 100).toFixed(2),
      category: entry?.category ?? 'upstream_credit',
      counterparty: entry?.counterparty ?? '',
      payer: entry?.payer ?? '国良',
      method:
        entry?.method ??
        (props.kind === 'income' ? 'wechat_offline' : 'alipay'),
      note: entry?.note ?? '',
      source_ref: entry?.source_ref ?? '',
      reason: '',
    },
  })
  const currency = useWatch({ control: form.control, name: 'currency' })
  const wallet = currency !== 'CNY'
  const walletSpend = wallet && props.kind === 'expense'
  const walletReceipt = wallet && props.kind === 'income'
  const needsCNY = !wallet || exchange
  let title = financeKindLabel(t, props.kind)
  if (entry) title = t('Edit financial entry')
  else if (walletReceipt) {
    title = t('Record {{asset}} receipt', { asset: currency })
  } else if (walletSpend) {
    title = t('Record {{asset}} expense', { asset: currency })
  }
  let description: string | undefined
  if (exchange) {
    description = t(
      'Enter the {{asset}} debited and the CNY received after fees.',
      { asset: currency }
    )
  } else if (opening) {
    description = t(
      'Enter the actual balance at the start of the selected day.'
    )
  } else if (!wallet && props.kind === 'income') {
    description = t(
      'Record direct WeChat or Alipay payments. Enter the actual payment fee and avoid duplicating platform orders. This does not credit a user balance.'
    )
  }
  const mutation = useMutation({
    mutationFn: (input: FinanceInput) => saveFinanceEntry(entry?.id, input),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['finance'] })
      toast.success(t('Saved successfully'))
      props.onClose()
    },
  })
  const submit = (values: Form): void => {
    setError('')
    const amount = needsCNY ? financeCents(values.amount) : 0,
      fee = financeCents(values.fee)
    if (
      wallet &&
      (!/^\d{1,10}(\.\d{1,18})?$/.test(values.wallet_amount.trim()) ||
        (!opening && !/[1-9]/.test(values.wallet_amount)))
    ) {
      setError(
        t('Enter a positive {{asset}} amount with up to 18 decimal places', {
          asset: currency,
        })
      )
      return
    }
    if (
      amount === null ||
      (needsCNY && !opening && amount === 0) ||
      fee === null
    ) {
      setError(t('Invalid financial amount'))
      return
    }
    if (!wallet && props.kind === 'income' && fee > amount) {
      setError(t('Invalid payment fee'))
      return
    }
    if (
      !wallet &&
      props.kind === 'expense' &&
      (!values.counterparty.trim() || !values.payer.trim())
    ) {
      setError(t('Category, payee and payer are required'))
      return
    }
    if (entry && !values.reason.trim()) {
      setError(t('A reason is required for financial changes'))
      return
    }
    mutation.mutate({
      ...values,
      kind: props.kind,
      month: values.date ? values.date.slice(0, 7) : values.month,
      amount_cents: amount,
      wallet_amount: wallet ? values.wallet_amount : '',
      wallet_ref: wallet ? values.wallet_ref : '',
      fee_cents: !wallet && props.kind === 'income' ? fee : null,
      related_id: props.related?.id ?? entry?.related_id ?? 0,
      request_id: requestID,
      version: entry?.version ?? 0,
    })
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) props.onClose()
      }}
      title={title}
      description={description}
      contentClassName='sm:max-w-xl'
      footer={
        <>
          <Button
            variant='outline'
            onClick={props.onClose}
            disabled={mutation.isPending}
          >
            {t('Cancel')}
          </Button>
          <Button
            type='submit'
            form='finance-entry-form'
            disabled={mutation.isPending}
          >
            {t('Save')}
          </Button>
        </>
      }
    >
      <form
        id='finance-entry-form'
        onSubmit={form.handleSubmit(submit)}
        className='grid gap-4 sm:grid-cols-2'
      >
        {props.related && (
          <p className='text-muted-foreground text-sm sm:col-span-2'>
            {t('Original entry')}: #{props.related.id} ·{' '}
            {props.related.counterparty || props.related.source_ref}
          </p>
        )}
        <div className='grid gap-2'>
          <Label htmlFor='finance-date'>{t('Payment date')}</Label>
          <Input
            id='finance-date'
            type='date'
            required={entry?.source !== 'import'}
            {...form.register('date')}
          />
        </div>
        {chooseCurrency && (
          <div className='grid gap-2'>
            <Label htmlFor='finance-currency'>{t('Currency')}</Label>
            <NativeSelect
              id='finance-currency'
              className='w-full'
              {...form.register('currency')}
            >
              {!exchange && (
                <NativeSelectOption value='CNY'>CNY</NativeSelectOption>
              )}
              <NativeSelectOption value='USDT'>USDT</NativeSelectOption>
              <NativeSelectOption value='USDC'>USDC</NativeSelectOption>
            </NativeSelect>
          </div>
        )}
        {wallet && (
          <div className='grid gap-2'>
            <Label htmlFor='finance-usdt'>
              {opening && currency}
              {!opening &&
                (walletReceipt
                  ? t('{{asset}} received', { asset: currency })
                  : t('{{asset}} debited', { asset: currency }))}
            </Label>
            <Input
              id='finance-usdt'
              inputMode='decimal'
              placeholder='0.00'
              required
              {...form.register('wallet_amount')}
            />
          </div>
        )}
        {needsCNY && (
          <div className='grid gap-2'>
            <Label htmlFor='finance-amount'>
              {exchange ? t('CNY actually received') : `${t('Amount')} (CNY)`}
            </Label>
            <Input
              id='finance-amount'
              inputMode='decimal'
              placeholder='0.00'
              required
              {...form.register('amount')}
            />
          </div>
        )}
        {wallet && !opening && (
          <div className='grid gap-2'>
            <Label htmlFor='finance-wallet-ref'>
              {t('Transaction reference')}
            </Label>
            <Input
              id='finance-wallet-ref'
              maxLength={120}
              {...form.register('wallet_ref')}
            />
          </div>
        )}
        {entry?.source === 'import' && (
          <div className='grid gap-2'>
            <Label htmlFor='finance-month'>{t('Accounting month')}</Label>
            <Input
              id='finance-month'
              type='month'
              {...form.register('month')}
            />
          </div>
        )}
        {!wallet && props.kind === 'income' && (
          <>
            <div className='grid gap-2'>
              <Label htmlFor='finance-fee'>
                {t('Actual payment fee')} (CNY)
              </Label>
              <Input
                id='finance-fee'
                inputMode='decimal'
                {...form.register('fee')}
              />
            </div>
            <div className='grid gap-2'>
              <Label htmlFor='finance-ref'>{t('Payment reference')}</Label>
              <Input id='finance-ref' {...form.register('source_ref')} />
            </div>
          </>
        )}
        {props.kind === 'expense' && (
          <>
            <div className='grid gap-2'>
              <Label htmlFor='finance-category'>{t('Category')}</Label>
              <NativeSelect
                id='finance-category'
                className='w-full'
                {...form.register('category')}
              >
                {financeCategories(t, props.categories)
                  .filter(
                    (item) => item.enabled || item.value === entry?.category
                  )
                  .map((item) => (
                    <NativeSelectOption key={item.value} value={item.value}>
                      {item.label}
                    </NativeSelectOption>
                  ))}
              </NativeSelect>
            </div>
            {!wallet && (
              <>
                <div className='grid gap-2'>
                  <Label htmlFor='finance-payer'>{t('Payer')}</Label>
                  <NativeSelect
                    id='finance-payer'
                    className='w-full'
                    {...form.register('payer')}
                    required
                  >
                    <NativeSelectOption value='西强'>
                      {t('Xiqiang')}
                    </NativeSelectOption>
                    <NativeSelectOption value='国良'>
                      {t('Guoliang')}
                    </NativeSelectOption>
                  </NativeSelect>
                </div>
                <div className='grid gap-2'>
                  <Label htmlFor='finance-payee'>
                    {t('Payee or supplier')}
                  </Label>
                  <Input
                    id='finance-payee'
                    {...form.register('counterparty')}
                    required
                  />
                </div>
              </>
            )}
          </>
        )}
        {!wallet && (props.kind === 'income' || props.kind === 'expense') && (
          <Field>
            <FieldLabel htmlFor='finance-method'>
              {t('Payment Method')}
            </FieldLabel>
            <NativeSelect
              id='finance-method'
              className='w-full'
              {...form.register('method')}
            >
              <NativeSelectOption
                value={props.kind === 'income' ? 'wechat_offline' : 'wechat'}
              >
                {t('WeChat')}
              </NativeSelectOption>
              <NativeSelectOption
                value={props.kind === 'income' ? 'alipay_offline' : 'alipay'}
              >
                {t('Alipay')}
              </NativeSelectOption>
              {props.kind === 'expense' && (
                <>
                  <NativeSelectOption value='bank'>
                    {t('Bank transfer')}
                  </NativeSelectOption>
                  <NativeSelectOption value='other'>
                    {t('Other')}
                  </NativeSelectOption>
                </>
              )}
            </NativeSelect>
          </Field>
        )}
        <div className='grid gap-2 sm:col-span-2'>
          <Label htmlFor='finance-note'>{t('Notes')}</Label>
          <Textarea
            id='finance-note'
            {...form.register('note')}
            required={!wallet && props.kind === 'income'}
          />
        </div>
        {entry && (
          <div className='grid gap-2 sm:col-span-2'>
            <Label htmlFor='finance-reason'>{t('Reason for change')}</Label>
            <Input id='finance-reason' {...form.register('reason')} required />
          </div>
        )}
        {error && (
          <p role='alert' className='text-destructive text-sm sm:col-span-2'>
            {error}
          </p>
        )}
      </form>
    </Dialog>
  )
}
