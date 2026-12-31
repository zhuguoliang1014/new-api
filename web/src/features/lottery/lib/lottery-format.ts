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
export function formatLotteryUSD(
  quota: number,
  quotaPerUnit: number | undefined,
  locale: string | undefined
): string {
  const unit = quotaPerUnit && quotaPerUnit > 0 ? quotaPerUnit : 500000
  const usd = quota / unit
  return new Intl.NumberFormat(locale, {
    style: 'currency',
    currency: 'USD',
    minimumFractionDigits: usd % 1 === 0 ? 0 : 2,
    maximumFractionDigits: 2,
  }).format(usd)
}

export function formatLotteryUSDFixed(
  quota: number,
  quotaPerUnit: number | undefined
): string {
  const unit = quotaPerUnit && quotaPerUnit > 0 ? quotaPerUnit : 500000
  const amount = Number.isFinite(quota) ? Math.max(0, quota) / unit : 0
  return `$${amount.toFixed(2)}`
}

export function formatLotteryPercent(
  rate: number,
  locale: string | undefined
): string {
  return new Intl.NumberFormat(locale, {
    style: 'percent',
    maximumFractionDigits: rate > 0 && rate < 0.0001 ? 6 : 2,
  }).format(rate)
}

export function getTodayUTC8Date(): string {
  return new Date(Date.now() + 8 * 3600 * 1000).toISOString().slice(0, 10)
}

export function formatOpenTimeLabel(hour: number, minute: number): string {
  const h = String(hour).padStart(2, '0')
  const m = String(minute).padStart(2, '0')
  return `${h}:${m}`
}

export function quotaToUSDInput(
  quota: number,
  quotaPerUnit: number | undefined
): string {
  const unit = quotaPerUnit && quotaPerUnit > 0 ? quotaPerUnit : 500000
  const usd = quota / unit
  return Number.isInteger(usd) ? String(usd) : usd.toFixed(2)
}

export function usdInputToQuota(
  value: string,
  quotaPerUnit: number | undefined
): number {
  const unit = quotaPerUnit && quotaPerUnit > 0 ? quotaPerUnit : 500000
  const parsed = Number.parseFloat(value)
  if (!Number.isFinite(parsed) || parsed < 0) return 0
  return Math.round(parsed * unit)
}

export function formatCountdown(targetUnix: number, nowUnix: number): string {
  const diff = Math.max(targetUnix - nowUnix, 0)
  const hours = Math.floor(diff / 3600)
  const minutes = Math.floor((diff % 3600) / 60)
  const seconds = diff % 60
  return [hours, minutes, seconds]
    .map((n) => String(n).padStart(2, '0'))
    .join(':')
}
