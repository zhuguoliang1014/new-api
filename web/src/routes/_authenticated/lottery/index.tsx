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

import { DailyLottery } from '@/features/lottery'
import { ROLE } from '@/lib/roles'
import { readCachedStatus, statusQueryOptions } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/lottery/')({
  beforeLoad: async ({ context }) => {
    let status = readCachedStatus()
    try {
      const fresh =
        await context.queryClient.ensureQueryData(statusQueryOptions)
      if (fresh) status = fresh
    } catch {
      // Fall back to cached status snapshot when the network check fails.
    }
    const visibility =
      (status?.lottery_visibility as string | undefined) ?? 'admin_only'
    const role = useAuthStore.getState().auth.user?.role ?? ROLE.GUEST
    if (visibility === 'disabled') {
      throw redirect({ to: '/403' })
    }
    if (visibility !== 'all_users' && role < ROLE.ADMIN) {
      throw redirect({ to: '/403' })
    }
  },
  component: DailyLottery,
})
