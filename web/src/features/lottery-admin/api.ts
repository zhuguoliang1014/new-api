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
import { api } from '@/lib/api'
import { createServerError } from '@/lib/server-error-message'

import type {
  AdminPoolDetailResponse,
  LotteryAdminRecordsResponse,
  LotteryConfigView,
  LotteryDailyPool,
  LotteryGlobalBatch,
  LotteryPlanRef,
  LotteryPrize,
  LotteryPrizePayload,
  PoolSimulationResult,
} from './types'

type ApiResponse<T> = { success: boolean; message: string; data: T }

const mutationConfig = { skipBusinessError: true, skipErrorHandler: true }

function requireSuccess<T>(response: ApiResponse<T>): T {
  if (!response.success) throw createServerError(response)
  return response.data
}

export async function getAdminLotteryConfig(): Promise<{
  config: LotteryConfigView
  balance_unit_price: number
}> {
  const response = await api.get<
    ApiResponse<{ config: LotteryConfigView; balance_unit_price: number }>
  >('/api/lottery/admin/config')
  return requireSuccess(response.data)
}

export async function saveAdminLotteryConfig(
  payload: LotteryConfigView
): Promise<LotteryConfigView> {
  const response = await api.put<ApiResponse<LotteryConfigView>>(
    '/api/lottery/admin/config',
    payload,
    mutationConfig
  )
  return requireSuccess(response.data)
}

export async function listAdminLotteryPrizes(): Promise<{
  prizes: LotteryPrize[]
  plans: LotteryPlanRef[]
  balance_unit_price: number
}> {
  const response = await api.get<
    ApiResponse<{
      prizes: LotteryPrize[]
      plans: LotteryPlanRef[]
      balance_unit_price: number
    }>
  >('/api/lottery/admin/prizes')
  return requireSuccess(response.data)
}

export async function createAdminLotteryPrize(
  payload: LotteryPrizePayload
): Promise<LotteryPrize> {
  const response = await api.post<ApiResponse<LotteryPrize>>(
    '/api/lottery/admin/prizes',
    payload,
    mutationConfig
  )
  return requireSuccess(response.data)
}

export async function updateAdminLotteryPrize(
  id: number,
  payload: LotteryPrizePayload
): Promise<LotteryPrize> {
  const response = await api.put<ApiResponse<LotteryPrize>>(
    `/api/lottery/admin/prizes/${id}`,
    payload,
    mutationConfig
  )
  return requireSuccess(response.data)
}

export async function deleteAdminLotteryPrize(id: number): Promise<void> {
  const response = await api.delete<ApiResponse<null>>(
    `/api/lottery/admin/prizes/${id}`,
    mutationConfig
  )
  requireSuccess(response.data)
}

export async function getAdminLotteryPoolToday(
  periodDate?: string
): Promise<AdminPoolDetailResponse> {
  const response = await api.get<ApiResponse<AdminPoolDetailResponse>>(
    '/api/lottery/admin/pools/today',
    { params: periodDate ? { period_date: periodDate } : undefined }
  )
  return requireSuccess(response.data)
}

export async function listAdminLotteryPools(): Promise<LotteryDailyPool[]> {
  const response = await api.get<ApiResponse<LotteryDailyPool[]>>(
    '/api/lottery/admin/pools'
  )
  return requireSuccess(response.data)
}

export async function generateAdminLotteryPool(payload: {
  period_date?: string
  force?: boolean
}): Promise<AdminPoolDetailResponse> {
  const response = await api.post<ApiResponse<AdminPoolDetailResponse>>(
    '/api/lottery/admin/pools/generate',
    payload,
    mutationConfig
  )
  return requireSuccess(response.data)
}

export async function simulateAdminLotteryPool(payload: {
  yesterday_net_cash_quota?: number
  carryover_in_quota?: number
}): Promise<PoolSimulationResult> {
  const response = await api.post<ApiResponse<PoolSimulationResult>>(
    '/api/lottery/admin/pools/simulate',
    payload,
    mutationConfig
  )
  return requireSuccess(response.data)
}

export async function previewReplenishLotteryPool(
  budgetQuota: number
): Promise<PoolSimulationResult> {
  const response = await api.post<
    ApiResponse<{ preview: PoolSimulationResult }>
  >(
    '/api/lottery/admin/pools/replenish',
    { budget_quota: budgetQuota, preview: true },
    mutationConfig
  )
  return requireSuccess(response.data).preview
}

export async function replenishAdminLotteryPool(payload: {
  period_date?: string
  budget_quota: number
}): Promise<{
  detail: AdminPoolDetailResponse
  preview: PoolSimulationResult
}> {
  const response = await api.post<
    ApiResponse<{
      detail: AdminPoolDetailResponse
      preview: PoolSimulationResult
    }>
  >('/api/lottery/admin/pools/replenish', payload, mutationConfig)
  return requireSuccess(response.data)
}

export async function grantAdminLotteryDraws(payload: {
  user_id?: number
  username?: string
  count: number
  expire_days: number
  note: string
}): Promise<unknown> {
  const response = await api.post<ApiResponse<unknown>>(
    '/api/lottery/admin/grants/user',
    payload,
    mutationConfig
  )
  return requireSuccess(response.data)
}

export async function listAdminLotteryBatches(): Promise<LotteryGlobalBatch[]> {
  const response = await api.get<ApiResponse<LotteryGlobalBatch[]>>(
    '/api/lottery/admin/batches'
  )
  return requireSuccess(response.data)
}

export async function createAdminLotteryBatch(payload: {
  title: string
  bucket_type: 'daily' | 'bonus'
  draw_count: number
  expires_at: number
  require_active_days: number
  require_has_topup: boolean
  max_claims: number
}): Promise<LotteryGlobalBatch> {
  const response = await api.post<ApiResponse<LotteryGlobalBatch>>(
    '/api/lottery/admin/batches',
    payload,
    mutationConfig
  )
  return requireSuccess(response.data)
}

export async function toggleAdminLotteryBatch(
  id: number,
  isActive: boolean
): Promise<void> {
  const response = await api.patch<ApiResponse<null>>(
    `/api/lottery/admin/batches/${id}`,
    { is_active: isActive },
    mutationConfig
  )
  requireSuccess(response.data)
}

export async function listAdminLotteryRecords(params: {
  p: number
  page_size: number
  period_date?: string
  user_id?: string
  won_only?: boolean
}): Promise<LotteryAdminRecordsResponse> {
  const response = await api.get<ApiResponse<LotteryAdminRecordsResponse>>(
    '/api/lottery/admin/records',
    { params }
  )
  return requireSuccess(response.data)
}
