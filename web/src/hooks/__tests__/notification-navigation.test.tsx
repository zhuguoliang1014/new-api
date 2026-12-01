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
import { expect, it } from 'vitest'

import { useSidebarData } from '../use-sidebar-data'

it('places system announcements immediately after audit logs in General', () => {
  const { result } = renderHook(() => useSidebarData())
  const group = result.current.navGroups.find((group) => group.id === 'general')
  const urls = group?.items.map((item) => ('url' in item ? item.url : '')) ?? []
  const index = urls.indexOf('/usage-logs/audit')
  expect(index).toBeGreaterThanOrEqual(0)
  expect(urls[index + 1]).toBe('/notifications')
  expect(urls[index + 2]).toBe('/usage-logs/task')
})
