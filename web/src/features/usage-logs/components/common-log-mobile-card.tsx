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
import { ChevronRight, KeyRound, CircleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { GroupBadge } from '@/components/group-badge'
import { StatusBadge } from '@/components/status-badge'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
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
import { getEndpointLabelKey } from '../lib/endpoint'
import {
  formatModelName,
  getLogClientTransport,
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
import { LogQuickFilter } from './common-log-actions'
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
  const log = props.log
  const other = parseLogOther(log.other)
  const affinity = other?.admin_info?.channel_affinity
  const displayable = isDisplayableLogType(log.type)
  const timing = isTimingLogType(log.type)
  const model = formatModelName(log)
  const config = getLogTypeConfig(log.type)
  const group = log.group || other?.group || ''
  const fields: Record<FieldName, LogField> = {
    model: {
      label: t('Model'),
      value: model.name,
      visible: displayable && props.cells.has('model_name') && !!model.name,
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
  const metadata: FieldName[] = ['channel', 'token', 'user', 'group']
  const visibleMetadata = metadata.filter((id) => fields[id].visible)
  const costCell = props.cells.get('quota')
  const billingSourceCell = props.cells.get('billing_source')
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
  const showTiming = timing && props.cells.has('use_time')
  const throughput =
    props.cells.has('is_stream') &&
    log.is_stream &&
    !other?.is_task &&
    log.use_time > 0 &&
    log.completion_tokens > 0
      ? Math.round(log.completion_tokens / log.use_time)
      : null

  return (
    <div className='min-w-0 space-y-2.5 text-sm leading-5'>
      <div
        className='flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1'
        data-slot='log-request-heading'
      >
        <div className='flex min-w-0 flex-wrap items-center gap-2'>
          <StatusBadge
            label={t(config.label)}
            variant={config.color === 'default' ? 'neutral' : config.color}
            type='text'
            copyable={false}
            className={cn(
              'h-6 p-0 text-xs',
              log.type === LOG_TYPE_ENUM.CONSUME
                ? 'font-normal'
                : 'font-semibold'
            )}
          />
          {hasStreamIssue && (
            <span className='text-destructive text-xs font-semibold'>
              {t('Stream Status')}: {t('Error')}
            </span>
          )}
        </div>
        {fields.time.visible && (
          <Button
            variant='ghost'
            aria-label={`${t('Time')}: ${fields.time.value}`}
            aria-haspopup='dialog'
            onClick={() => setSelectedField('time')}
            className='text-foreground h-auto min-h-7 shrink-0 px-0 py-0 text-[13px] font-medium tabular-nums'
          >
            {dayjs.unix(log.created_at).format('MM-DD HH:mm:ss')}
          </Button>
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
            {issue}
          </p>
        </div>
      )}
      {(fields.model.visible || (timing && props.cells.has('is_stream'))) && (
        <div
          className='flex min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-1'
          data-slot='log-request-context'
        >
          {fields.model.visible && (
            <div className='flex min-w-0 flex-[1_1_12rem] items-center gap-1'>
              <div className='min-w-0'>
                <ModelBadge
                  modelName={model.name}
                  actualModel={model.actualModel}
                  responseModel={model.responseModel}
                  wrapText
                  className='text-muted-foreground border-0 bg-transparent px-0 text-xs [&_span]:font-normal [&_svg]:size-3.5'
                  onInspect={() => setSelectedField('model')}
                />
              </div>
              <LogQuickFilter
                inCard
                field='model'
                value={log.model_name}
                label={fields.model.label}
              />
            </div>
          )}
          {timing && props.cells.has('is_stream') && (
            <StreamTpsCell
              clientTransport={getLogClientTransport(other)}
              compact
              className='min-w-0 shrink-0 text-[11px]'
              isStream={log.is_stream}
              isTask={other?.is_task === true}
              isSyncTask={other?.task_sync === true}
              streamStatus={other?.stream_status}
            />
          )}
        </div>
      )}
      {showTiming && (
        <div
          className='border-border/60 flex min-w-0 items-stretch gap-3 border-y py-2.5'
          data-slot='log-performance'
        >
          <TimingMetricsCell
            useTimeSec={log.use_time}
            completionTokens={log.completion_tokens}
            frtMs={other?.frt}
            isStream={log.is_stream}
            presentation='metrics'
            className={cn(
              'min-w-0',
              throughput != null ? 'flex-[2]' : 'flex-1'
            )}
          />
          {throughput != null && (
            <dl className='border-border/60 flex min-w-0 flex-1 flex-col justify-center border-l pl-3'>
              <dt className='text-muted-foreground text-[10px]'>
                {t('Output speed')}
              </dt>
              <dd className='text-foreground mt-0.5 text-[15px] font-semibold tabular-nums'>
                {formatNumber(throughput, locale)}
                <span className='text-muted-foreground ml-1 text-[10px] font-normal'>
                  t/s
                </span>
              </dd>
            </dl>
          )}
        </div>
      )}
      {visibleMetadata.length > 0 && (
        <div className='grid min-w-0 grid-cols-2 gap-x-3 gap-y-0.5'>
          {visibleMetadata.map((id) => {
            const field = fields[id]
            const showAffinity =
              id === 'channel' && !!affinity && context.sensitiveVisible
            let fieldContent = <span className='truncate'>{field.value}</span>
            if (id === 'channel' && log.channel > 0) {
              fieldContent = (
                <span className='flex min-w-0 items-baseline gap-1'>
                  <StatusBadge
                    label={`#${log.channel}`}
                    autoColor={String(log.channel)}
                    type='text'
                    copyable={false}
                    className='shrink-0 p-0 font-medium tabular-nums'
                  />
                  {log.channel_name && (
                    <span className='max-w-full truncate'>
                      {log.channel_name}
                    </span>
                  )}
                </span>
              )
            } else if (id === 'group') {
              fieldContent = (
                <GroupBadge
                  group={field.value}
                  type='text'
                  className='max-w-full p-0 text-xs'
                />
              )
            } else if (id === 'token') {
              fieldContent = (
                <StatusBadge
                  label={field.value}
                  copyable={false}
                  icon={KeyRound}
                  type='text'
                  className='text-foreground [&>svg]:text-muted-foreground max-w-full p-0 text-xs [&>svg]:size-3'
                />
              )
            }
            return (
              <div key={id} className='flex min-w-0 items-center gap-1'>
                <span
                  className={cn(
                    'text-muted-foreground max-w-[40%] shrink-0 text-xs [overflow-wrap:anywhere]',
                    showAffinity && 'max-[400px]:sr-only'
                  )}
                >
                  {id === 'user' ? (
                    <Avatar className='size-5 shrink-0'>
                      <AvatarFallback
                        className='bg-muted text-muted-foreground text-[10px] font-semibold'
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
                    onClick={() => {
                      if (id === 'user') {
                        context.setSelectedUserId(log.user_id)
                        context.setUserInfoDialogOpen(true)
                        return
                      }
                      setSelectedField(id)
                    }}
                    className={cn(
                      'text-foreground h-auto min-h-8 min-w-0 shrink justify-start px-0 py-1 text-left text-xs font-normal',
                      !showAffinity && 'flex-1'
                    )}
                  >
                    {fieldContent}
                  </Button>
                ) : (
                  <span className='min-w-0 py-1.5'>••••</span>
                )}
                {showAffinity && <ChannelAffinityButton affinity={affinity} />}
                {context.sensitiveVisible && field.quickFilter && (
                  <div className='ms-auto flex shrink-0'>
                    <LogQuickFilter
                      inCard
                      label={field.label}
                      {...field.quickFilter}
                    />
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
      {showTokens && (
        <div
          className='text-muted-foreground flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-0.5 text-[11px]'
          data-slot='log-token-summary'
        >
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
              {t('Cache')} ↓{' '}
              <span className='tabular-nums'>
                {formatNumber(cacheRead, locale)}
              </span>
            </span>
          )}
          {cacheWrite > 0 && (
            <span>
              {t('Cache')} ↑ {formatNumber(cacheWrite, locale)}
            </span>
          )}
        </div>
      )}
      {((fields.cost.visible && costCell) ||
        (billingSourceCell && displayable) ||
        (props.cells.has('endpoint') && other?.endpoint)) && (
        <div
          className='border-border/50 flex min-w-0 flex-wrap items-start justify-between gap-3 border-t pt-2'
          data-slot='log-billing-summary'
        >
          {fields.cost.visible && costCell && (
            <div className='flex max-w-full min-w-0 items-baseline gap-2'>
              <span className='text-muted-foreground shrink-0 text-xs'>
                {t('Cost')}
              </span>
              <div className='max-w-full min-w-0 [overflow-wrap:anywhere] [&_.inline-flex]:h-auto [&_.inline-flex]:max-w-full [&_.inline-flex]:flex-wrap'>
                {flexRender(
                  costCell.column.columnDef.cell,
                  costCell.getContext()
                )}
              </div>
            </div>
          )}
          {((billingSourceCell && displayable) ||
            (props.cells.has('endpoint') && other?.endpoint)) && (
            <div className='[&_[data-slot=status-badge]]:text-foreground ml-auto flex min-w-0 flex-col items-end gap-1 text-right text-xs leading-5 [&_*]:text-xs! [&_*]:leading-5! [&_*]:font-normal!'>
              {billingSourceCell && displayable && (
                <div className='flex flex-wrap items-baseline justify-end gap-x-1.5'>
                  <span className='text-muted-foreground'>
                    {t('Billing method')}
                  </span>
                  {flexRender(
                    billingSourceCell.column.columnDef.cell,
                    billingSourceCell.getContext()
                  )}
                </div>
              )}
              {props.cells.has('endpoint') && other?.endpoint && (
                <span className='text-muted-foreground max-w-full [overflow-wrap:anywhere]'>
                  {t('Network route')}: {t(getEndpointLabelKey(other.endpoint))}
                </span>
              )}
            </div>
          )}
        </div>
      )}
      {contentCell && (
        <div
          className='border-border/50 flex min-w-0 items-center justify-between gap-2 border-t pt-1.5'
          data-slot='log-request-actions'
        >
          {log.request_id ? (
            <CopyButton
              value={log.request_id}
              aria-label={`${t('Request ID')}: ${log.request_id}`}
              tooltip={`${t('Copy')} ${t('Request ID')}`}
              size='sm'
              className='text-muted-foreground h-8 min-w-0 shrink justify-start gap-1.5 px-0 text-[10px] font-normal'
              iconClassName='size-3 shrink-0'
            >
              <span className='min-w-0 truncate tabular-nums'>
                {log.request_id}
              </span>
            </CopyButton>
          ) : (
            <span className='text-muted-foreground text-[10px] tabular-nums'>
              #{log.id}
            </span>
          )}
          <div className='ml-auto flex max-w-full min-w-0 items-center gap-1 [&_button]:min-h-8 [&_button]:w-auto [&_button]:max-w-full [&_button]:text-xs'>
            {actions ? (
              <Button
                variant='ghost'
                aria-label={t('View details')}
                onClick={() => actions.inspect(log)}
                className='h-8 gap-1 px-1.5 text-xs font-normal'
              >
                {t('Details')}
                <ChevronRight className='size-3.5' aria-hidden='true' />
              </Button>
            ) : (
              flexRender(
                contentCell.column.columnDef.cell,
                contentCell.getContext()
              )
            )}
          </div>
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
            {selectedField === 'user' && (
              <Button
                variant='outline'
                className='min-h-11'
                onClick={() => {
                  setSelectedField(null)
                  context.setSelectedUserId(log.user_id)
                  context.setUserInfoDialogOpen(true)
                }}
              >
                {t('User Information')}
              </Button>
            )}
          </div>
        )}
      </Dialog>
    </div>
  )
}
