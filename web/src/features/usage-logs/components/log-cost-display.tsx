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
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatLogQuota } from '@/lib/format'

import { getBillingRatio, getPlanDisplayRatio } from '../lib/billing-source'
import { hasToolSurcharge } from '../lib/format'
import type { LogOtherData } from '../types'

interface LogCostDisplayProps {
  quota: number
  other: LogOtherData | null
  showBillingSource?: boolean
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
        type='badge'
        variant='neutral'
        size='lg'
        copyable={false}
        className='border-border/80 bg-muted/60 text-foreground rounded-md border font-semibold tabular-nums'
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
      </StatusBadge>
      {showToolSurcharge ? <ToolSurchargeMarker /> : null}
    </div>
  )

  return (
    <TooltipProvider>
      <div className='inline-flex w-fit flex-col items-start gap-0.5'>
        {costDisplay}
        {(displayRatio != null || endpointRatio != null) && (
          <div className='ml-auto flex items-center gap-1.5 border-l-2 border-emerald-500 pl-1.5 text-[11px]! leading-4 font-medium! whitespace-nowrap text-emerald-700 tabular-nums dark:text-emerald-400'>
            {displayRatio != null && (
              <span
                title={ratioExplanation}
                aria-label={`${ratioLabel}: ×${formatMultiplier(displayRatio)}`}
              >
                ×{formatMultiplier(displayRatio)}
              </span>
            )}
            {endpointRatio != null && Number.isFinite(endpointRatio) && (
              <span
                title={t('Endpoint multiplier')}
                aria-label={`${t('Endpoint multiplier')}: ×${formatMultiplier(endpointRatio, 4)}`}
              >
                ×{formatMultiplier(endpointRatio, 4)}
              </span>
            )}
          </div>
        )}
        {equivalentQuota != null && Number.isFinite(equivalentQuota) && (
          <span
            data-table-text='secondary'
            className='text-muted-foreground w-full pr-2 text-right text-[11px]! leading-4 font-normal! whitespace-nowrap tabular-nums'
            title={t('Subscription equivalent')}
            aria-label={`${t('Subscription equivalent')}: ${formatLogQuota(equivalentQuota)}`}
          >
            ≈ {formatLogQuota(equivalentQuota)}
          </span>
        )}
      </div>
    </TooltipProvider>
  )
}
