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
import { expect, it } from 'vitest'

import { buildNotifications } from '../notifications'

it('retains more than twenty notices and sorts the full timeline newest first', () => {
  const items = Array.from({ length: 45 }, (_, id) => ({
    id,
    content: `Notice ${id}`,
    publishDate: new Date(2026, 0, id + 1).toISOString(),
  }))
  const result = buildNotifications('', items, new Date(2026, 11, 1).getTime())
  expect(result).toHaveLength(45)
  expect(result[0].content).toBe('Notice 44')
})

it('withholds future publications until the scheduled instant', () => {
  const publication = {
    content: 'Scheduled',
    publishDate: '2026-12-02T00:00:00Z',
  }
  const instant = Date.parse(publication.publishDate)
  expect(buildNotifications('', [publication], instant - 1)).toHaveLength(0)
  expect(buildNotifications('', [publication], instant)).toHaveLength(1)
})

it('handles invalid entries and preserves content-only legacy notices', () => {
  const items = buildNotifications(
    '',
    [
      null,
      2,
      {},
      { content: ' ' },
      { content: 'Legacy' },
      { content: 'Legacy' },
    ],
    Date.now()
  )
  expect(items).toHaveLength(1)
  expect(items[0].publishDate).toBeUndefined()
})
