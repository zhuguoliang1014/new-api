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
import { renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'

import { ROLE } from '@/lib/roles'

import { useIsSidebarModuleVisible } from '../use-sidebar-config'

const mockStatus = vi.fn()
const mockAuth = vi.fn()

vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status: mockStatus() }),
}))

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: () => ({ auth: mockAuth() }),
}))

describe('Lottery sidebar visibility gating', () => {
  it('defaults to admin_only when lottery_visibility is unset', () => {
    mockStatus.mockReturnValue({})
    mockAuth.mockReturnValue({ user: { role: ROLE.USER } })
    expect(
      renderHook(() => useIsSidebarModuleVisible('/lottery')).result.current
    ).toBe(false)

    mockAuth.mockReturnValue({ user: { role: ROLE.ADMIN } })
    expect(
      renderHook(() => useIsSidebarModuleVisible('/lottery')).result.current
    ).toBe(true)
  })

  it('hides lottery from everyone when disabled', () => {
    mockStatus.mockReturnValue({ lottery_visibility: 'disabled' })
    mockAuth.mockReturnValue({ user: { role: ROLE.SUPER_ADMIN } })
    expect(
      renderHook(() => useIsSidebarModuleVisible('/lottery')).result.current
    ).toBe(false)
  })

  it('shows lottery to all users when opened', () => {
    mockStatus.mockReturnValue({ lottery_visibility: 'all_users' })
    mockAuth.mockReturnValue({ user: { role: ROLE.USER } })
    expect(
      renderHook(() => useIsSidebarModuleVisible('/lottery')).result.current
    ).toBe(true)
  })
})
