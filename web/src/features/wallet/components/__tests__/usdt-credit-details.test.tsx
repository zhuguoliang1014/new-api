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

it.each([
  ['zhCN', '0.001', '$0.006658'],
  ['zhTW', '0.001', '$0.006658'],
  ['en', '0.001', '$0.006658'],
  ['fr', '0,001', '0,006658'],
  ['ja', '0.001', '$0.006658'],
  ['ru', '0,001', '0,006658'],
  ['vi', '0,001', '0,006658'],
  ['invalid_locale!', '0.001', '$0.006658'],
])(
  'preserves USDT minimum and six decimal credit for locale %s',
  async (language, minimum, credit) => {
    const i18n = createInstance()
    await i18n
      .use(initReactI18next)
      .init({ lng: language, fallbackLng: false, resources: {} })
    render(
      <I18nextProvider i18n={i18n}>
        <USDTCreditDetails
          rate={6.658}
          min={0.001}
          max={1000}
          estimate={0.006658}
          updatedAt={0}
          locked
          preview={false}
        />
      </I18nextProvider>
    )
    expect(screen.getByText(minimum, { selector: 'dd' })).toBeVisible()
    expect(
      screen.getByText(
        new RegExp(credit.replaceAll('$', '\\$').replaceAll('.', '\\.')),
        { selector: 'dd' }
      )
    ).toBeVisible()
  }
)

it('updates deposit and credit decimal separators when the language changes', async () => {
  const i18n = createInstance()
  await i18n.use(initReactI18next).init({
    lng: 'en',
    fallbackLng: false,
    resources: { en: { translation: {} }, fr: { translation: {} } },
  })
  render(
    <I18nextProvider i18n={i18n}>
      <USDTCreditDetails
        rate={6.658}
        min={0.001}
        max={1000}
        estimate={0.006658}
        updatedAt={0}
        locked
        preview={false}
      />
    </I18nextProvider>
  )
  expect(screen.getByText('0.001', { selector: 'dd' })).toBeVisible()
  expect(screen.getByText('$0.006658')).toBeVisible()
  await act(() => i18n.changeLanguage('fr'))
  expect(screen.getByText('0,001', { selector: 'dd' })).toBeVisible()
  expect(screen.getByText(/0,006658/, { selector: 'dd' })).toBeVisible()
})
