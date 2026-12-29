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
import { ChevronDown, CreditCard, Snowflake } from 'lucide-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'

import { sideDrawerFooterClassName } from '@/components/drawer-layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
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

interface SubscriptionControlsProps {
  preference: BillingPreference
  onChange: (value: BillingPreference) => void
  disabled: boolean
  cards: number
  mode: FreezeMode
  policy?: SubscriptionFreezePolicy
}

function revealFreezeRules(panel: HTMLDivElement | null) {
  panel?.scrollIntoView?.({ block: 'nearest' })
}

export function SubscriptionControls(props: SubscriptionControlsProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const preferenceId = useId()
  const count = formatNumber(props.cards, locale)
  const freezeLabels = {
    free: t('Free to freeze today'),
    card: t('1 card per freeze'),
    unavailable: t('No freeze cards available'),
  }
  const calendarUnavailable = props.policy && !props.policy.calendar_available
  return (
    <footer
      className={sideDrawerFooterClassName(
        'block max-h-[45dvh] shrink-0 sm:block overflow-y-auto overscroll-contain py-0 sm:py-0'
      )}
    >
      <div className='flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2.5 sm:grid sm:grid-cols-[minmax(0,1fr)_auto] sm:gap-x-4'>
        <span
          id={preferenceId}
          className='flex items-center gap-2 text-sm font-medium'
        >
          <CreditCard
            aria-hidden='true'
            className='text-muted-foreground size-4'
          />
          {t('Billing preference')}
        </span>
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
          className='bg-muted w-auto grid-cols-2 gap-1 rounded-lg p-1 sm:col-start-2 sm:row-span-2 sm:row-start-1'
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
                'focus-within:ring-ring min-h-8 cursor-pointer justify-center rounded-md px-2 py-1 text-center text-xs leading-snug focus-within:ring-2 sm:px-4 sm:text-sm',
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
        <p
          id={`${preferenceId}-detail`}
          className='text-muted-foreground w-full text-xs leading-5 sm:col-start-1 sm:row-start-2'
        >
          {props.preference === 'wallet_first'
            ? t(
                'Use your balance first. If it is insufficient, try matching plans in order.'
              )
            : t('Use matching plans in order, then your balance if needed.')}
        </p>
      </div>
      <section
        aria-label={t('Freeze cards')}
        className='pb-[env(safe-area-inset-bottom)]'
      >
        <Collapsible className='pb-3'>
          <CollapsibleTrigger
            render={
              <Button className='group relative isolate h-auto min-h-20 w-full justify-between gap-3 overflow-hidden rounded-2xl border-sky-200 bg-sky-50 px-4 py-2 text-left whitespace-normal text-sky-950 shadow-xs hover:border-sky-300 hover:bg-sky-100 sm:min-h-[min(20vh,6rem)] sm:px-6 dark:border-sky-800 dark:bg-sky-950 dark:text-sky-50 dark:hover:bg-sky-900' />
            }
          >
            <img
              src={freezeCardArt}
              alt=''
              draggable={false}
              className='pointer-events-none absolute inset-y-0 right-0 -z-10 h-full w-2/3 sm:w-3/4 dark:opacity-50'
            />
            <span className='flex min-w-0 flex-col gap-1'>
              <span className='flex items-center gap-2 text-base leading-6 font-semibold sm:text-lg'>
                <Snowflake
                  aria-hidden='true'
                  className='size-5 text-blue-600 sm:size-6 dark:text-sky-200'
                />
                {t('Freeze cards')}
              </span>
              <span className='flex items-center gap-1 text-xs leading-5 font-medium text-sky-800 sm:text-sm dark:text-sky-100'>
                {freezeLabels[props.mode]}
                <ChevronDown
                  aria-hidden='true'
                  className='size-3.5 transition-transform group-aria-expanded:rotate-180 motion-reduce:transition-none'
                />
              </span>
            </span>
            <Badge
              aria-live='polite'
              aria-atomic='true'
              className='relative mr-1 h-auto max-w-[46%] min-w-16 -rotate-6 rounded-xl border-[3px] border-white bg-blue-600 px-3 py-1.5 text-center text-lg leading-6 font-bold [overflow-wrap:anywhere] whitespace-normal text-white tabular-nums shadow-md after:absolute after:inset-0.75 after:rounded-md after:border after:border-dashed after:border-white/55 sm:mr-3 sm:min-w-20 sm:px-4 sm:py-2 sm:text-xl'
            >
              {props.cards === 1
                ? t('{{count}} card', { count })
                : t('{{count}} cards', { count })}
            </Badge>
          </CollapsibleTrigger>
          {calendarUnavailable && (
            <p className='text-muted-foreground pt-2 text-xs leading-5'>
              {t(
                'The holiday calendar is unavailable. Freezing requires 1 freeze card; resuming remains free.'
              )}
            </p>
          )}
          <CollapsibleContent
            ref={revealFreezeRules}
            className='text-muted-foreground flex scroll-mb-3 flex-col gap-1 pt-2 text-xs leading-5'
          >
            {!calendarUnavailable && (
              <p>
                {t(
                  'Free on mainland China public holidays, including adjusted days off (Beijing time).'
                )}
              </p>
            )}
            <p>
              {t(
                'Resume anytime. Expiry and quota resets move back by the time frozen.'
              )}
            </p>
          </CollapsibleContent>
        </Collapsible>
      </section>
    </footer>
  )
}
