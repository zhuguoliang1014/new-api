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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import { flexRender, type ColumnDef, type Row } from '@tanstack/react-table'
import { ArrowUp } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { TableCell, TableRow } from '@/components/ui/table'
import { useMediaQuery } from '@/hooks'
import { useTableUrlState } from '@/hooks/use-table-url-state'
import { createServerError } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import {
  COMMON_LOG_MOBILE_QUERY,
  DEFAULT_LOGS_DATA,
  LOG_TYPE_ALL_VALUE,
  LOG_TYPE_ENUM,
} from '../constants'
import type { UsageLog } from '../data/schema'
import type { LogFilterField } from '../hooks/use-common-log-actions'
import { useLogUpdates } from '../hooks/use-log-updates'
import { useColumnsByCategory } from '../lib/columns'
import { parseLogOther } from '../lib/format'
import { fetchLogsByCategory, isDisplayableLogType } from '../lib/utils'
import type { LogCategory } from '../types'
import { CommonLogActionsProvider } from './common-log-actions'
import { CommonLogsFilterBar } from './common-logs-filter-bar'
import { DetailsDialog } from './dialogs/details-dialog'
import { LogEventSummary } from './log-event-summary'
import { LogViewControls } from './log-view-controls'
import { TaskLogsFilterBar } from './task-logs-filter-bar'
import { UsageLogsMobileList } from './usage-logs-mobile-card'
import {
  useLogsViewScope,
  useUsageLogsContext,
  type LogsViewAccess,
} from './usage-logs-provider'

const route = getRouteApi('/_authenticated/usage-logs/$section')

const logTypeRowTint: Record<number, string> = {
  [LOG_TYPE_ENUM.ERROR]: 'bg-rose-50/40 dark:bg-rose-950/20',
  [LOG_TYPE_ENUM.REFUND]: 'bg-blue-50/30 dark:bg-blue-950/15',
}

// A no-output upstream failure is tinted apart from ordinary errors.
const emptyFailureRowTint = 'bg-amber-50 dark:bg-amber-950/30'

// Warning tint for logs where a quota conversion saturated (admin-only marker).
// Takes precedence over the per-type tint since it flags a billing anomaly.
const quotaSaturationRowTint = 'bg-amber-50/60 dark:bg-amber-950/25'

function getColumnVisibilityStorageKey(
  logCategory: LogCategory,
  viewAccess: LogsViewAccess
): string {
  return `usage-logs:${logCategory}:${viewAccess}:column-visibility`
}

function deserializeLogTypeFilter(value: unknown): unknown[] {
  let values: unknown[] = []
  if (Array.isArray(value)) {
    values = value
  } else if (value) {
    values = [value]
  }
  return values.filter((item) => String(item) !== LOG_TYPE_ALL_VALUE)
}

interface UsageLogsTableProps {
  logCategory: LogCategory
}

