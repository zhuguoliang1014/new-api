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
import { ChevronRight, Layers, X } from 'lucide-react'
import { lazy, Suspense, useRef, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'

import {
  sideDrawerContentClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { IconBadge } from '@/components/ui/icon-badge'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

const MySubscriptionsCard = lazy(() =>
  import('./my-subscriptions-card').then((module) => ({
    default: module.MySubscriptionsCard,
  }))
)

export function MySubscriptionsSheet(props: {
  activeCount: number
  onClose: () => void
  open?: boolean
  onOpenChange?: (open: boolean) => void
  hideTrigger?: boolean
  finalFocus?: RefObject<HTMLElement | null>
}) {
  const { t, i18n } = useTranslation()
  const [localOpen, setOpen] = useState(false)
  const open = props.open ?? localOpen
  const titleRef = useRef<HTMLHeadingElement>(null)
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)

  return (
    <Sheet
      open={open}
      onOpenChange={(nextOpen) => {
        setOpen(nextOpen)
        props.onOpenChange?.(nextOpen)
        if (!nextOpen) props.onClose()
      }}
    >
      {!props.hideTrigger && (
        <SheetTrigger
          render={
            <Button
              variant='ghost'
              size='sm'
              className='h-auto min-h-9 whitespace-normal'
            />
          }
        >
          {t('My Subscriptions')}
          {props.activeCount > 0 && (
            <span className='text-muted-foreground text-xs'>
              {t('{{activeCount}} active', {
                activeCount: formatNumber(props.activeCount, locale),
              })}
            </span>
          )}
          <ChevronRight className='size-4 shrink-0' aria-hidden='true' />
        </SheetTrigger>
      )}
      <SheetContent
        initialFocus={titleRef}
        finalFocus={props.finalFocus}
        className={sideDrawerContentClassName('sm:max-w-2xl')}
        showCloseButton={false}
      >
        <SheetHeader
          className={sideDrawerHeaderClassName(
            'flex-row items-center justify-between gap-3 border-b-0 pb-0 sm:pb-0'
          )}
        >
          <SheetTitle
            ref={titleRef}
            tabIndex={-1}
            className='flex min-w-0 items-center gap-2.5 text-xl font-semibold tracking-tight outline-none'
          >
            <IconBadge tone='primary' className='text-secondary-foreground'>
              <Layers aria-hidden='true' />
            </IconBadge>
            {t('My Subscriptions')}
          </SheetTitle>
          <SheetClose
            render={
              <Button variant='ghost' size='icon' aria-label={t('Close')} />
            }
          >
            <X className='size-4' aria-hidden='true' />
          </SheetClose>
        </SheetHeader>
        <div className='flex min-h-0 flex-1 flex-col'>
          {open && (
            <Suspense fallback={<LoadingState />}>
              <MySubscriptionsCard />
            </Suspense>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
