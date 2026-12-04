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
import {
  CrownIcon,
  Wallet01Icon,
  Wrench01Icon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { Badge } from '@/components/ui/badge'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatLogQuota } from '@/lib/format'

import {
  getBillingSourceLabelKey,
  getBillingRatio,
  getPlanDisplayRatio,
} from '../lib/billing-source'
import { getEndpointLabelKey } from '../lib/endpoint'
import { hasToolSurcharge } from '../lib/format'
import type { LogOtherData } from '../types'

interface LogCostDisplayProps {
  quota: number
  other: LogOtherData | null
  showBillingSource?: boolean
  showBillingMethod?: boolean
  showSourceIcon?: boolean
  showSubscriptionEquivalent?: boolean
}

function ToolSurchargeMarker() {
  const { t } = useTranslation()
  const label = t('Includes tool-call surcharge')

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Badge
            variant='warning'
            className='h-5 min-w-5 cursor-help gap-0 rounded-full px-1'
            role='img'
            aria-label={label}
            tabIndex={0}
            data-tool-surcharge-indicator='true'
          >
            <HugeiconsIcon
              icon={Wrench01Icon}
              strokeWidth={2}
              aria-hidden='true'
            />
            <span
              className='text-[9px] leading-none font-bold'
              aria-hidden='true'
            >
              +
            </span>
          </Badge>
        }
      />
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  )
}

function formatMultiplier(ratio: number, decimalsLimit = 3): string {
  // Retain the existing three-decimal truncation without floating-point rounding.
  const [integer, fraction = ''] = ratio
    .toLocaleString('en-US', {
      useGrouping: false,
      maximumSignificantDigits: 21,
    })
    .split('.')
  const decimals = fraction.slice(0, decimalsLimit).replace(/0+$/, '')
  return decimals ? `${integer}.${decimals}` : integer
}

