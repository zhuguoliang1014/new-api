import type { PlanPricingContext } from '../lib/subscription-savings'
import type { MyWalletTopupInfo } from '../types'
import { AvailablePlansCard } from './available-plans-card'

interface SubscriptionTabProps {
  topupInfo: MyWalletTopupInfo | null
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
        pricingContext={props.pricingContext}
        onPurchaseComplete={props.onPurchaseComplete}
      />
    </div>
  )
}
