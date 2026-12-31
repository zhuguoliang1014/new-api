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
  'base_win_rate' | 'tier_bonus_step' | 'draw_count_bonus_step' | 'max_win_rate'
>

// Keep previews in sync with ComputeEffectiveWinRate.
export function previewDrawRate(
  rules: LotteryOdds,
  tierIndex: number,
  drawNumber: number
) {
  return Math.min(
    rules.max_win_rate,
    rules.base_win_rate +
      Math.max(tierIndex, 0) * rules.tier_bonus_step +
      Math.max(drawNumber - 1, 0) * rules.draw_count_bonus_step
  )
}

// This models daily chances only, assuming at least one eligible prize throughout.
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
