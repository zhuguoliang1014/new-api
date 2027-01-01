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
import type { LotteryPoolTodayResponse } from '../types'

type LotteryOdds = Pick<
  LotteryPoolTodayResponse,
  | 'base_win_rate'
  | 'tier_bonus_step'
  | 'draw_count_bonus_step'
  | 'max_win_rate'
  | 'min_win_rate_ratio'
  | 'fixed_win_decay_step'
  | 'dynamic_win_decay_step'
  | 'miss_bonus_from_floor'
  | 'daily_win_limit'
>

export function previewTierFloor(rules: LotteryOdds, tierIndex: number) {
  const tierBase = Math.min(
    rules.base_win_rate + Math.max(tierIndex, 0) * rules.tier_bonus_step,
    rules.max_win_rate
  )
  const ratio = Math.min(1, Math.max(0, rules.min_win_rate_ratio ?? 0.5))
  return Math.max(0, tierBase * ratio)
}

// Keep previews in sync with ComputeEffectiveWinRate.
export function previewDrawRate(
  rules: LotteryOdds,
  tierIndex: number,
  drawNumber: number,
  wins?: { fixedWins?: number; dynamicWins?: number }
) {
  const fixedWins = Math.max(0, wins?.fixedWins ?? 0)
  const dynamicWins = Math.max(0, wins?.dynamicWins ?? 0)
  const limit = rules.daily_win_limit ?? 0
  if (limit > 0 && fixedWins + dynamicWins >= limit) return 0
  const tierBase = Math.min(
    rules.base_win_rate + Math.max(tierIndex, 0) * rules.tier_bonus_step,
    rules.max_win_rate
  )
  const tierFloor = previewTierFloor(rules, tierIndex)
  const missStreak = Math.max(drawNumber - 1, 0)
  const missBonus = missStreak * rules.draw_count_bonus_step
  const decay =
    fixedWins * (rules.fixed_win_decay_step ?? 0) +
    dynamicWins * (rules.dynamic_win_decay_step ?? 0)
  const raw = rules.miss_bonus_from_floor
    ? Math.max(tierBase - decay, tierFloor) + missBonus
    : tierBase + missBonus - decay
  return Math.min(rules.max_win_rate, Math.max(tierFloor, raw))
}

// This models daily chances only (all-miss path), assuming at least one eligible prize throughout.
export function previewDailyWinRate(
  rules: LotteryOdds,
  tierIndex: number,
  dailyDraws: number
) {
  let missRate = 1
  for (let n = 1; n <= dailyDraws; n++) {
    missRate *= 1 - previewDrawRate(rules, tierIndex, n)
  }
  return 1 - missRate
}
