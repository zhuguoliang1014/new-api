import { ChevronDown } from 'lucide-react'
import type { ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'

export function PlanFormDisclosure(props: {
  title: string
  description: string
  open: boolean
  onOpenChange: (open: boolean) => void
  children: ReactNode
}) {
  return (
    <Collapsible
      open={props.open}
      onOpenChange={props.onOpenChange}
      className='border-border/70 rounded-lg border'
    >
      <CollapsibleTrigger
        render={
          <Button
            variant='ghost'
            className='h-auto w-full justify-between gap-4 rounded-lg px-4 py-3 text-start whitespace-normal'
          />
        }
      >
        <span className='min-w-0'>
          <span className='block font-medium'>{props.title}</span>
          <span className='text-muted-foreground mt-1 block text-xs leading-5 font-normal'>
            {props.description}
          </span>
        </span>
        <ChevronDown aria-hidden='true' className='size-4 shrink-0' />
      </CollapsibleTrigger>
      <CollapsibleContent className='border-t px-4 py-4'>
        {props.children}
      </CollapsibleContent>
    </Collapsible>
  )
}
