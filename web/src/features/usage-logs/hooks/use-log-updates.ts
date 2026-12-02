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
import { useQuery } from '@tanstack/react-query'
import { useSyncExternalStore } from 'react'

import type { GetLogsResponse } from '../types'

export type LogPage = Pick<
  NonNullable<GetLogsResponse['data']>,
  'items' | 'total'
>

function subscribeSelection(listener: () => void) {
  document.addEventListener('selectionchange', listener)
  return () => document.removeEventListener('selectionchange', listener)
}
function selectionActive() {
  return window.getSelection()?.isCollapsed === false
}

export function useLogUpdates(props: {
  scopeKey: string
  enabled: boolean
  paused: boolean
  current: LogPage | undefined
  currentUpdatedAt: number
  fetchPage: () => Promise<LogPage>
}) {
  const selecting = useSyncExternalStore(
    subscribeSelection,
    selectionActive,
    () => false
  )
  const paused = props.paused || selecting
  const query = useQuery({
    queryKey: ['usage-log-updates', props.scopeKey],
    queryFn: props.fetchPage,
    enabled: props.enabled && !!props.current && !paused,
    refetchInterval: props.enabled && !paused ? 15_000 : false,
    refetchOnWindowFocus: false,
    retry: false,
  })
  const latestId = Math.max(
    0,
    ...(props.current?.items.map((item) => item.id) ?? [])
  )
  const hasNewLogs =
    query.dataUpdatedAt > props.currentUpdatedAt &&
    !!query.data?.items.some((item) => item.id > latestId)
  return {
    pending: hasNewLogs ? query.data : undefined,
    paused,
    failed: query.isError,
  }
}
