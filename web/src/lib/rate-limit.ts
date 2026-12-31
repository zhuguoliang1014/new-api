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
import { isAxiosError } from 'axios'

import { getServerErrorStatus } from './server-error-message'

// Keep only the retry deadline. Route errors must never expose an auth request.
export class RateLimitError extends Error {
  readonly status = 429
  readonly retryAt: number

  constructor(retryAt: number) {
    super('Too many requests')
    this.name = 'RateLimitError'
    this.retryAt = retryAt
  }
}

export function asRateLimitError(error: unknown): RateLimitError | undefined {
  if (error instanceof RateLimitError) return error
  if (getServerErrorStatus(error) !== 429) return undefined
  const header = isAxiosError(error)
    ? error.response?.headers?.['retry-after']
    : undefined
  const now = Date.now()
  const value = String(header ?? '').trim()
  const delay = /^\d+$/.test(value)
    ? Number(value) * 1000
    : Date.parse(value) - now
  // A proxy can omit Retry-After. Avoid immediately starting another request.
  return new RateLimitError(
    now +
      (Number.isFinite(delay) && delay > 0 ? Math.min(delay, 86400000) : 5000)
  )
}
