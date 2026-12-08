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
import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'

import type { UserProfile } from '../../types'
import { ProfileHeader } from '../profile-header'

it('keeps profile identity and balance without repeating lifetime spending or request totals', () => {
  const profile: UserProfile = {
    id: 7,
    username: 'alice',
    display_name: 'Alice',
    role: 1,
    group: 'default',
    quota: 1_000_000,
    used_quota: 61_500_000,
    request_count: 2048,
    status: 1,
    aff_count: 0,
    aff_quota: 0,
    aff_history_quota: 0,
    created_time: 0,
  }
  render(
    <TooltipProvider>
      <ProfileHeader profile={profile} loading={false} />
    </TooltipProvider>
  )
  expect(screen.getByRole('heading', { name: 'Alice' })).toBeVisible()
  expect(screen.getByText('Current Balance')).toBeVisible()
  expect(screen.queryByText('Total Usage')).not.toBeInTheDocument()
  expect(screen.queryByText('API Requests')).not.toBeInTheDocument()
  expect(screen.queryByText('Total spent')).not.toBeInTheDocument()
  expect(screen.queryByText('Total requests')).not.toBeInTheDocument()
})
