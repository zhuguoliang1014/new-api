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
import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'
import { formatCnyCurrencyAmount, formatCurrencyFromUSD } from '@/lib/currency'

import type { RechargeCredit, USDTOrder } from '../types'

// Both the preview and the issued order show server-calculated amounts. Never
// derive a historical order's bonus from the current promotion percentage.
export function USDTCreditDetails({
  credit,
}: {
  credit?: Pick<USDTOrder, 'credit_usd' | 'bonus_usd' | 'amount_cny'>
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const options = {
    locale,
    digitsLarge: 2,
    digitsSmall: 2,
    minimumFractionDigits: 2,
    abbreviate: false,
  }
  return (
    <>
      <dt className='text-muted-foreground'>{t('Recharge Amount')}</dt>
      <dd className='text-right tabular-nums'>
        {credit?.amount_cny
          ? formatCnyCurrencyAmount(Number(credit.amount_cny), options)
          : '—'}
      </dd>
      <BalanceCreditDetails credit={credit} />
    </>
  )
}

export function BalanceCreditDetails({
  credit,
}: {
  credit?: RechargeCredit | Pick<USDTOrder, 'bonus_usd' | 'credit_usd'>
}) {
  const { t, i18n } = useTranslation()
  const options = {
    locale: toIntlLocale(i18n.resolvedLanguage || i18n.language),
    digitsLarge: 2,
    digitsSmall: 2,
    minimumFractionDigits: 2,
    abbreviate: false,
  }
  return (
    <>
      <dt className='text-muted-foreground'>{t('Recharge bonus')}</dt>
      <dd className='text-success text-right font-medium tabular-nums'>
        {credit?.bonus_usd != null
          ? `+${formatCurrencyFromUSD(Number(credit.bonus_usd), options)}`
          : '—'}
      </dd>
      <dt className='text-muted-foreground'>{t('Balance credit')}</dt>
      <dd className='text-right font-semibold tabular-nums'>
        {credit?.credit_usd != null
          ? formatCurrencyFromUSD(Number(credit.credit_usd), options)
          : '—'}
      </dd>
    </>
  )
}
