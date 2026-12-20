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
import { act, render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { expect, it } from 'vitest'

import { USDTCreditDetails } from '../usdt-credit-details'

const credit = { amount_cny: '25.01', credit_usd: '25.39', bonus_usd: '0.38' }

it.each(['zhCN', 'zhTW', 'en', 'fr', 'ja', 'ru', 'vi', 'invalid_locale!'])(
  'displays the locked CNY principal, USD bonus and total in %s',
  async (language) => {
    const i18n = createInstance()
    await i18n
      .use(initReactI18next)
      .init({ lng: language, fallbackLng: false, resources: {} })
    render(
      <I18nextProvider i18n={i18n}>
        <dl>
          <USDTCreditDetails credit={credit} />
        </dl>
      </I18nextProvider>
    )
    const sep = ['fr', 'ru', 'vi'].includes(language) ? ',' : '.'
    expect(
      screen.getByText(
        (_, el) =>
          el?.tagName === 'DD' && !!el.textContent?.includes(`25${sep}01`)
      )
    ).toBeVisible()
    expect(
      screen.getByText(
        (_, el) =>
          el?.tagName === 'DD' && !!el.textContent?.includes(`0${sep}38`)
      )
    ).toHaveTextContent(/^\+/)
    expect(
      screen.getByText(
        (_, el) =>
          el?.tagName === 'DD' && !!el.textContent?.includes(`25${sep}39`)
      )
    ).toBeVisible()
    await act(() => i18n.changeLanguage('fr'))
    expect(screen.getByText(/25,39/)).toBeVisible()
  }
)

it('does not invent a bonus for historical orders', () => {
  render(
    <dl>
      <USDTCreditDetails credit={{ credit_usd: '100' }} />
    </dl>
  )
  expect(screen.getByText(/100/)).toBeVisible()
  expect(screen.queryByText(/1.5/)).not.toBeInTheDocument()
})
