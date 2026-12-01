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
export interface SystemNotification {
  key: string
  kind: 'notice' | 'announcement'
  content: string
  extra: string
  publishDate?: string
  type?: string
}

// Include the complete revision: editing or reusing an ID creates unread content.
function fingerprint(content: string): string {
  let hash = 2166136261
  let second = 5381
  for (let index = 0; index < content.length; index += 1) {
    hash = Math.imul(hash ^ content.charCodeAt(index), 16777619)
    second = Math.imul(second, 33) ^ content.charCodeAt(index)
  }
  return `${(hash >>> 0).toString(36)}-${(second >>> 0).toString(36)}`
}

export function buildNotifications(
  notice: string,
  announcements: unknown[],
  now: number
): SystemNotification[] {
  const items: SystemNotification[] = []
  if (notice.trim()) {
    items.push({
      key: `notice:${fingerprint(notice.trim())}`,
      kind: 'notice',
      content: notice.trim(),
      extra: '',
    })
  }
  const seen = new Set<string>()
  for (const value of announcements) {
    if (!value || typeof value !== 'object') continue
    const item = value as Record<string, unknown>
    if (typeof item.content !== 'string' || !item.content.trim()) continue
    const publishDate =
      typeof item.publishDate === 'string' ? item.publishDate : undefined
    const time = publishDate ? Date.parse(publishDate) : Number.NaN
    if (Number.isFinite(time) && time > now) continue
    const extra = typeof item.extra === 'string' ? item.extra : ''
    const type = typeof item.type === 'string' ? item.type : undefined
    const key = `announcement:${fingerprint(JSON.stringify([item.id, item.content, extra, publishDate, type]))}`
    if (seen.has(key)) continue
    seen.add(key)
    items.push({
      key,
      kind: 'announcement',
      content: item.content,
      extra,
      publishDate,
      type,
    })
  }
  return items.sort(
    (a, b) =>
      (Date.parse(b.publishDate ?? '') || 0) -
      (Date.parse(a.publishDate ?? '') || 0)
  )
}
