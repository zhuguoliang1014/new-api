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
import { CreditCard, Snowflake } from 'lucide-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import type {
  BillingPreference,
  SubscriptionFreezePolicy,
} from '@/features/subscriptions/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import freezeCardArt from '../assets/freeze-card.svg'
import type { FreezeMode } from './subscription-row'

export function FreezeCardBalance(props: {
  cards: number
  caption: string
  titleId?: string
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const count = formatNumber(props.cards, locale)
  return (
    <div className='relative isolate flex min-h-20 items-center justify-between gap-3 overflow-hidden rounded-2xl border border-sky-200 bg-sky-50 px-4 py-2 text-sky-950 shadow-xs sm:min-h-24 sm:px-6 dark:border-sky-800 dark:bg-sky-950 dark:text-sky-50'>
      <img
        src={freezeCardArt}
        alt=''
        draggable={false}
        className='pointer-events-none absolute inset-y-0 right-0 -z-10 h-full w-2/3 sm:w-3/4 dark:opacity-50'
      />
      <div className='flex min-w-0 flex-col gap-1'>
        <h3
          id={props.titleId}
          className='flex items-center gap-2 text-base leading-6 font-semibold sm:text-lg'
        >
          <Snowflake
            aria-hidden='true'
            className='size-5 shrink-0 text-blue-600 sm:size-6 dark:text-sky-200'
          />
          {t('Freeze cards')}
        </h3>
        <p className='text-xs leading-5 font-medium text-sky-800 sm:text-sm dark:text-sky-100'>
          {props.caption}
        </p>
      </div>
      <Badge
        aria-live='polite'
        aria-atomic='true'
        className='relative mr-1 h-auto max-w-[46%] min-w-16 -rotate-6 rounded-xl border-[3px] border-white bg-blue-600 px-3 py-1.5 text-center text-lg leading-6 font-bold [overflow-wrap:anywhere] whitespace-normal text-white tabular-nums shadow-md after:absolute after:inset-0.75 after:rounded-md after:border after:border-dashed after:border-white/55 sm:mr-3 sm:min-w-20 sm:px-4 sm:py-2 sm:text-xl'
      >
        {props.cards === 1
          ? t('{{count}} card', { count })
          : t('{{count}} cards', { count })}
      </Badge>
    </div>
  )
}

export function FreezeCardSummary(props: {
  cards: number
  mode: FreezeMode
  policy?: SubscriptionFreezePolicy
}) {
  const { t } = useTranslation()
  const titleId = useId()
  const freezeLabels = {
    free: t('Free to freeze today'),
    card: t('1 card per freeze'),
    unavailable: t('No freeze cards available'),
  }
  const calendarUnavailable = !props.policy?.calendar_available

  return (
    <section aria-labelledby={titleId} className='shrink-0 px-4 pt-4 sm:px-6'>
      <FreezeCardBalance
        cards={props.cards}
        caption={
          calendarUnavailable
            ? t('Freezing temporarily unavailable')
            : freezeLabels[props.mode]
        }
        titleId={titleId}
      />
      <p className='text-muted-foreground pt-2 text-xs leading-5'>
        <span>
          {calendarUnavailable
            ? t(
                'The holiday calendar is unavailable. Freezing is paused. No cards will be used.'
              )
            : t(
                'Free on mainland China public holidays, including adjusted days off (Beijing time).'
              )}
        </span>{' '}
        <span className='sm:mt-0.5 sm:block'>
          {t(
            'Resume anytime. Expiry and quota resets move back by the time frozen.'
          )}
        </span>
      </p>
    </section>
  )
}

export function BillingPreferencePanel(props: {
  preference: BillingPreference
  onChange: (value: BillingPreference) => void
  disabled: boolean
}) {
  const { t } = useTranslation()
  const preferenceId = useId()

  return (
    <section
      aria-labelledby={preferenceId}
      className='shrink-0 px-4 pb-3 sm:px-6'
    >
      <div className='border-border/80 bg-card rounded-2xl border px-4 py-3 shadow-xs sm:px-5 sm:py-4'>
        <div className='flex flex-col gap-3 sm:grid sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center sm:gap-x-5'>
          <div className='min-w-0'>
            <h3
              id={preferenceId}
              className='flex items-center gap-2 text-sm font-semibold'
            >
              <CreditCard
                aria-hidden='true'
                className='text-muted-foreground size-4'
              />
              {t('Billing preference')}
            </h3>
            <p
              id={`${preferenceId}-detail`}
              className='text-muted-foreground mt-1 text-xs leading-5 sm:text-sm'
            >
              {props.preference === 'wallet_first'
                ? t(
                    'Use your balance first. If it is insufficient, try matching plans in order.'
                  )
                : t(
                    'Use matching plans in order, then your balance if needed.'
                  )}
            </p>
          </div>
          <RadioGroup
            aria-labelledby={preferenceId}
            aria-describedby={`${preferenceId}-detail`}
            value={props.preference}
            disabled={props.disabled}
            onValueChange={(value) => {
              if (
                !props.disabled &&
                (value === 'subscription_first' || value === 'wallet_first') &&
                value !== props.preference
              ) {
                props.onChange(value)
              }
            }}
            className='bg-muted w-full grid-cols-2 gap-1 rounded-lg p-1 sm:w-auto sm:min-w-64'
          >
            {(
              [
                ['subscription_first', t('Subscription first')],
                ['wallet_first', t('Wallet first')],
              ] as const
            ).map(([value, label]) => (
              <Label
                key={value}
                className={cn(
                  'focus-within:ring-ring min-h-9 cursor-pointer justify-center rounded-md px-2 py-1 text-center text-xs leading-snug focus-within:ring-2 sm:px-4 sm:text-sm',
                  props.preference === value
                    ? 'bg-background text-secondary-foreground font-semibold shadow-xs'
                    : 'text-muted-foreground',
                  props.disabled && 'cursor-default opacity-70'
                )}
              >
                <RadioGroupItem value={value} className='sr-only' />
                {label}
              </Label>
            ))}
          </RadioGroup>
        </div>
      </div>
    </section>
  )
}
