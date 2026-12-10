import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

import { DEFAULT_SUBSCRIPTION_GROUP } from '../constants'

export function SubscriptionAllowedGroups(props: {
  groups?: string[] | null
  selectableGroups?: Record<string, unknown>
  showInstructions?: boolean
  className?: string
}) {
  const { t } = useTranslation()
  const groups = props.groups ?? [DEFAULT_SUBSCRIPTION_GROUP]
  const { selectableGroups } = props
  const noSelectableGroup =
    selectableGroups &&
    !groups.some((group) => Object.hasOwn(selectableGroups, group))

  return (
    <div
      className={cn('flex min-w-0 flex-col gap-1.5 text-xs', props.className)}
    >
      {groups.length === 0 ? (
        <p className='text-warning font-medium'>
          {t('This plan has no eligible API key groups.')}
        </p>
      ) : (
        <>
          <div className='flex flex-wrap items-center gap-x-2 gap-y-1.5'>
            <p className='font-medium'>{t('Applicable groups')}</p>
            <ul role='list' className='flex min-w-0 flex-wrap gap-1.5'>
              {groups.map((group) => {
                const unavailable =
                  selectableGroups && !Object.hasOwn(selectableGroups, group)

                return (
                  <li key={group} className='max-w-full min-w-0'>
                    <Badge
                      variant={unavailable ? 'warning' : 'outline'}
                      className='h-auto max-w-full flex-wrap justify-start rounded-[4px] wrap-anywhere whitespace-normal'
                    >
                      <span>{group}</span>
                      {unavailable && (
                        <span>{t('Unavailable in key settings')}</span>
                      )}
                    </Badge>
                  </li>
                )
              })}
            </ul>
          </div>
          {noSelectableGroup ? (
            <p className='text-warning'>
              {t(
                'None of these groups appear in your API key settings. Check access before paying.'
              )}
            </p>
          ) : (
            props.showInstructions && (
              <p className='text-muted-foreground'>
                {t('Choose one of these groups in your API key settings.')}
              </p>
            )
          )}
        </>
      )}
    </div>
  )
}
