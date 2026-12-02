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
import { Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import type { ChannelAffinityInfo } from '../types'
import { useUsageLogsContext } from './usage-logs-provider'

export function ChannelAffinityButton(props: {
  affinity: ChannelAffinityInfo
}) {
  const { t } = useTranslation()
  const { sensitiveVisible, setAffinityTarget, setAffinityDialogOpen } =
    useUsageLogsContext()
  if (!sensitiveVisible) return null

  const label = t('Channel Affinity')
  return (
    <Button
      type='button'
      variant='ghost'
      size='icon-xs'
      className='text-amber-500 hover:text-amber-600 dark:text-amber-400 dark:hover:text-amber-300'
      aria-label={label}
      aria-haspopup='dialog'
      title={label}
      onClick={(event) => {
        event.stopPropagation()
        setAffinityTarget(props.affinity)
        setAffinityDialogOpen(true)
      }}
    >
      <Sparkles className='size-3.5 fill-current' aria-hidden='true' />
    </Button>
  )
}
