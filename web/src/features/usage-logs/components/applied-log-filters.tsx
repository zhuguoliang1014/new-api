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
import { X } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { LOG_TYPE_ALL_VALUE, LOG_TYPE_FILTERS } from '../constants'

export function AppliedLogFilters(props: {
  search: Record<string, unknown>
  isAdmin: boolean
  sensitiveVisible: boolean
  onRemove: (field: string) => void
}) {
  const { t } = useTranslation()
  const definitions = [
    { field: 'model', label: t('Model'), sensitive: false },
    { field: 'group', label: t('Group'), sensitive: true },
    { field: 'token', label: t('Token'), sensitive: true },
    { field: 'username', label: t('User'), sensitive: true, admin: true },
    { field: 'channel', label: t('Channel'), sensitive: true, admin: true },
    { field: 'requestId', label: t('Request ID'), sensitive: false },
    {
      field: 'upstreamRequestId',
      label: t('Upstream Request ID'),
      sensitive: false,
    },
    { field: 'type', label: t('Type'), sensitive: false },
  ]
  const filters = definitions.flatMap((definition) => {
    if (definition.admin && !props.isAdmin) return []
    const raw = props.search[definition.field]
    if (raw == null || raw === '') return []
    let value = String(raw)
    if (definition.field === 'type') {
      const values = Array.isArray(raw) ? raw.map(String) : [String(raw)]
      if (values.length === 0 || values.includes(LOG_TYPE_ALL_VALUE)) return []
      value = values
        .map((entry) => {
          const type = LOG_TYPE_FILTERS.find((item) => item.value === entry)
          return type ? t(type.label) : entry
        })
        .join(', ')
    }
    if (definition.sensitive && !props.sensitiveVisible) value = '••••'
    return [{ ...definition, value }]
  })
  if (filters.length === 0) return null
  return (
    <div
      className='flex flex-wrap items-center gap-1.5'
      aria-label={t('Active filters')}
    >
      {filters.map((filter) => (
        <Button
          key={filter.field}
          type='button'
          variant='secondary'
          className='h-7 max-w-full gap-1.5 rounded-md px-2 text-xs font-normal'
          onClick={() => props.onRemove(filter.field)}
          aria-label={`${t('Remove filter')}: ${filter.label}: ${filter.value}`}
          title={`${filter.label}: ${filter.value}`}
        >
          <span className='text-muted-foreground shrink-0'>{filter.label}</span>
          <span className='max-w-52 truncate'>{filter.value}</span>
          <X
            className='text-muted-foreground size-3 shrink-0'
            aria-hidden='true'
          />
        </Button>
      ))}
    </div>
  )
}
