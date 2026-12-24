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
import { flexRender, type Cell } from '@tanstack/react-table'
import { ChevronRight, KeyRound, CircleAlert, Filter } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { GroupBadge } from '@/components/group-badge'
import { StatusBadge } from '@/components/status-badge'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { toIntlLocale } from '@/i18n/languages'
import { getUserAvatarFallback, getUserAvatarStyle } from '@/lib/avatar'
import dayjs from '@/lib/dayjs'
import {
  formatLogQuota,
  formatTimestampToDate,
  formatNumber,
} from '@/lib/format'
import { cn } from '@/lib/utils'

import { LOG_TYPE_ENUM } from '../constants'
import type { UsageLog } from '../data/schema'
import {
  useCommonLogActions,
  type LogFilterField,
} from '../hooks/use-common-log-actions'
import {
  formatModelName,
  getLogClientTransport,
  getLogDuration,
  getRequestUpload,
  logTokenName,
  parseLogOther,
  renderLogContent,
} from '../lib/format'
import {
  getLogTypeConfig,
  isDisplayableLogType,
  isTimingLogType,
} from '../lib/utils'
import { ChannelAffinityButton } from './channel-affinity-button'
import { LogEventSummary } from './log-event-summary'
import { ModelBadge, ResponseModelDetails } from './model-badge'
import { StreamTpsCell, TimingMetricsCell } from './timing-metrics-cell'
import { useUsageLogsContext } from './usage-logs-provider'

type FieldName =
  | 'model'
  | 'cost'
  | 'user'
  | 'channel'
  | 'token'
  | 'group'
  | 'time'
type LogField = {
  label: string
  value: string
  visible: boolean
  sensitive?: boolean
  quickFilter?: { field: LogFilterField; value: string }
}

