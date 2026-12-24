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
import { useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { calculateAmount } from '@/features/wallet/api'
import { DEFAULT_DISCOUNT_RATE } from '@/features/wallet/constants'
import {
  useRedemption,
  usePayment,
  useTopupInfo,
} from '@/features/wallet/hooks'
import { mergePresetAmounts } from '@/features/wallet/lib'
import { getSelf } from '@/lib/api'

import {
  calculateHupijiaoAmount,
  getHupijiaoTopupOrderStatus,
  isApiSuccess,
} from '../api'
import type {
  HupijiaoPaymentData,
  MyWalletTopupInfo,
  PresetAmount,
  RechargeCredit,
  UserWalletData,
} from '../types'
import { useHupijiaoPayment } from './use-hupijiao-payment'

export type WalletTab = 'recharge' | 'usdt' | 'subscription' | 'code'

function parseNumberArray(value: unknown): number[] {
  const data = typeof value === 'string' ? safeJson(value) : value
  return Array.isArray(data)
    ? data.map(Number).filter((item) => Number.isFinite(item) && item > 0)
    : []
}

function parseDiscountMap(value: unknown): Record<number, number> {
  const data = typeof value === 'string' ? safeJson(value) : value
  if (!data || typeof data !== 'object' || Array.isArray(data)) return {}
  return Object.fromEntries(
    Object.entries(data)
      .map(([key, val]) => [Number(key), Number(val)] as const)
      .filter(([key, val]) => Number.isFinite(key) && Number.isFinite(val))
  )
}

function safeJson(value: string): unknown {
  try {
    return JSON.parse(value)
  } catch {
    return null
  }
}

function getHupijiaoMinTopup(topupInfo: MyWalletTopupInfo | null): number {
  if (!topupInfo) return 1
  const minRechargeAmount = topupInfo.hupijiao_min_recharge_amount ?? 0
  if (minRechargeAmount > 0) {
    return minRechargeAmount
  }
  const minTopupAmount = topupInfo.hupijiao_min_topup ?? 0
  if (minTopupAmount > 0) {
    return minTopupAmount
  }
  return 1
}

function getHupijiaoPresets(
  topupInfo: MyWalletTopupInfo | null
): PresetAmount[] {
  const amounts = parseNumberArray(topupInfo?.hupijiao_amount_options)
  if (amounts.length === 0) return []
  const discounts = parseDiscountMap(topupInfo?.hupijiao_discount)
  return mergePresetAmounts(amounts, discounts)
}

export function useMyWallet(initialTab: WalletTab = 'recharge') {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const amountInitialized = useRef(false)
  const checkoutLock = useRef(false)
  const [activeTab, setActiveTab] = useState<WalletTab>(
    initialTab === 'usdt' ? 'recharge' : initialTab
  )
  const [user, setUser] = useState<UserWalletData | null>(null)
  const [userLoading, setUserLoading] = useState(true)
  const [topupAmount, setTopupAmount] = useState(0)
  const [selectedPreset, setSelectedPreset] = useState<number | null>(null)
  const [paymentLoading, setPaymentLoading] = useState<string | null>(null)
  const [confirmDialogOpen, setConfirmDialogOpen] = useState(false)
  const [redemptionCode, setRedemptionCode] = useState('')
  const [hupijiaoDialogOpen, setHupijiaoDialogOpen] = useState(false)
  const [hupijiaoPayment, setHupijiaoPayment] =
    useState<HupijiaoPaymentData | null>(null)

  const {
    topupInfo: rawTopupInfo,
    presetAmounts: nativePresets,
    loading: topupLoading,
  } = useTopupInfo()
  const topupInfo = rawTopupInfo as MyWalletTopupInfo | null
  const redemption = useRedemption()
  const hupijiao = useHupijiaoPayment()
  const nativeEnabled =
    !!topupInfo?.enable_online_topup &&
    !!topupInfo.pay_methods?.some((method) => method.type === 'alipay')
  const onlinePaymentEnabled =
    nativeEnabled || !!topupInfo?.enable_hupijiao_topup

  const nativePayment = usePayment()
  const quoteRequest = useRef(0)
  const [quote, setQuote] = useState<{
    paymentAmount: number
    credit?: RechargeCredit
  }>({ paymentAmount: 0 })
  const { paymentAmount, credit: fiatQuote } = quote
  const [calculating, setCalculating] = useState(false)

  const minTopup = nativeEnabled
    ? Math.max(1, topupInfo?.min_topup || 1)
    : getHupijiaoMinTopup(topupInfo)
  const presetAmounts = useMemo(
    () => (nativeEnabled ? nativePresets : getHupijiaoPresets(topupInfo)),
    [nativeEnabled, nativePresets, topupInfo]
  )
  const priceRatio =
    nativeEnabled && topupAmount > 0
      ? paymentAmount / topupAmount / (topupInfo?.discount?.[topupAmount] || 1)
      : Number(topupInfo?.hupijiao_price ?? 0)
  const discountMap = useMemo(
    () =>
      nativeEnabled
        ? topupInfo?.discount || {}
        : parseDiscountMap(topupInfo?.hupijiao_discount),
    [nativeEnabled, topupInfo?.discount, topupInfo?.hupijiao_discount]
  )

  const calculatePaymentAmount = useCallback(
    async (amount: number) => {
      const request = ++quoteRequest.current
      if (
        !onlinePaymentEnabled ||
        !Number.isFinite(amount) ||
        amount <= 0 ||
        (nativeEnabled && !Number.isInteger(amount))
      ) {
        setQuote({ paymentAmount: 0 })
        setCalculating(false)
        return 0
      }
      try {
        setCalculating(true)
        const response = nativeEnabled
          ? await calculateAmount({ amount })
          : await calculateHupijiaoAmount({ amount })
        if (request !== quoteRequest.current) return 0
        const value = isApiSuccess(response) ? Number(response.data) : 0
        const quotedAmount = Number.isFinite(value) && value > 0 ? value : 0
        const { bonus_usd, credit_usd } = response
        const credit =
          quotedAmount && bonus_usd !== undefined && credit_usd !== undefined
            ? { bonus_usd, credit_usd }
            : undefined
        setQuote({ paymentAmount: quotedAmount, credit })
        return quotedAmount
      } catch {
        if (request === quoteRequest.current) setQuote({ paymentAmount: 0 })
        return 0
      } finally {
        if (request === quoteRequest.current) setCalculating(false)
      }
    },
    [onlinePaymentEnabled, nativeEnabled]
  )

  const fetchUser = useCallback(async () => {
    try {
      setUserLoading(true)
      const response = await getSelf()
      if (response.success && response.data) {
        setUser(response.data as UserWalletData)
        queryClient.setQueryData(
          ['wallet', 'summary', response.data.id],
          response.data
        )
        void queryClient.invalidateQueries({
          queryKey: ['wallet', 'subscriptions', response.data.id],
        })
      }
    } finally {
      setUserLoading(false)
    }
  }, [queryClient])

  useEffect(() => {
    fetchUser()
  }, [fetchUser])

  useEffect(() => {
    setActiveTab(initialTab === 'usdt' ? 'recharge' : initialTab)
  }, [initialTab])

  // Refresh only at the next scheduled boundary, including when the page
  // was opened shortly before the start of an offer.
  useEffect(() => {
    const delay = topupInfo?.recharge_campaign_refresh_after
    if (!delay) return
    const key = ['wallet', 'topup-info']
    const fetchedAt =
      queryClient.getQueryState(key)?.dataUpdatedAt ?? Date.now()
    const remaining = Math.max(0, fetchedAt + delay * 1000 - Date.now())
    const timer = window.setTimeout(
      () => {
        void queryClient.invalidateQueries({ queryKey: key })
        void queryClient.invalidateQueries({
          queryKey: ['merchant-payment-quote'],
        })
      },
      Math.min(remaining, 2_147_483_647)
    )
    return () => window.clearTimeout(timer)
  }, [queryClient, topupInfo])

  const previousCampaign = useRef(topupInfo?.recharge_campaign)
  useEffect(() => {
    if (confirmDialogOpen || paymentLoading || hupijiaoDialogOpen) return
    const current = topupInfo?.recharge_campaign
    if (previousCampaign.current === current) return
    previousCampaign.current = current
    if (amountInitialized.current && topupAmount > 0) {
      void calculatePaymentAmount(topupAmount)
    }
  }, [
    topupInfo,
    topupAmount,
    calculatePaymentAmount,
    confirmDialogOpen,
    paymentLoading,
    hupijiaoDialogOpen,
  ])

  // Initialize default amount once topupInfo arrives
  useEffect(() => {
    if (!topupInfo || !onlinePaymentEnabled || amountInitialized.current) return
    amountInitialized.current = true
    const initial = presetAmounts[0]?.value ?? minTopup
    setTopupAmount(initial)
    setSelectedPreset(presetAmounts[0]?.value ?? null)
    void calculatePaymentAmount(initial)
  }, [
    topupInfo,
    onlinePaymentEnabled,
    presetAmounts,
    minTopup,
    topupAmount,
    calculatePaymentAmount,
  ])

  // Poll Hupijiao order while payment dialog is open
  useEffect(() => {
    if (!hupijiaoDialogOpen || !hupijiaoPayment?.trade_no) return
    let stopped = false

    const poll = async () => {
      if (stopped || !hupijiaoPayment.trade_no) return
      try {
        const response = await getHupijiaoTopupOrderStatus(
          hupijiaoPayment.trade_no,
          hupijiaoPayment.order_id
        )
        if (isApiSuccess(response) && response.data?.paid) {
          stopped = true
          setHupijiaoDialogOpen(false)
          setHupijiaoPayment(null)
          await fetchUser()
          toast.success(t('Payment successful'))
        } else if (response.data?.status === 'expired') {
          stopped = true
          setHupijiaoDialogOpen(false)
          setHupijiaoPayment(null)
          toast.error(t('Order expired, please order again'))
        }
      } catch {
        // Webhook settlement can still complete the order.
      }
    }

    const start = window.setTimeout(poll, 2000)
    const interval = window.setInterval(poll, 3000)
    return () => {
      stopped = true
      window.clearTimeout(start)
      window.clearInterval(interval)
    }
  }, [fetchUser, hupijiaoDialogOpen, hupijiaoPayment, t])

  const handleSelectPreset = (preset: PresetAmount) => {
    setTopupAmount(preset.value)
    setSelectedPreset(preset.value)
    void calculatePaymentAmount(preset.value)
  }

  const handleTopupAmountChange = (amount: number) => {
    setTopupAmount(amount)
    setSelectedPreset(null)
    void calculatePaymentAmount(amount)
  }

  const handleAlipayClick = async () => {
    if (
      !onlinePaymentEnabled ||
      checkoutLock.current ||
      !Number.isFinite(topupAmount) ||
      topupAmount < minTopup
    ) {
      return
    }
    checkoutLock.current = true
    setPaymentLoading('alipay')
    try {
      const quotedAmount = await calculatePaymentAmount(topupAmount)
      if (quotedAmount > 0) setConfirmDialogOpen(true)
    } finally {
      checkoutLock.current = false
      setPaymentLoading(null)
    }
  }

  const handlePaymentConfirm = async () => {
    if (calculating || !paymentAmount) return
    const expected = fiatQuote
      ? {
          expected_amount_cny: paymentAmount,
          expected_bonus_usd: fiatQuote.bonus_usd,
        }
      : undefined
    if (nativeEnabled) {
      if (await nativePayment.processPayment(topupAmount, 'alipay', expected)) {
        setConfirmDialogOpen(false)
      }
      return
    }
    const data = await hupijiao.processHupijiaoPayment(topupAmount, expected)
    if (!data) return
    setConfirmDialogOpen(false)
    const mobile =
      /Android|webOS|iPhone|iPad|iPod|BlackBerry|IEMobile|Opera Mini/i.test(
        navigator.userAgent
      )
    if (mobile && data.pay_url) {
      window.location.href = data.pay_url
      return
    }
    setHupijiaoPayment({
      ...data,
      create_time: Math.floor(Date.now() / 1000),
    })
    setHupijiaoDialogOpen(true)
  }

  const handleRedeem = async () => {
    if (!redemptionCode.trim()) return
    const success = await redemption.redeemCode(redemptionCode)
    if (success) {
      setRedemptionCode('')
      await fetchUser()
    }
  }

  return {
    activeTab,
    setActiveTab,
    user,
    userLoading,
    topupInfo,
    topupLoading,
    onlinePaymentEnabled,
    minTopup,
    amountStep: nativeEnabled ? 1 : 0.01,
    topupAmount,
    selectedPreset,
    presetAmounts,
    priceRatio,
    paymentAmount,
    fiatQuote,
    calculating,
    paymentLoading,
    redemptionCode,
    redeeming: redemption.redeeming,
    confirmDialogOpen,
    setConfirmDialogOpen,
    hupijiaoDialogOpen,
    setHupijiaoDialogOpen,
    hupijiaoPayment,
    setHupijiaoPayment,
    paymentProcessing: nativeEnabled
      ? nativePayment.processing
      : hupijiao.processing,
    discountRate: discountMap[topupAmount] || DEFAULT_DISCOUNT_RATE,
    redemptionEnabled: topupInfo?.enable_redemption !== false,
    handleSelectPreset,
    handleTopupAmountChange,
    handleAlipayClick,
    handlePaymentConfirm,
    setRedemptionCode,
    handleRedeem,
    refreshUser: fetchUser,
  }
}