export function UsageLogsTable({ logCategory }: UsageLogsTableProps) {
  const { t } = useTranslation()
  const {
    isAdminView: isAdmin,
    isRootView: isRoot,
    viewAccess,
  } = useLogsViewScope()
  const isMobile = useMediaQuery(
    logCategory === 'common' ? COMMON_LOG_MOBILE_QUERY : '(max-width: 640px)'
  )
  const searchParams = route.useSearch()
  const navigate = route.useNavigate()
  const queryClient = useQueryClient()
  const accountId = useAuthStore((state) => state.auth.user?.id)
  const { userInfoDialogOpen, affinityDialogOpen } = useUsageLogsContext()
  const densityKey = `usage-logs:${accountId ?? 'guest'}:${viewAccess}:density`
  const savedCompact = useMemo(() => {
    try {
      return localStorage.getItem(densityKey) === 'compact'
    } catch {
      return false
    }
  }, [densityKey])
  const [density, setDensity] = useState<{
    key: string
    compact: boolean
  } | null>(null)
  const compact = density?.key === densityKey ? density.compact : savedCompact
  const getColumnClassName = useCallback(() => {
    if (logCategory !== 'common') return 'py-3.5'
    return compact ? 'py-1' : 'py-2'
  }, [logCategory, compact])

  const {
    columnFilters,
    onColumnFiltersChange,
    pagination,
    onPaginationChange,
    ensurePageInRange,
  } = useTableUrlState({
    search: route.useSearch(),
    navigate: route.useNavigate(),
    pagination: { defaultPage: 1, defaultPageSize: isMobile ? 20 : 100 },
    globalFilter: { enabled: false },
    columnFilters: [
      {
        columnId: 'created_at',
        searchKey: 'type',
        type: 'array' as const,
        deserialize: deserializeLogTypeFilter,
      },
      { columnId: 'model_name', searchKey: 'model', type: 'string' as const },
      { columnId: 'token_name', searchKey: 'token', type: 'string' as const },
      { columnId: 'group', searchKey: 'group', type: 'string' as const },
      ...(isAdmin
        ? [
            {
              columnId: 'channel',
              searchKey: 'channel',
              type: 'string' as const,
            },
            {
              columnId: 'username',
              searchKey: 'username',
              type: 'string' as const,
            },
          ]
        : []),
    ],
  })

  const queryKey = [
    'logs',
    logCategory,
    viewAccess,
    pagination.pageIndex + 1,
    pagination.pageSize,
    columnFilters,
    searchParams,
    t,
    accountId,
  ]
  const scopeKey = JSON.stringify([
    logCategory,
    viewAccess,
    accountId,
    pagination,
    columnFilters,
    searchParams,
  ])
  const [selected, setSelected] = useState<{
    scope: string
    id: number
  } | null>(null)
  const [liveState, setLiveState] = useState<{
    scope: string
    enabled: boolean
  } | null>(null)
  const live = liveState?.scope === scopeKey && liveState.enabled
  const { data, isLoading, isFetching, dataUpdatedAt } = useQuery({
    queryKey,
    refetchOnWindowFocus: logCategory !== 'common',
    refetchOnReconnect: logCategory !== 'common',
    queryFn: async () => {
      const result = await fetchLogsByCategory({
        logCategory,
        isAdmin,
        page: pagination.pageIndex + 1,
        pageSize: pagination.pageSize,
        searchParams,
        columnFilters,
      })

      if (!result?.success) {
        throw createServerError(result, t('Failed to load logs'))
      }

      return result.data || DEFAULT_LOGS_DATA
    },
    placeholderData: (previousData, previousQuery) => {
      if (
        previousQuery?.queryKey[1] === logCategory &&
        previousQuery.queryKey[2] === viewAccess &&
        previousQuery.queryKey[8] === accountId
      ) {
        return previousData
      }
      return undefined
    },
  })

  const logs = data?.items || []
  const commonLogs = logCategory === 'common' ? (logs as UsageLog[]) : []
  const selectedIndex =
    selected?.scope === scopeKey
      ? commonLogs.findIndex((log) => log.id === selected.id)
      : -1
  const selectedLog = commonLogs[selectedIndex]
  const actions = useMemo(
    () => ({
      mobile: isMobile,
      inspect: (log: UsageLog) => setSelected({ scope: scopeKey, id: log.id }),
      filter: (field: LogFilterField, value: string) => {
        if (!isAdmin && (field === 'channel' || field === 'username')) return
        void navigate({
          search: { ...searchParams, [field]: value, page: 1 },
        })
      },
    }),
    [scopeKey, isAdmin, navigate, searchParams, isMobile]
  )
  const updates = useLogUpdates({
    scopeKey,
    current: data,
    currentUpdatedAt: dataUpdatedAt,
    enabled: logCategory === 'common' && live && pagination.pageIndex === 0,
    paused: !!selectedLog || userInfoDialogOpen || affinityDialogOpen,
    fetchPage: async () => {
      const result = await fetchLogsByCategory({
        logCategory,
        isAdmin,
        page: 1,
        pageSize: pagination.pageSize,
        searchParams,
        columnFilters,
      })
      if (!result?.success) {
        throw createServerError(result, t('Failed to load logs'))
      }
      return result.data || DEFAULT_LOGS_DATA
    },
  })
  const columns = useColumnsByCategory(logCategory, isAdmin, isRoot)
  const isLoadingData = isLoading || (isFetching && !data)

  const { table } = useDataTable({
    data: logs as Record<string, unknown>[],
    columns: columns as ColumnDef<Record<string, unknown>>[],
    columnFilters,
    columnVisibilityStorageKey: getColumnVisibilityStorageKey(
      logCategory,
      viewAccess
    ),
    pagination,
    enableRowSelection: false,
    getRowId: logCategory === 'common' ? (row) => String(row.id) : undefined,
    onPaginationChange,
    onColumnFiltersChange,
    manualPagination: true,
    manualFiltering: true,
    totalCount: data?.total || 0,
    ensurePageInRange,
  })

  const isCommon = logCategory === 'common'
  function getRowClassName(row: Row<Record<string, unknown>>) {
    const logType = (row.original as Record<string, unknown>).type as
      | number
      | undefined
    let tintClass =
      isCommon && logType != null ? (logTypeRowTint[logType] ?? '') : ''
    if (isCommon) {
      const other = parseLogOther(
        ((row.original as Record<string, unknown>).other as string) ?? ''
      )
      if (other?.empty_failure) {
        tintClass = emptyFailureRowTint
      }
      if (isAdmin && other?.admin_info?.quota_saturation) {
        tintClass = quotaSaturationRowTint
      }
    }

    return cn(
      'transition-colors',
      tintClass,
      selectedLog?.id === row.original.id &&
        'bg-primary/5 ring-1 ring-inset ring-primary/20'
    )
  }

  return (
    <CommonLogActionsProvider value={actions}>
      <DataTablePage
        table={table}
        compactPagination={isMobile && isCommon}
        mobileMediaQuery={isCommon ? COMMON_LOG_MOBILE_QUERY : undefined}
        columns={columns as ColumnDef<Record<string, unknown>>[]}
        isLoading={isLoadingData}
        isFetching={isFetching}
        emptyTitle={t('No Logs Found')}
        emptyDescription={t(
          'No usage logs available. Logs will appear here once API calls are made.'
        )}
        skeletonKeyPrefix='usage-log-skeleton'
        applyHeaderSize
        getColumnClassName={getColumnClassName}
        pinnedColumns={
          isCommon
            ? [
                { columnId: 'created_at', side: 'left' },
                {
                  columnId: 'content',
                  side: 'right',
                  className: 'text-center',
                },
              ]
            : undefined
        }
        tableClassName={cn(
          '[&_[data-slot=table]]:text-[13px] [&_[data-slot=table]_td]:text-[13px]',
          isCommon
            ? 'rounded-xl! [&_[data-slot=table]_td]:font-normal [&_[data-slot=table]_th]:text-xs [&_[data-slot=table]_th]:font-medium [&_[data-slot=table]_th]:text-muted-foreground [&_[data-table-text=secondary]]:text-[11px]! [&_[data-table-text=secondary]_*]:text-[11px]! [&_[data-table-text=secondary]_*]:font-normal!'
            : '[&_[data-slot=table]_td_*]:text-[13px] [&_[data-slot=table]_th]:text-[13px] [&_[data-slot=table]_th_*]:text-[13px]',
          isCommon && (compact ? '[&_tbody>tr]:h-11' : '[&_tbody>tr]:h-14')
        )}
        tableHeaderClassName={
          isCommon ? 'z-20 bg-muted/30 [&_th]:h-10' : undefined
        }
        mobile={
          <UsageLogsMobileList
            table={table}
            isLoading={isLoadingData}
            logCategory={logCategory}
          />
        }
        toolbar={
          isCommon ? (
            <CommonLogsFilterBar
              table={table}
              controls={
                <LogViewControls
                  compact={compact}
                  hideDensity={isMobile}
                  onCompactChange={(value) => {
                    setDensity({ key: densityKey, compact: value })
                    try {
                      localStorage.setItem(
                        densityKey,
                        value ? 'compact' : 'comfortable'
                      )
                    } catch {
                      /* Preference storage is optional. */
                    }
                  }}
                  live={live}
                  onLiveChange={(enabled) =>
                    setLiveState({ scope: scopeKey, enabled })
                  }
                  paused={updates.paused}
                  liveDisabled={pagination.pageIndex !== 0}
                />
              }
              updates={
                live && (
                  <>
                    {updates.pending && (
                      <div
                        className='border-primary/20 bg-primary/5 flex items-center justify-between gap-3 rounded-lg border px-3 py-2'
                        role='status'
                      >
                        <span className='text-sm'>
                          {t('New logs available')}
                        </span>
                        <Button
                          size='sm'
                          variant='ghost'
                          className='text-primary h-7 gap-1.5'
                          onClick={() => {
                            if (!updates.pending) return
                            queryClient.setQueryData(queryKey, updates.pending)
                            void queryClient.invalidateQueries({
                              queryKey: ['usage-logs-stats'],
                            })
                          }}
                        >
                          <ArrowUp className='size-3.5' aria-hidden='true' />
                          {t('Show new logs')}
                        </Button>
                      </div>
                    )}
                    {updates.failed && (
                      <p className='text-warning text-xs' role='status'>
                        {t('Live updates unavailable. Use Search to refresh.')}
                      </p>
                    )}
                  </>
                )
              }
            />
          ) : (
            <TaskLogsFilterBar table={table} logCategory={logCategory} />
          )
        }
        getRowClassName={getRowClassName}
        renderRow={
          isCommon
            ? (row, helpers) => {
                const log = row.original as UsageLog
                if (isDisplayableLogType(log.type)) {
                  return helpers.renderDefaultRow()
                }
                const cells = row.getVisibleCells()
                const eventCells = cells.filter(
                  ({ column }) =>
                    !['created_at', 'channel', 'user', 'content'].includes(
                      column.id
                    )
                )
                const summary = <LogEventSummary log={log} />
                return (
                  <TableRow key={row.id} className={getRowClassName(row)}>
                    {cells.map((cell) => {
                      if (eventCells.includes(cell)) {
                        if (cell !== eventCells[0]) return null
                        return (
                          <TableCell
                            key={cell.id}
                            colSpan={eventCells.length}
                            className={helpers.getCellClassName(cell.column.id)}
                          >
                            {summary}
                          </TableCell>
                        )
                      }
                      return (
                        <TableCell
                          key={cell.id}
                          data-column-id={cell.column.id}
                          className={helpers.getCellClassName(cell.column.id)}
                        >
                          {flexRender(
                            cell.column.columnDef.cell,
                            cell.getContext()
                          )}
                          {eventCells.length === 0 &&
                            cell.column.id === 'created_at' &&
                            summary}
                        </TableCell>
                      )
                    })}
                  </TableRow>
                )
              }
            : undefined
        }
      />
      {isCommon && selectedLog && (
        <DetailsDialog
          log={selectedLog}
          isAdmin={isAdmin}
          isRoot={isRoot}
          open
          presentation='sheet'
          onOpenChange={(open) => {
            if (!open) setSelected(null)
          }}
          onPrevious={
            selectedIndex > 0
              ? () => actions.inspect(commonLogs[selectedIndex - 1])
              : undefined
          }
          onNext={
            selectedIndex < commonLogs.length - 1
              ? () => actions.inspect(commonLogs[selectedIndex + 1])
              : undefined
          }
        />
      )}
    </CommonLogActionsProvider>
  )
}
