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
import { createFileRoute, redirect } from '@tanstack/react-router'
import { z } from 'zod'

import { MyWallet } from '@/features/my-wallet'

const myWalletSearchSchema = z.object({
  subscription_order: z
    .string()
    .regex(/^[a-zA-Z0-9_-]{1,255}$/)
    .optional()
    .catch(undefined),
  demo: z.literal('usdt').optional(),
  tab: z
    .enum(['recharge', 'usdt', 'subscription', 'code', 'affiliate'])
    .optional(),
})

export const Route = createFileRoute('/_authenticated/my-wallet/')({
  component: RouteComponent,
  validateSearch: myWalletSearchSchema,
  beforeLoad: ({ search }) => {
    if (search.tab === 'affiliate') {
      throw redirect({ to: '/referrals', replace: true })
    }
  },
})

function RouteComponent() {
  const { tab, demo, subscription_order: order } = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <MyWallet
      previewUSDT={demo === 'usdt'}
      initialTab={tab === 'affiliate' ? undefined : tab}
      subscriptionOrder={order}
      onOrderClose={() =>
        void navigate({ search: { tab: 'subscription', demo }, replace: true })
      }
      onTabChange={(nextTab) =>
        void navigate({ search: { tab: nextTab, demo }, replace: true })
      }
    />
  )
}
