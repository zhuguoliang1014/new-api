import { useTranslation } from 'react-i18next'

import { DEFAULT_SUBSCRIPTION_GROUP } from '@/features/subscriptions/constants'
import { cn } from '@/lib/utils'

export function SubscriptionAllowedGroups(props: {
  groups?: string[] | null
  className?: string
}) {
  const { t } = useTranslation()
  const groups = props.groups?.length
    ? props.groups
    : [DEFAULT_SUBSCRIPTION_GROUP]

  return (
    <p
      className={cn(
        'text-muted-foreground text-xs break-words',
        props.className
      )}
    >
      {t('Subscription groups: {{groups}}', { groups: groups.join('、') })}
    </p>
  )
}
