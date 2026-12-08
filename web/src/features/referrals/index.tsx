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
import { useQuery } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { useAffiliate } from '@/features/wallet/hooks/use-affiliate'
import { useTopupInfoQuery } from '@/features/wallet/hooks/use-topup-info-query'
import type { UserWalletData } from '@/features/wallet/types'
import { getSelf } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { ReferralOverview } from './components/referral-overview'
import { TransferDialog } from './components/transfer-dialog'

export function ReferralProgram() {
  const { t } = useTranslation()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const quotaPerUnit = useSystemConfigStore(
    (state) => state.config.currency.quotaPerUnit
  )
  const summary = useQuery({
    queryKey: ['wallet', 'summary', userId],
    queryFn: async () =>
      requireServerSuccess(await getSelf()).data as UserWalletData,
    enabled: !!userId,
    staleTime: 0,
  })
  const policy = useTopupInfoQuery()
  const affiliate = useAffiliate()
  const [transferOpen, setTransferOpen] = useState(false)
  const transferLock = useRef(false)
  const complianceConfirmed =
    policy.data?.data?.payment_compliance_confirmed !== false
  const minimumQuota = Math.ceil(quotaPerUnit * 0.01)
  const canTransfer =
    !summary.isError &&
    !policy.isError &&
    complianceConfirmed &&
    (summary.data?.aff_quota ?? 0) >= minimumQuota
  const loading = summary.isPending || policy.isPending || affiliate.loading
  const failed =
    summary.isError ||
    policy.isError ||
    !summary.data ||
    !affiliate.affiliateCode

  let content = <LoadingState />
  if (!loading) {
    if (failed) {
      content = (
        <ErrorState
          onRetry={() => {
            void summary.refetch()
            void policy.refetch()
            void affiliate.refetch()
          }}
        />
      )
    } else if (summary.data) {
      content = (
        <ReferralOverview
          user={summary.data}
          affiliateCode={affiliate.affiliateCode}
          affiliateLink={affiliate.affiliateLink}
          rewardPercent={policy.data?.data?.referral_reward_percent ?? 0}
          complianceConfirmed={complianceConfirmed}
          canTransfer={canTransfer}
          transferring={affiliate.transferring}
          onTransfer={() => setTransferOpen(true)}
        />
      )
    }
  }

  const handleTransfer = async (quota: number) => {
    if (transferLock.current || !canTransfer) return false
    transferLock.current = true
    try {
      const success = await affiliate.transferQuota(quota)
      if (success) await summary.refetch()
      return success
    } finally {
      transferLock.current = false
    }
  }

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Referral Program')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <div className='mx-auto w-full max-w-7xl'>{content}</div>
        </SectionPageLayout.Content>
      </SectionPageLayout>
      <TransferDialog
        open={transferOpen}
        onOpenChange={setTransferOpen}
        onConfirm={handleTransfer}
        availableQuota={summary.data?.aff_quota ?? 0}
        transferring={affiliate.transferring}
      />
    </>
  )
}
