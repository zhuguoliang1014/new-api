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
import { AlignJustify, Radio } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

export function LogViewControls(props: {
  hideDensity?: boolean
  compact: boolean
  onCompactChange: (compact: boolean) => void
  live: boolean
  onLiveChange: (live: boolean) => void
  paused: boolean
  liveDisabled?: boolean
}) {
  const { t } = useTranslation()
  return (
    <>
      <Button
        type='button'
        variant={props.live ? 'secondary' : 'ghost'}
        aria-pressed={props.live}
        onClick={() => props.onLiveChange(!props.live)}
        disabled={props.liveDisabled}
        title={
          props.paused
            ? t('Live updates paused while reading')
            : t('New logs appear only when you choose to show them.')
        }
        className='h-8 gap-1.5 px-2 text-xs'
      >
        <Radio className='size-3.5' aria-hidden='true' />
        {t('Live updates')}
      </Button>
      {!props.hideDensity && (
        <Button
          type='button'
          variant={props.compact ? 'secondary' : 'ghost'}
          aria-pressed={props.compact}
          aria-label={t('Compact')}
          title={`${t('Density')}: ${props.compact ? t('Compact') : t('Comfortable')}`}
          onClick={() => props.onCompactChange(!props.compact)}
          className='hidden h-8 gap-1.5 px-2 text-xs sm:inline-flex'
        >
          <AlignJustify className='size-3.5' aria-hidden='true' />
          {t('Compact')}
        </Button>
      )}
    </>
  )
}