/** Mobile summaries use tappable fields; desktop tooltip cells cannot reveal full text on touch. */
export function CommonLogMobileCard<TData>(props: {
  log: UsageLog
  cells: Map<string, Cell<TData, unknown>>
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const context = useUsageLogsContext()
  const actions = useCommonLogActions()
  const [selectedField, setSelectedField] = useState<FieldName | null>(null)
  const [filtersOpen, setFiltersOpen] = useState(false)
  const log = props.log
  const other = parseLogOther(log.other)
  const affinity = other?.admin_info?.channel_affinity
  const displayable = isDisplayableLogType(log.type)
  const timing = isTimingLogType(log.type)
  const model = formatModelName(log)
  const config = getLogTypeConfig(log.type, other)
  const group = log.group || other?.group || ''
  const fields: Record<FieldName, LogField> = {
    model: {
      label: t('Model'),
      value: model.name,
      visible: displayable && props.cells.has('model_name') && !!model.name,
      quickFilter: { field: 'model', value: log.model_name },
    },
    cost: {
      label: t('Cost'),
      value: formatLogQuota(log.quota),
      visible: displayable && props.cells.has('quota'),
    },
    time: {
      label: t('Time'),
      value: formatTimestampToDate(log.created_at),
      visible: props.cells.has('created_at'),
    },
    user: {
      label: t('User'),
      value: log.username,
      visible: props.cells.has('user') && !!log.username,
      sensitive: true,
      quickFilter: { field: 'username', value: log.username },
    },
    channel: {
      label: t('Channel'),
      value: [log.channel_name, `#${log.channel}`].filter(Boolean).join(' '),
      visible: displayable && props.cells.has('channel'),
      sensitive: true,
      quickFilter:
        log.channel > 0
          ? { field: 'channel', value: String(log.channel) }
          : undefined,
    },
    token: {
      label: t('Token'),
      value: logTokenName(log, t),
      visible: displayable && props.cells.has('token_name') && !!log.token_name,
      sensitive: true,
      quickFilter: { field: 'token', value: log.token_name },
    },
    group: {
      label: t('Group'),
      value: group,
      visible: displayable && props.cells.has('token_name') && !!group,
      sensitive: true,
    },
  }
  const selected = selectedField ? fields[selectedField] : undefined
  const activeField =
    selected?.visible && (!selected.sensitive || context.sensitiveVisible)
      ? selected
      : undefined
  const metadata: FieldName[] = ['user', 'channel', 'token', 'group']
  const visibleMetadata = metadata.filter((id) => fields[id].visible)
  const costCell = props.cells.get('quota')
  const contentCell = props.cells.get('content')
  const channelCell = props.cells.get('channel')
  const cacheRead = other?.cache_tokens || 0
  const cacheWrite =
    (other?.cache_creation_tokens_5m || 0) +
      (other?.cache_creation_tokens_1h || 0) ||
    other?.cache_creation_tokens ||
    0
  const showTokens =
    displayable &&
    props.cells.has('prompt_tokens') &&
    (log.prompt_tokens > 0 ||
      log.completion_tokens > 0 ||
      cacheRead > 0 ||
      cacheWrite > 0)

  const duration = getLogDuration(log, other)
  const hasStreamIssue = !!(
    log.is_stream &&
    other?.stream_status?.status &&
    other.stream_status.status !== 'ok'
  )
  let issue: string | undefined
  if (hasStreamIssue) {
    issue =
      other?.stream_status?.end_error ||
      other?.stream_status?.end_reason ||
      t('Error')
  } else if (log.type === LOG_TYPE_ENUM.ERROR) {
    issue = renderLogContent(other, t) || log.content || undefined
  } else if (log.type === LOG_TYPE_ENUM.REFUND) {
    issue = other?.reason
  }
  const openUser = () => {
    context.setSelectedUserId(log.user_id)
    context.setUserInfoDialogOpen(true)
  }
  const filters = Object.values(fields).filter(
    (field) =>
      field.visible &&
      field.quickFilter?.value &&
      (!field.sensitive || context.sensitiveVisible)
  )
  const typeBadge = (
    <StatusBadge
      label={t(config.label)}
      variant={config.color === 'default' ? 'neutral' : config.color}
      copyable={false}
      showDot
      className='h-5 px-0 text-xs'
    />
  )
  const timeButton = (
    <Button
      variant='ghost'
      aria-label={`${t('Time')}: ${fields.time.value}`}
      aria-haspopup='dialog'
      onClick={() => setSelectedField('time')}
      className='text-muted-foreground h-auto min-h-5 p-0 text-xs font-normal tabular-nums'
    >
      {dayjs.unix(log.created_at).format('MM-DD HH:mm:ss')}
    </Button>
  )
  return (
    <div className='min-w-0 space-y-2.5 text-sm leading-5'>
      {displayable ? (
        <>
          <div className='grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1'>
            {fields.model.visible && (
              <div className='col-start-1 row-start-1 min-w-0'>
                <ModelBadge
                  modelName={model.name}
                  actualModel={model.actualModel}
                  responseModel={model.responseModel}
                  wrapText
                  onInspect={() => setSelectedField('model')}
                />
              </div>
            )}
            {fields.time.visible && (
              <div
                data-slot='log-type-time'
                className='col-start-1 row-start-2 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5'
              >
                {typeBadge}
                {timeButton}
              </div>
            )}
            {fields.cost.visible && costCell && (
              <div className='col-start-2 row-span-2 row-start-1 max-w-full min-w-0 justify-self-end text-right [overflow-wrap:anywhere] [&_.inline-flex]:h-auto [&_.inline-flex]:max-w-full [&_.inline-flex]:flex-wrap [&_div.inline-flex]:min-h-6 [&>div]:items-end'>
                {flexRender(
                  costCell.column.columnDef.cell,
                  costCell.getContext()
                )}
              </div>
            )}
          </div>
          {issue && (
            <div
              role='note'
              aria-label={hasStreamIssue ? t('Stream Status') : t(config.label)}
              className={cn(
                'flex min-w-0 items-start gap-1.5 text-xs',
                hasStreamIssue || log.type === LOG_TYPE_ENUM.ERROR
                  ? 'text-destructive'
                  : 'text-muted-foreground'
              )}
            >
              <CircleAlert
                className='mt-0.5 size-3.5 shrink-0'
                aria-hidden='true'
              />
              <p className='line-clamp-2 min-w-0 [overflow-wrap:anywhere]'>
                {hasStreamIssue && (
                  <span className='me-1'>
                    {t('Stream Status')}: {t('Error')}
                  </span>
                )}
                {context.sensitiveVisible ? issue : '••••'}
              </p>
            </div>
          )}
          {timing &&
            (props.cells.has('is_stream') || props.cells.has('use_time')) && (
              <div
                data-slot='log-performance-line'
                className='border-border/50 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 border-y py-1.5 text-xs'
              >
                {props.cells.has('is_stream') && (
                  <StreamTpsCell
                    clientTransport={getLogClientTransport(other)}
                    compact
                    isStream={log.is_stream}
                    isTask={other?.is_task === true}
                    isSyncTask={other?.task_sync === true}
                    tokensPerSecond={
                      log.is_stream &&
                      !other?.is_task &&
                      duration > 0 &&
                      log.completion_tokens > 0
                        ? log.completion_tokens / duration
                        : null
                    }
                    streamStatus={other?.stream_status}
                  />
                )}
                {props.cells.has('use_time') && (
                  <TimingMetricsCell
                    useTimeSec={duration}
                    upload={getRequestUpload(other)}
                    completionTokens={log.completion_tokens}
                    frtMs={other?.frt}
                    isStream={log.is_stream}
                    indicator='bar'
                    compact
                    className='max-w-full'
                  />
                )}
              </div>
            )}
          {visibleMetadata.length > 0 && (
            <div className='grid min-w-0 grid-cols-2 gap-x-4 gap-y-0.5'>
              {visibleMetadata.map((id) => {
                const field = fields[id]
                let fieldContent = (
                  <span className='truncate'>{field.value}</span>
                )
                if (id === 'group') {
                  fieldContent = (
                    <GroupBadge
                      group={field.value}
                      type='text'
                      showDot={false}
                      className='text-foreground max-w-full p-0 text-[13px] font-normal'
                    />
                  )
                } else if (id === 'token') {
                  fieldContent = (
                    <StatusBadge
                      label={field.value}
                      copyable={false}
                      icon={KeyRound}
                      type='text'
                      showDot={false}
                      className='text-foreground max-w-full p-0 text-[13px] font-normal'
                    />
                  )
                }
                return (
                  <div key={id} className='flex min-w-0 items-center gap-2'>
                    <span className='text-muted-foreground max-w-[40%] shrink-0 text-xs [overflow-wrap:anywhere]'>
                      {id === 'user' ? (
                        <Avatar className='ring-border/60 size-6 shrink-0 ring-1'>
                          <AvatarFallback
                            className='text-[11px] font-semibold'
                            style={
                              context.sensitiveVisible
                                ? getUserAvatarStyle(log.username)
                                : undefined
                            }
                          >
                            {context.sensitiveVisible
                              ? getUserAvatarFallback(log.username)
                              : '•'}
                          </AvatarFallback>
                        </Avatar>
                      ) : (
                        field.label
                      )}
                    </span>
                    {context.sensitiveVisible ? (
                      <Button
                        variant='ghost'
                        aria-label={`${field.label}: ${field.value}`}
                        aria-haspopup='dialog'
                        onClick={() =>
                          id === 'user' ? openUser() : setSelectedField(id)
                        }
                        className='text-foreground h-auto min-h-8 min-w-0 flex-1 shrink justify-start px-0 py-1 text-left text-[13px] font-normal'
                      >
                        {fieldContent}
                      </Button>
                    ) : (
                      <span className='min-w-0 py-1.5'>••••</span>
                    )}
                    {id === 'channel' &&
                      context.sensitiveVisible &&
                      affinity && <ChannelAffinityButton affinity={affinity} />}
                  </div>
                )
              })}
            </div>
          )}
          {showTokens && (
            <div className='text-muted-foreground flex flex-wrap gap-x-3 gap-y-1 text-xs [overflow-wrap:anywhere]'>
              <span>
                {t('Input')}{' '}
                <span className='text-foreground tabular-nums'>
                  {formatNumber(log.prompt_tokens, locale)}
                </span>
              </span>
              <span>
                {t('Output')}{' '}
                <span className='text-foreground tabular-nums'>
                  {formatNumber(log.completion_tokens, locale)}
                </span>
              </span>
              {cacheRead > 0 && (
                <span>
                  {t('Cache')} ↓ {formatNumber(cacheRead, locale)}
                </span>
              )}
              {cacheWrite > 0 && (
                <span>
                  {t('Cache')} ↑ {formatNumber(cacheWrite, locale)}
                </span>
              )}
            </div>
          )}
        </>
      ) : (
        <>
          {fields.time.visible && (
            <div className='flex items-center justify-between gap-2'>
              {typeBadge}
              {timeButton}
            </div>
          )}
          <LogEventSummary log={log} />
          {fields.user.visible &&
            (context.sensitiveVisible ? (
              <Button
                variant='ghost'
                className='h-auto gap-1.5 p-0 text-xs font-normal'
                aria-label={`${fields.user.label}: ${log.username}`}
                onClick={openUser}
              >
                <Avatar className='size-5'>
                  <AvatarFallback style={getUserAvatarStyle(log.username)}>
                    {getUserAvatarFallback(log.username)}
                  </AvatarFallback>
                </Avatar>
                {log.username}
              </Button>
            ) : (
              <span>••••</span>
            ))}
        </>
      )}
      {(contentCell || (actions && filters.length > 0)) && (
        <div className='flex min-w-0 items-center gap-1 border-t pt-1'>
          {contentCell && (
            <div className='flex min-w-0 flex-1 items-center gap-1 [&_button]:min-h-8 [&_button]:max-w-full [&_button>span]:line-clamp-2 [&_button>span]:[overflow-wrap:anywhere] [&_button>span]:whitespace-normal'>
              {flexRender(
                contentCell.column.columnDef.cell,
                contentCell.getContext()
              )}
              <ChevronRight
                aria-hidden='true'
                className='text-muted-foreground size-3.5 shrink-0'
              />
            </div>
          )}
          {contentCell && log.request_id && (
            <CopyButton
              value={log.request_id}
              aria-label={`${t('Request ID')}: ${log.request_id}`}
              tooltip={`${t('Copy')} ${t('Request ID')}`}
              size='icon'
              className='text-muted-foreground size-8'
            />
          )}
          {actions && filters.length > 0 && (
            <Popover open={filtersOpen} onOpenChange={setFiltersOpen}>
              <PopoverTrigger
                render={
                  <Button
                    variant='ghost'
                    size='icon'
                    className='text-muted-foreground size-8'
                    aria-label={`${t('Filter')} · #${log.id}`}
                  />
                }
              >
                <Filter className='size-3.5' />
              </PopoverTrigger>
              <PopoverContent className='w-auto max-w-[85vw] p-1'>
                {filters.map(
                  ({ label, quickFilter }) =>
                    quickFilter && (
                      <Button
                        key={quickFilter.field}
                        variant='ghost'
                        className='flex w-full justify-start text-xs'
                        aria-label={`${t('Filter')}: ${label} · ${quickFilter.value}`}
                        onClick={() => {
                          setFiltersOpen(false)
                          actions.filter(quickFilter.field, quickFilter.value)
                        }}
                      >
                        {label} ·{' '}
                        <span className='truncate'>{quickFilter.value}</span>
                      </Button>
                    )
                )}
              </PopoverContent>
            </Popover>
          )}
        </div>
      )}
      <Dialog
        open={!!activeField}
        onOpenChange={(open) => {
          if (!open) setSelectedField(null)
        }}
        title={activeField?.label ?? t('Details')}
        contentClassName='max-sm:top-auto max-sm:bottom-0 max-sm:max-h-[85dvh] max-sm:max-w-full max-sm:translate-y-0 max-sm:rounded-b-none max-sm:rounded-t-2xl max-sm:pb-[max(1rem,env(safe-area-inset-bottom))] [&_[data-slot=dialog-close]]:size-11'
        footer={
          activeField && (
            <CopyButton
              value={activeField.value}
              variant='default'
              size='default'
              className='min-h-11 w-full'
            >
              {t('Copy')}
            </CopyButton>
          )
        }
      >
        {activeField && (
          <div className='space-y-4'>
            <p className='bg-muted rounded-lg p-4 text-base [overflow-wrap:anywhere] whitespace-pre-wrap'>
              {activeField.value}
            </p>
            {selectedField === 'model' && model.responseModel && (
              <ResponseModelDetails observation={model.responseModel} />
            )}
            {selectedField === 'model' &&
              !model.responseModel &&
              model.actualModel && (
                <div className='space-y-2'>
                  <p className='text-muted-foreground'>{t('Actual Model')}</p>
                  <p className='text-base [overflow-wrap:anywhere]'>
                    {model.actualModel}
                  </p>
                  <CopyButton value={model.actualModel} />
                </div>
              )}
            {selectedField === 'channel' && channelCell && (
              <div>
                {flexRender(
                  channelCell.column.columnDef.cell,
                  channelCell.getContext()
                )}
              </div>
            )}
          </div>
        )}
      </Dialog>
    </div>
  )
}
