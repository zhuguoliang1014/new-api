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
import { useTranslation } from 'react-i18next'

import type { UsageLog } from '../data/schema'
import {
  parseLogOther,
  renderAuditContent,
  renderLogContent,
} from '../lib/format'
import { useUsageLogsContext } from './usage-logs-provider'

export function LogEventSummary({ log }: { log: UsageLog }) {
  const { t } = useTranslation()
  const { sensitiveVisible } = useUsageLogsContext()
  const other = parseLogOther(log.other)
  const text =
    renderAuditContent(other, t) || renderLogContent(other, t) || log.content
  if (!text) return null
  return (
    <span className='text-foreground line-clamp-2 max-w-prose text-[13px] leading-5 [overflow-wrap:anywhere] whitespace-normal'>
      {sensitiveVisible ? text : '••••'}
    </span>
  )
}
