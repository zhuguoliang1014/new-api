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
import { Upload01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { CircleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import {
  StatusBadge,
  dotColorMap,
  textColorMap,
  type StatusVariant,
} from '@/components/status-badge'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  formatRequestUpload,
  formatLogTime,
  getFirstResponseTimeColor,
  getResponseTimeColor,
  type RequestUpload,
} from '../lib/format'
import type { LogOtherData } from '../types'

/**
 * Softened fills for the full-height timing bar. The bar sits directly beside
 * dense numeric text, so the saturated `dotColorMap` tones (tuned for small
 * dots and badges) read as too high-contrast at that size; a translucent fill
 * keeps the status legible while matching the page's muted palette.
 */
const barColorMap: Record<StatusVariant, string> = {
  ...dotColorMap,
  success: 'bg-success/90',
  warning: 'bg-warning/80',
  danger: 'bg-destructive/80',
  neutral: 'bg-neutral/80',
}

interface TimingMetricsCellProps {
  useTimeSec: number
  completionTokens: number
  frtMs?: number
  upload?: RequestUpload | null
  isStream: boolean
  className?: string
  /**
   * `bar` (default) draws a full-height color segment beside the labels,
   * matching the dense desktop table. `dot` swaps that segment for small
   * status dots inline with each label, matching the lighter-weight status
   * indicator used elsewhere on the mobile card.
   */
  indicator?: 'bar' | 'dot'
  compact?: boolean
  alignValues?: boolean
  presentation?: 'metrics'
}

export function TimingMetricsCell(props: TimingMetricsCellProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const indicator = props.indicator ?? 'bar'
  const showFirstToken = props.isStream
  const firstTokenSeconds =
    props.frtMs != null && props.frtMs > 0 ? props.frtMs / 1000 : null
  const firstTokenVariant: StatusVariant =
    firstTokenSeconds == null
      ? 'neutral'
      : getFirstResponseTimeColor(firstTokenSeconds)
  const totalTimeVariant = getResponseTimeColor(
    props.useTimeSec,
    props.completionTokens
  )
  const firstTokenLabel =
    firstTokenSeconds == null
      ? t('N/A')
      : formatLogTime(firstTokenSeconds, !!props.upload)
  const totalTimeLabel = formatLogTime(props.useTimeSec, !!props.upload)

  if (props.presentation === 'metrics') {
    return (
      <dl className={cn('flex min-w-0 items-stretch gap-3', props.className)}>
        {showFirstToken && (
          <div className='min-w-0 flex-1'>
            <dt className='text-muted-foreground text-[10px]'>
              {t('First token')}
            </dt>
            <dd
              className={cn(
                'mt-0.5 text-[15px] font-semibold tabular-nums',
                textColorMap[firstTokenVariant]
              )}
            >
              {firstTokenLabel}
            </dd>
          </div>
        )}
        <div
          className={cn(
            'min-w-0 flex-1',
            showFirstToken && 'border-border/60 border-l pl-3'
          )}
        >
          <dt className='text-muted-foreground text-[10px]'>
            {t('Total time')}
          </dt>
          <dd
            className={cn(
              'mt-0.5 text-[15px] font-semibold tabular-nums',
              textColorMap[totalTimeVariant]
            )}
          >
            {totalTimeLabel}
          </dd>
        </div>
      </dl>
    )
  }

  const uploadLine = props.upload && (
    <span
      className='text-muted-foreground inline-flex items-center gap-1 text-[11px]! font-normal! whitespace-nowrap tabular-nums'
      title={t(
        'Gateway read time and request body size before decompression. Proxy buffering may shorten the measured time.'
      )}
    >
      <HugeiconsIcon
        icon={Upload01Icon}
        className='size-3 shrink-0'
        aria-hidden='true'
      />
      <span className={props.compact ? undefined : 'sr-only'}>
        {t('Upload')}
      </span>
      {formatRequestUpload(props.upload, locale)}
    </span>
  )
  const summary = props.upload && !props.compact && (
    <div className='flex flex-col items-start justify-center gap-0.5 text-xs leading-tight whitespace-nowrap tabular-nums'>
      {uploadLine}
      <div
        className='flex items-baseline gap-1.5'
        title={
          showFirstToken
            ? `${t('First token')} / ${t('Duration')}`
            : t('Duration')
        }
      >
        {showFirstToken && (
          <>
            <span className='sr-only'>{t('First token')}</span>
            <span className={textColorMap[firstTokenVariant]}>
              {firstTokenLabel}
            </span>
            <span className='text-muted-foreground/70' aria-hidden='true'>
              /
            </span>
          </>
        )}
        <span
          className={
            showFirstToken ? 'sr-only' : 'text-muted-foreground text-[11px]!'
          }
        >
          {t('Duration')}
        </span>
        <span className={textColorMap[totalTimeVariant]}>{totalTimeLabel}</span>
      </div>
      {props.completionTokens > 0 && props.useTimeSec > 0 && (
        <span className='text-muted-foreground inline-flex items-baseline gap-1.5 text-[11px]! font-normal!'>
          {t('Output TPS')}
          <span className='text-foreground'>
            {formatNumber(
              Math.round((props.completionTokens / props.useTimeSec) * 10) / 10,
              locale
            )}{' '}
            tok/s
          </span>
        </span>
      )}
    </div>
  )

  const labels = summary || (
    <div
      className={cn(
        'flex min-h-8 min-w-0 flex-col justify-center gap-0.5 text-xs leading-tight',
        props.alignValues &&
          'grid w-full grid-cols-[max-content_minmax(5ch,1fr)] content-center gap-x-2',
        props.compact &&
          'min-h-0 flex-row flex-wrap items-center justify-start gap-x-2.5 gap-y-1'
      )}
    >
      {props.compact && uploadLine}
      {showFirstToken && (
        <div
          className={cn(
            'flex items-baseline gap-1.5',
            props.alignValues && 'col-span-2 grid grid-cols-subgrid'
          )}
        >
          {indicator === 'dot' && (
            <span
              aria-hidden
              className={cn(
                'size-1.5 shrink-0 rounded-full',
                dotColorMap[firstTokenVariant]
              )}
            />
          )}
          <span className='text-muted-foreground shrink-0 text-[11px]! font-normal!'>
            {t('First token')}
          </span>
          <span
            className={cn(
              'tabular-nums',
              textColorMap[firstTokenVariant],
              props.alignValues && 'text-left'
            )}
          >
            {firstTokenLabel}
          </span>
        </div>
      )}
      <div
        className={cn(
          'flex items-baseline gap-1.5',
          props.alignValues && 'col-span-2 grid grid-cols-subgrid'
        )}
      >
        {indicator === 'dot' && (
          <span
            aria-hidden
            className={cn(
              'size-1.5 shrink-0 rounded-full',
              dotColorMap[totalTimeVariant]
            )}
          />
        )}
        <span className='text-muted-foreground shrink-0 text-[11px]! font-normal!'>
          {t('Duration')}
        </span>
        <span
          className={cn(
            'tabular-nums',
            textColorMap[totalTimeVariant],
            props.alignValues && 'text-left'
          )}
        >
          {totalTimeLabel}
        </span>
      </div>
    </div>
  )

  if (indicator === 'dot') {
    return (
      <div
        className={cn(
          'flex items-stretch',
          props.alignValues && 'min-w-24',
          props.className
        )}
      >
        {labels}
      </div>
    )
  }

  return (
    <div
      className={cn(
        'flex items-stretch gap-2',
        props.alignValues && 'min-w-24',
        props.className
      )}
    >
      <span
        aria-hidden
        className={cn(
          'flex w-1 shrink-0 flex-col overflow-hidden rounded-full',
          !showFirstToken && barColorMap[totalTimeVariant]
        )}
      >
        {showFirstToken && (
          <>
            <span className={cn('flex-1', barColorMap[firstTokenVariant])} />
            <span className={cn('flex-1', barColorMap[totalTimeVariant])} />
          </>
        )}
      </span>
      {labels}
    </div>
  )
}

interface StreamTpsCellProps {
  clientTransport?: 'websocket' | 'http'
  isStream: boolean
  compact?: boolean
  /** Task logs are asynchronous jobs; stream vs non-stream does not apply. */
  isTask?: boolean
  /** The task request returned its result inline, so it is a synchronous call. */
  isSyncTask?: boolean
  tokensPerSecond?: number | null
  hideSpeed?: boolean
  streamStatus?: LogOtherData['stream_status']
  className?: string
}

export function StreamTpsCell(props: StreamTpsCellProps) {
  const { t } = useTranslation()
  const showStreamError =
    props.isStream && props.streamStatus && props.streamStatus.status !== 'ok'
  const tpsLabel =
    props.tokensPerSecond != null
      ? `${Math.round(props.tokensPerSecond)} t/s`
      : '—'
  let streamLabel = props.isStream ? t('Stream') : t('Non-stream')
  if (props.isTask) {
    streamLabel = props.isSyncTask ? t('Sync') : t('Async')
  }

  return (
    <div
      className={cn(
        'flex shrink-0 flex-col items-start justify-center gap-0.5 text-xs leading-tight',
        props.compact && 'flex-row flex-wrap items-center gap-1.5',
        props.className
      )}
    >
      <span
        className={cn(
          'inline-flex items-center gap-1 font-medium',
          showStreamError ? 'text-destructive' : 'text-muted-foreground',
          props.isStream && !props.isTask && !showStreamError && 'text-info'
        )}
      >
        {streamLabel}
        {props.clientTransport === 'websocket' && !props.isTask && (
          <StatusBadge
            label='ws'
            variant='purple'
            type='badge'
            size='sm'
            copyable={false}
            title={t('Connected via WebSocket')}
            aria-label={t('Connected via WebSocket')}
            className='bg-chart-4/8 h-[18px] min-w-0 rounded-sm px-1.5 text-[11px]! leading-none font-medium! [&>span]:text-[11px]! [&>span]:leading-none'
          />
        )}
        {showStreamError && !props.compact && (
          <TooltipProvider>
            <Tooltip>
              <TooltipTrigger
                render={<CircleAlert className='text-destructive size-3' />}
              />
              <TooltipContent>
                <div className='space-y-0.5 text-xs'>
                  <p>
                    {t('Stream Status')}: {t('Error')}
                  </p>
                  <p>{props.streamStatus?.end_reason || 'unknown'}</p>
                  {(props.streamStatus?.error_count ?? 0) > 0 && (
                    <p>
                      {t('Soft Errors')}: {props.streamStatus?.error_count}
                    </p>
                  )}
                </div>
              </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        )}
      </span>
      {!props.hideSpeed &&
        (!props.compact ||
          (props.isStream && props.tokensPerSecond != null)) && (
          <span
            className='text-muted-foreground text-[11px]! font-normal! tabular-nums'
            data-table-text='secondary'
          >
            {tpsLabel}
          </span>
        )}
    </div>
  )
}
