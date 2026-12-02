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
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useRef, type ComponentProps, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetDescription,
  SheetFooter,
} from '@/components/ui/sheet'

export function LogDetailsSurface(
  props: ComponentProps<typeof Dialog> & {
    presentation?: 'dialog' | 'sheet'
    recordId?: number
    summary?: ReactNode
    onPrevious?: () => void
    onNext?: () => void
  }
) {
  const { t } = useTranslation()
  const bodyRef = useRef<HTMLDivElement>(null)
  if (props.presentation !== 'sheet') {
    const {
      presentation,
      recordId,
      summary,
      onPrevious,
      onNext,
      ...dialogProps
    } = props
    void presentation
    void recordId
    void summary
    void onPrevious
    void onNext
    return <Dialog {...dialogProps} />
  }
  const navigate = (action: (() => void) | undefined) => {
    action?.()
    bodyRef.current?.scrollTo?.({ top: 0 })
  }
  return (
    <Sheet open={props.open} onOpenChange={props.onOpenChange}>
      <SheetContent
        className='w-full gap-0 sm:w-[min(42rem,85vw)] sm:max-w-none'
        overlayClassName='bg-black/5 supports-backdrop-filter:backdrop-blur-none'
      >
        <SheetHeader className='border-border/60 shrink-0 border-b p-5 pr-12'>
          <SheetTitle className='flex items-center gap-2'>
            {props.title}
          </SheetTitle>
          <SheetDescription className='sr-only'>
            {props.description}
          </SheetDescription>
          {props.recordId != null && (
            <p className='text-muted-foreground mt-1 text-xs tabular-nums'>
              #{props.recordId}
            </p>
          )}
          {props.summary}
        </SheetHeader>
        <div
          ref={bodyRef}
          className='min-h-0 flex-1 overflow-y-auto overscroll-contain p-5'
        >
          {props.children}
        </div>
        <SheetFooter className='border-border/60 flex-row items-center justify-between border-t p-4'>
          <Button
            variant='outline'
            onClick={() => navigate(props.onPrevious)}
            disabled={!props.onPrevious}
          >
            <ChevronLeft aria-hidden='true' />
            {t('Previous log')}
          </Button>
          <Button
            variant='outline'
            onClick={() => navigate(props.onNext)}
            disabled={!props.onNext}
          >
            {t('Next log')}
            <ChevronRight aria-hidden='true' />
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}
