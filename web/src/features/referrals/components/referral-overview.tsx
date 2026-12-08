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
import { ArrowRight, Info } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { TitledCard } from '@/components/ui/titled-card'
import type { UserWalletData } from '@/features/wallet/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber, formatQuota } from '@/lib/format'

interface ReferralOverviewProps {
  user: UserWalletData
  affiliateCode: string
  affiliateLink: string
  rewardPercent: number
  complianceConfirmed: boolean
  canTransfer: boolean
  transferring: boolean
  onTransfer: () => void
}

export function ReferralOverview(props: ReferralOverviewProps) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const rewardsEnabled = props.complianceConfirmed && props.rewardPercent > 0
  const rewardDescription = rewardsEnabled
    ? t(
        'Earn {{percent}}% of your invitees’ CNY payments for wallet recharges and subscriptions as quota. CNY 100 at 5% earns USD 5. Balance purchases and redemption codes are excluded.',
        { percent: props.rewardPercent }
      )
    : t('Referral rewards are currently unavailable.')
  const stats = [
    {
      label: t('Referral reward rate'),
      value: rewardsEnabled
        ? `${formatNumber(props.rewardPercent, locale)}%`
        : '—',
      description: t('Referral Program'),
    },
    {
      label: t('Invites'),
      value: formatNumber(props.user.aff_count ?? 0, locale),
      description: t('Total invited users'),
    },
    {
      label: t('Rewards to transfer'),
      value: formatQuota(props.user.aff_quota ?? 0),
      description: t('Available to transfer'),
    },
    {
      label: t('Total Earned'),
      value: formatQuota(props.user.aff_history_quota ?? 0),
      description: t('Lifetime referral rewards'),
    },
  ]

  return (
    <div className='flex min-w-0 flex-col gap-4'>
      <Card data-card-hover='false' className='gap-0 py-0'>
        <CardContent className='p-0'>
          <dl
            aria-label={t('Referral Program')}
            className='grid grid-cols-2 lg:grid-cols-4'
          >
            {stats.map((stat) => (
              <div
                key={stat.label}
                className='min-w-0 border-b p-4 odd:border-r lg:border-r lg:border-b-0 lg:last:border-r-0'
              >
                <dt className='text-muted-foreground text-xs font-medium'>
                  {stat.label}
                </dt>
                <dd className='mt-2'>
                  <span className='block font-mono text-xl font-semibold tracking-tight break-all tabular-nums sm:text-2xl'>
                    {stat.value}
                  </span>
                  <span className='text-muted-foreground mt-1 block text-xs'>
                    {stat.description}
                  </span>
                </dd>
              </div>
            ))}
          </dl>
        </CardContent>
      </Card>

      <TitledCard
        title={t('Your Referral Link')}
        description={t('Share this link to earn rewards')}
        disableHoverEffect
        contentClassName='flex flex-col gap-4'
      >
        <div className='grid min-w-0 gap-4 lg:grid-cols-[minmax(0,0.65fr)_minmax(0,1fr)]'>
          <div className='flex min-w-0 flex-col gap-2'>
            <Label htmlFor='referral-code'>{t('Your referral code')}</Label>
            <div className='flex min-w-0 gap-2'>
              <Input
                id='referral-code'
                readOnly
                value={props.affiliateCode}
                className='h-10 min-w-0 font-mono text-sm'
              />
              <CopyButton
                value={props.affiliateCode}
                variant='outline'
                className='size-10'
                aria-label={t('Copy referral code')}
                notify
              />
            </div>
          </div>
          <div className='flex min-w-0 flex-col gap-2'>
            <Label htmlFor='referral-link'>{t('Your Referral Link')}</Label>
            <div className='flex min-w-0 gap-2'>
              <Input
                id='referral-link'
                readOnly
                value={props.affiliateLink}
                className='h-10 min-w-0 font-mono text-sm'
              />
              <CopyButton
                value={props.affiliateLink}
                variant='outline'
                className='size-10'
                aria-label={t('Copy referral link')}
                notify
              />
            </div>
          </div>
        </div>

        <section
          aria-label={t('How it works')}
          className='bg-muted/30 rounded-md border p-4'
        >
          <h3 className='flex items-center gap-2 text-sm font-medium'>
            <Info className='text-muted-foreground size-4' aria-hidden='true' />
            {t('How it works')}
          </h3>
          <ol className='text-muted-foreground mt-3 list-decimal space-y-2 pl-5 text-sm leading-relaxed'>
            <li>{t('Share your referral link with friends')}</li>
            <li>{rewardDescription}</li>
            <li>
              {t(
                'Rewards arrive here first. Transfer them to your wallet balance before using them. Minimum transfer: USD 0.01.'
              )}
            </li>
          </ol>
        </section>
      </TitledCard>

      <Card data-card-hover='false' className='py-0'>
        <CardContent className='flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between'>
          <div className='flex min-w-0 flex-col gap-1'>
            <h3 className='text-sm font-semibold'>{t('Transfer Rewards')}</h3>
            <p className='text-muted-foreground text-xs leading-5'>
              {props.complianceConfirmed
                ? t('Move affiliate rewards to your main balance')
                : t(
                    'Referral reward transfer is disabled until the administrator confirms compliance terms.'
                  )}
            </p>
          </div>
          <Button
            onClick={props.onTransfer}
            disabled={!props.canTransfer || props.transferring}
            className='h-9 shrink-0 gap-2'
          >
            {t('Transfer to Balance')}
            <ArrowRight className='size-4' aria-hidden='true' />
          </Button>
        </CardContent>
      </Card>
    </div>
  )
}