export function LogCostDisplay(props: LogCostDisplayProps) {
  const { t } = useTranslation()
  const billingRatio = getBillingRatio(props.other)
  const planRatio = getPlanDisplayRatio(props.other)
  const displayRatio = planRatio ?? billingRatio.value
  const ratioLabel =
    planRatio != null ? t('Plan multiplier') : t(billingRatio.labelKey)
  let ratioCaption = t('Group')
  if (planRatio != null) {
    ratioCaption = t('Plan')
  } else if (billingRatio.restricted) {
    ratioCaption = t('Multiplier')
  } else if (billingRatio.labelKey === 'User Exclusive Ratio') {
    ratioCaption = t('Personal')
  }
  const ratioExplanation = billingRatio.restricted
    ? t(
        'The plan discount is already included in the credited quota. Usage is deducted at {{ratio}}x without applying the purchase multiplier again.',
        { ratio: billingRatio.value }
      )
    : ratioLabel
  const endpointRatio = props.other?.endpoint
    ? (props.other.endpoint_ratio ?? 1)
    : undefined
  const isSubscription = props.other?.billing_source === 'subscription'
  const billingMethod =
    props.showBillingMethod && getBillingSourceLabelKey(props.other)
  const showToolSurcharge = hasToolSurcharge(props.other)
  const quota = isSubscription
    ? (props.other?.subscription_consumed ?? props.quota)
    : props.quota
  const purchaseRatio =
    props.showSubscriptionEquivalent && getPlanDisplayRatio(props.other) != null
      ? props.other?.subscription_purchase_ratio
      : undefined
  // The deducted quota already includes the request's billing multiplier.
  // Only apply the purchase rate to show its equivalent monetary cost.
  const equivalentQuota =
    purchaseRatio != null ? quota * purchaseRatio : undefined
  let source: string | undefined

  // A log billed to a subscription always names its funding source: that
  // subscription may have expired since, and the viewer may hold no active
  // plan today. Only the wallet marker is contextual and follows
  // showBillingSource.
  if (isSubscription) {
    source = t('Subscription')
  } else if (
    props.showBillingSource &&
    props.other?.billing_source === 'wallet'
  ) {
    source = t('Wallet')
  }

  if (props.showSourceIcon === false) source = undefined

  const costDisplay = (
    <div className='inline-flex w-fit items-center gap-1.5'>
      <StatusBadge
        type='text'
        variant='neutral'
        size='lg'
        copyable={false}
        className='text-foreground h-5 gap-1.5 p-0 font-semibold! tabular-nums'
      >
        {source ? (
          <Tooltip>
            <TooltipTrigger
              render={
                <span
                  className='inline-flex shrink-0 cursor-help items-center'
                  role='img'
                  aria-label={source}
                  tabIndex={0}
                >
                  <HugeiconsIcon
                    icon={isSubscription ? CrownIcon : Wallet01Icon}
                    className='size-3.5'
                    strokeWidth={2}
                    aria-hidden='true'
                  />
                </span>
              }
            />
            <TooltipContent>{source}</TooltipContent>
          </Tooltip>
        ) : null}
        <span className='whitespace-nowrap'>{formatLogQuota(quota)}</span>
        {billingMethod && (
          <span
            className={`shrink-0 rounded-md px-[6px] py-[2px] text-[11px]! leading-4 font-medium! ${isSubscription ? 'bg-violet-50 text-violet-700 dark:bg-violet-950 dark:text-violet-300' : 'bg-sky-50 text-sky-700 dark:bg-sky-950 dark:text-sky-300'}`}
          >
            {t(billingMethod)}
          </span>
        )}
      </StatusBadge>
      {showToolSurcharge ? <ToolSurchargeMarker /> : null}
    </div>
  )

  return (
    <TooltipProvider>
      <div className='inline-flex w-fit max-w-full flex-col items-start gap-1 py-0.5'>
        {costDisplay}
        {(displayRatio != null || endpointRatio != null) && (
          <div className='bg-muted/50 border-border/50 flex max-w-full flex-wrap items-center gap-x-2 gap-y-1 rounded-md border px-1.5 py-0.5 leading-4 tabular-nums sm:min-w-max sm:flex-nowrap'>
            {displayRatio != null && (
              <span
                className='flex items-baseline gap-1 whitespace-nowrap'
                title={ratioExplanation}
                aria-label={`${ratioLabel}: ×${formatMultiplier(displayRatio)}`}
              >
                <span className='text-muted-foreground text-[11px]! font-normal!'>
                  {ratioCaption}
                </span>
                <span className='text-[11px]! font-medium! text-emerald-700 dark:text-emerald-400'>
                  ×{formatMultiplier(displayRatio)}
                </span>
              </span>
            )}
            {props.showBillingMethod &&
              props.other?.endpoint &&
              endpointRatio != null &&
              Number.isFinite(endpointRatio) && (
                <Popover>
                  <PopoverTrigger
                    className='not-first:border-border inline-flex items-baseline gap-1 whitespace-nowrap not-first:border-l not-first:pl-2'
                    aria-label={`${t('Network route')} · ${t(getEndpointLabelKey(props.other.endpoint))} ×${formatMultiplier(endpointRatio, 4)}`}
                  >
                    <span className='text-muted-foreground text-[11px]! font-normal!'>
                      {t(getEndpointLabelKey(props.other.endpoint))}
                    </span>
                    <span className='text-foreground/75 text-[11px]! font-medium!'>
                      ×{formatMultiplier(endpointRatio, 4)}
                    </span>
                  </PopoverTrigger>
                  <PopoverContent className='w-fit max-w-64 p-2.5 text-xs'>
                    <strong>
                      {t(getEndpointLabelKey(props.other.endpoint))}
                    </strong>
                    <div className='text-muted-foreground mt-1'>
                      {props.other.endpoint}
                    </div>
                  </PopoverContent>
                </Popover>
              )}
            {!props.showBillingMethod &&
              endpointRatio != null &&
              Number.isFinite(endpointRatio) && (
                <span
                  className='not-first:border-border flex items-baseline gap-1 whitespace-nowrap not-first:border-l not-first:pl-2'
                  title={t('Route multiplier')}
                  aria-label={`${t('Route multiplier')}: ×${formatMultiplier(endpointRatio, 4)}`}
                >
                  <span className='text-muted-foreground text-[11px]! font-normal!'>
                    {t('Network route')}
                  </span>
                  <span className='text-foreground/75 text-[11px]! font-medium!'>
                    ×{formatMultiplier(endpointRatio, 4)}
                  </span>
                </span>
              )}
          </div>
        )}
        {equivalentQuota != null && Number.isFinite(equivalentQuota) && (
          <div
            data-table-text='secondary'
            className='text-muted-foreground flex max-w-full flex-wrap items-baseline gap-x-1.5 gap-y-0.5 leading-4 tabular-nums'
            title={t('Subscription equivalent')}
            aria-label={`${t('Subscription equivalent')}: ${formatLogQuota(equivalentQuota)}`}
          >
            <span className='text-[11px]! font-normal!'>
              {t('Subscription equivalent')}
            </span>
            <span className='text-[11px]! font-normal! whitespace-nowrap'>
              ≈ {formatLogQuota(equivalentQuota)}
            </span>
          </div>
        )}
      </div>
    </TooltipProvider>
  )
}
