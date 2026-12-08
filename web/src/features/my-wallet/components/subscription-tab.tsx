import type { PlanPricingContext } from '../lib/subscription-savings'
import type { MyWalletTopupInfo } from '../types'
import { AvailablePlansCard } from './available-plans-card'

interface SubscriptionTabProps {
  topupInfo: MyWalletTopupInfo | null
  previewChain?: boolean
  pricingContext?: PlanPricingContext
  onPurchaseComplete?: () => void
}

export function SubscriptionTab(props: SubscriptionTabProps) {
  return (
    <div
      data-slot='subscription-layout'
      className='flex min-w-0 flex-col gap-4'
    >
      <AvailablePlansCard
        topupInfo={props.topupInfo}
        previewChain={props.previewChain}
        pricingContext={props.pricingContext}
        onPurchaseComplete={props.onPurchaseComplete}
      />
    </div>
  )
}
