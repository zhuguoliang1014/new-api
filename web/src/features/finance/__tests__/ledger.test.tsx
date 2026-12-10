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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { Finance } from '..'
import { financeCents, financeCSVHeader, parseFinanceCSV } from '../lib'
import type { FinanceReport } from '../types'

const report: FinanceReport = {
  categories: [
    {
      id: 1,
      code: 'upstream_credit',
      name: 'Upstream credit',
      enabled: true,
      built_in: true,
    },
  ],
  summary: {
    month: '2026-11',
    net_income_cents: 994,
    gross_income_cents: 1000,
    fee_cents: 6,
    expense_cents: 100,
    customer_refund_cents: 0,
    supplier_refund_cents: 0,
    fee_refund_cents: 0,
    balance_cents: 894,
    historical_net: false,
    estimated_fees: 1,
    unresolved: 0,
    count: 2,
    categories: { other: 100 },
  },
  months: [],
  periods: [],
  rules: [],
  synced_at: 1794000000,
}
const clients: QueryClient[] = []
const originalAnimations = Object.getOwnPropertyDescriptor(
  Element.prototype,
  'getAnimations'
)
function renderFinance(): void {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <Finance />
    </QueryClientProvider>
  )
}
beforeEach(async () => {
  Object.defineProperty(Element.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
  await i18next.changeLanguage('en')
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'finance-test', role: 100 })
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.endsWith('/report') ? report : { items: [], total: 0 },
    },
  }))
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { added: 0 } },
  })
})
afterEach(async () => {
  cleanup()
  clients.forEach((client) => client.clear())
  clients.length = 0
  useAuthStore.getState().auth.setUser(null)
  if (originalAnimations) {
    Object.defineProperty(
      Element.prototype,
      'getAnimations',
      originalAnimations
    )
  } else Reflect.deleteProperty(Element.prototype, 'getAnimations')
  vi.restoreAllMocks()
  await i18next.changeLanguage('en')
})

it('opens expense entry from the page and submits exact cents without crediting users', async () => {
  const user = userEvent.setup()
  const request = vi
    .spyOn(api, 'request')
    .mockResolvedValue({ data: { success: true, data: { id: 3 } } })
  renderFinance()
  await screen.findByRole('tab', { name: 'Monthly overview' })
  await user.click(screen.getByRole('button', { name: 'Record expense' }))
  const dialog = await screen.findByRole('dialog', { name: 'Expense' })
  await user.type(within(dialog).getByLabelText('Amount (CNY)'), '10.06')
  await user.type(
    within(dialog).getByLabelText('Payee or supplier'),
    'Test supplier'
  )
  await user.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      expect.objectContaining({
        url: '/api/finance/entries',
        data: expect.objectContaining({
          amount_cents: 1006,
          kind: 'expense',
          payer: '国良',
        }),
      })
    )
  )
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
})

it('records a USDT receipt without requiring a CNY value or conversion', async () => {
  const user = userEvent.setup()
  const request = vi
    .spyOn(api, 'request')
    .mockResolvedValue({ data: { success: true, data: { id: 5 } } })
  renderFinance()
  await user.click(await screen.findByRole('tab', { name: 'Crypto wallet' }))
  expect(screen.getByText('USDT balance at period end')).toBeVisible()
  expect(screen.getByText('CNY balance at period end')).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Receive crypto' }))
  const dialog = await screen.findByRole('dialog', {
    name: 'Record USDT receipt',
  })
  await user.type(
    within(dialog).getByLabelText('USDT received'),
    '100.012345678901234567'
  )
  await user.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      expect.objectContaining({
        url: '/api/finance/entries',
        data: expect.objectContaining({
          kind: 'income',
          amount_cents: 0,
          wallet_amount: '100.012345678901234567',
          fee_cents: null,
        }),
      })
    )
  )
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
})

it.each([
  ['Record income', 'Record USDT receipt', 'USDT received', 'income'],
  ['Record expense', 'Record USDT expense', 'USDT debited', 'expense'],
])(
  'lets %s switch currencies without posting a CNY amount',
  async (button, title, amountLabel, kind) => {
    const user = userEvent.setup()
    const request = vi
      .spyOn(api, 'request')
      .mockResolvedValue({ data: { success: true, data: { id: 6 } } })
    renderFinance()
    await user.click(await screen.findByRole('button', { name: button }))
    const dialog = screen.getByRole('dialog')
    await user.type(within(dialog).getByLabelText('Amount (CNY)'), '50')
    await user.selectOptions(within(dialog).getByLabelText('Currency'), 'USDT')
    expect(await screen.findByRole('dialog', { name: title })).toBeVisible()
    expect(
      within(dialog).queryByLabelText('Amount (CNY)')
    ).not.toBeInTheDocument()
    await user.type(within(dialog).getByLabelText(amountLabel), '12.5')
    await user.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        expect.objectContaining({
          data: expect.objectContaining({
            kind,
            amount_cents: 0,
            wallet_amount: '12.5',
            fee_cents: null,
          }),
        })
      )
    )
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
  }
)

it('shows the recorded creation date and time in Shanghai while preserving the payment date', async () => {
  const user = userEvent.setup()
  const createdAt = Date.parse('2026-11-24T18:23:45Z') / 1000
  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.endsWith('/report')
        ? report
        : {
            items: [
              {
                id: 3,
                kind: 'expense',
                date: '2026-11-24',
                month: '2026-11',
                created_at: createdAt,
                updated_at: createdAt + 60,
                amount_cents: 20000,
                currency: 'CNY',
                counterparty: 'TinySnow',
                payer: '国良',
                category: 'upstream_credit',
              },
            ],
            total: 1,
          },
    },
  }))
  renderFinance()
  await user.click(
    await screen.findByRole('tab', { name: 'Expense management' })
  )
  const row = await screen.findByRole('row', { name: /TinySnow/ })
  expect(within(row).getByText('2026-11-24')).toBeVisible()
  const time = within(row).getByText(/Created At:/)
  expect(time).toHaveTextContent('11/25/2026, 02:23:45')
  expect(time.querySelector('time')).toHaveAttribute(
    'dateTime',
    '2026-11-24T18:23:45.000Z'
  )

  i18next.addResourceBundle('zh', 'translation', zh.translation)
  await act(() => i18next.changeLanguage('zh'))
  expect(within(row).getByText(/创建时间:/)).toHaveTextContent(
    '2026/11/25 02:23:45'
  )
})

it('keeps imported month-only records without inventing missing times', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.endsWith('/report')
        ? report
        : {
            items: [
              {
                id: 4,
                kind: 'expense',
                date: '',
                month: '2026-10',
                created_at: 0,
                amount_cents: 100,
                currency: 'CNY',
                counterparty: 'Historical supplier',
              },
            ],
            total: 1,
          },
    },
  }))
  renderFinance()
  await user.click(
    await screen.findByRole('tab', { name: 'Expense management' })
  )
  const row = await screen.findByRole('row', { name: /Historical supplier/ })
  expect(within(row).getByText('2026-10')).toBeVisible()
  expect(within(row).queryByText(/Created At:/)).not.toBeInTheDocument()
})

it('records a WeChat receipt with its own zero fee rather than the Alipay rate', async () => {
  const user = userEvent.setup()
  const request = vi
    .spyOn(api, 'request')
    .mockResolvedValue({ data: { success: true, data: { id: 4 } } })
  renderFinance()
  await user.click(await screen.findByRole('button', { name: 'Record income' }))
  const dialog = await screen.findByRole('dialog', {
    name: 'Income',
  })
  expect(
    within(dialog).getByText(
      'Record direct WeChat or Alipay payments. Enter the actual payment fee and avoid duplicating platform orders. This does not credit a user balance.'
    )
  ).toBeVisible()
  await user.type(within(dialog).getByLabelText('Amount (CNY)'), '10')
  await user.type(
    within(dialog).getByLabelText('Notes'),
    'WeChat receipt proof'
  )
  await user.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      expect.objectContaining({
        data: expect.objectContaining({
          amount_cents: 1000,
          fee_cents: 0,
          method: 'wechat_offline',
        }),
      })
    )
  )
})

it('records direct Alipay income with the selected method and actual fee', async () => {
  const user = userEvent.setup()
  const request = vi
    .spyOn(api, 'request')
    .mockResolvedValue({ data: { success: true, data: { id: 5 } } })
  renderFinance()
  await user.click(await screen.findByRole('button', { name: 'Record income' }))
  const dialog = await screen.findByRole('dialog', { name: 'Income' })
  await user.selectOptions(
    within(dialog).getByLabelText('Payment Method'),
    'alipay_offline'
  )
  await user.type(within(dialog).getByLabelText('Amount (CNY)'), '500')
  const fee = within(dialog).getByLabelText('Actual payment fee (CNY)')
  await user.clear(fee)
  await user.type(fee, '1.23')
  await user.type(
    within(dialog).getByLabelText('Notes'),
    'Direct Alipay transfer'
  )
  await user.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      expect.objectContaining({
        url: '/api/finance/entries',
        data: expect.objectContaining({
          kind: 'income',
          amount_cents: 50000,
          fee_cents: 123,
          method: 'alipay_offline',
        }),
      })
    )
  )
})

it('keeps an existing Alipay receipt method when editing its note', async () => {
  const user = userEvent.setup()
  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.endsWith('/report')
        ? report
        : {
            items: [
              {
                id: 5,
                kind: 'income',
                source: 'manual',
                method: 'alipay_offline',
                month: '2026-11',
                date: '2026-11-03',
                amount_cents: 50000,
                fee_cents: 0,
                currency: 'CNY',
                note: 'Direct Alipay transfer',
                version: 1,
              },
            ],
            total: 1,
          },
    },
  }))
  const request = vi.spyOn(api, 'request').mockResolvedValue({
    data: { success: true, data: { id: 5 } },
  })
  renderFinance()
  await user.click(await screen.findByRole('tab', { name: 'Income records' }))
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  const dialog = await screen.findByRole('dialog', {
    name: 'Edit financial entry',
  })
  expect(within(dialog).getByLabelText('Payment Method')).toHaveValue(
    'alipay_offline'
  )
  await user.type(within(dialog).getByLabelText('Notes'), ' confirmed')
  await user.type(
    within(dialog).getByLabelText('Reason for change'),
    'Confirm receipt'
  )
  await user.click(within(dialog).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(request).toHaveBeenCalledWith(
      expect.objectContaining({
        url: '/api/finance/entries/5',
        method: 'PUT',
        data: expect.objectContaining({
          method: 'alipay_offline',
          fee_cents: 0,
        }),
      })
    )
  )
})

it('adds a custom expense category and offers exactly the two authorized payers', async () => {
  const user = userEvent.setup()
  let currentReport = report
  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.endsWith('/report') ? currentReport : { items: [], total: 0 },
    },
  }))
  const request = vi.spyOn(api, 'request').mockImplementation(async () => {
    currentReport = {
      ...report,
      categories: [
        ...report.categories,
        {
          id: 9,
          code: 'custom:test',
          name: '财务软件',
          enabled: true,
          built_in: false,
        },
      ],
    }
    return { data: { success: true, data: null } }
  })
  renderFinance()
  await user.click(await screen.findByRole('tab', { name: 'Financial rules' }))
  await user.type(screen.getByLabelText('Category name'), '财务软件')
  await user.click(screen.getByRole('button', { name: 'Add category' }))
  await screen.findByText('财务软件')
  expect(request).toHaveBeenCalledWith(
    expect.objectContaining({
      url: '/api/finance/categories',
      data: { name: '财务软件', enabled: true },
    })
  )
  await user.click(screen.getByRole('button', { name: 'Record expense' }))
  const dialog = await screen.findByRole('dialog', { name: 'Expense' })
  expect(
    within(dialog).getByRole('option', { name: 'Xiqiang' })
  ).toHaveAttribute('value', '西强')
  expect(
    within(dialog).getByRole('option', { name: 'Guoliang' })
  ).toHaveAttribute('value', '国良')
  await user.selectOptions(
    within(dialog).getByLabelText('Category'),
    'custom:test'
  )
  expect(within(dialog).getByLabelText('Category')).toHaveValue('custom:test')
})

it('does not fetch financial data for an unauthorized administrator', () => {
  useAuthStore
    .getState()
    .auth.setUser({ id: 2, username: 'ordinary-admin', role: 10 })
  renderFinance()
  expect(screen.getByText('Access denied')).toBeInTheDocument()
  expect(api.get).not.toHaveBeenCalled()
  expect(api.post).not.toHaveBeenCalled()
})

it('allows a finance reader to view data while hiding writing and export controls', async () => {
  useAuthStore.getState().auth.setUser({
    id: 2,
    username: 'reader',
    role: 10,
    permissions: { admin_permissions: { finance: { read: true } } },
  })
  renderFinance()
  await screen.findByRole('tab', { name: 'Monthly overview' })
  expect(
    screen.queryByRole('button', { name: 'Record expense' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Record income' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Export CSV' })
  ).not.toBeInTheDocument()
})

it('shows incomplete totals when income synchronization fails', async () => {
  vi.mocked(api.post).mockRejectedValue(new Error('offline'))
  renderFinance()
  expect(
    await screen.findByText(
      'Income synchronization failed. Displayed records may be incomplete; retry before relying on totals.'
    )
  ).toBeVisible()
})

it('updates financial headings and actions after switching to Chinese', async () => {
  i18next.addResourceBundle('zh', 'translation', zh.translation)
  renderFinance()
  await screen.findByRole('tab', { name: 'Monthly overview' })
  await act(() => i18next.changeLanguage('zh'))
  expect(screen.getByRole('button', { name: '记一笔收入' })).toBeVisible()
  expect(screen.getByRole('button', { name: '记一笔支出' })).toBeVisible()
  expect(screen.getByRole('tab', { name: '月度总览' })).toBeVisible()
})

it('parses quoted historical rows and preserves net income without inventing fees or dates', () => {
  const rows = parseFinanceCSV(
    `${financeCSVHeader}\r\nhistorical_income,2026-10,,5270,,,,,"net, already after fees",sheet:income:10\r\nexpense,2026-10,,18.57,proxy,supplier,gl,alipay,"two\nlines",sheet:317`
  )
  expect(rows[0]).toMatchObject({
    kind: 'historical_income',
    amount_cents: 527000,
    fee_cents: null,
    date: '',
  })
  expect(rows[1]).toMatchObject({
    amount_cents: 1857,
    note: 'two\nlines',
    source_ref: 'sheet:317',
  })
  expect(() =>
    parseFinanceCSV(
      `${financeCSVHeader}\nexpense,2026-10,,0.001,other,supplier,gl,alipay,note,1`
    )
  ).toThrow()
  expect(() => parseFinanceCSV(`${financeCSVHeader}\n"unclosed`)).toThrow()
  expect(financeCents('10.06')).toBe(1006)
  expect(financeCents('1e5')).toBeNull()
})

it('shows cash by currency in the overview and running balances in the wallet', async () => {
  const summary = {
    ...report.summary,
    crypto_balances: { USDT: '12.345', USDC: '67.890123' },
    crypto_cash: {
      USDT: {
        net_income: '5.012345678901234567',
        expense: '2',
        surplus: '3.012345678901234567',
      },
      USDC: { net_income: '0', expense: '6.75', surplus: '-6.75' },
    },
  }

  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.endsWith('/report')
        ? {
            ...report,
            summary,
            months: [summary],
          }
        : {
            items: [
              {
                id: 88,
                kind: 'income',
                currency: 'USDC',
                wallet_amount: '0.006658',
                amount_cents: 0,
                date: '2026-12-08',
                month: '2026-12',
                source: 'payment',
                fee_cents: null,
                source_ref: 'USDC-LEDGER',
              },
            ],
            total: 1,
          },
    },
  }))
  renderFinance()
  await screen.findByRole('heading', { name: 'Monthly cash report' })
  expect(
    screen.queryByText('CNY balance at period end')
  ).not.toBeInTheDocument()
  expect(
    screen.queryByText('USDT balance at period end')
  ).not.toBeInTheDocument()
  expect(
    screen.queryByText('USDC balance at period end')
  ).not.toBeInTheDocument()
  for (const [label, usdt, usdc] of [
    ['Net cash income', '5.012345678901234567 USDT', '0 USDC'],
    ['Operating expenses', '2 USDT', '6.75 USDC'],
    ['Cash surplus', '3.012345678901234567 USDT', '-6.75 USDC'],
  ]) {
    const card = screen.getByRole('region', { name: label })
    expect(card).toHaveTextContent(usdt)
    expect(card).toHaveTextContent(usdc)
  }
  const month = screen.getByRole('row', { name: /2026-11/ })
  expect(within(month).getByText('3.012345678901234567 USDT')).toBeVisible()
  expect(within(month).getByText('-6.75 USDC')).toBeVisible()
  await userEvent.click(
    await screen.findByRole('tab', { name: 'Crypto wallet' })
  )
  expect(screen.getByText('12.345')).toBeVisible()
  expect(screen.getByText('67.890123')).toBeVisible()
  expect(await screen.findByText('+0.006658 USDC')).toBeVisible()
})

it.each([
  ['Receive crypto', 'Record USDC receipt', 'USDC received', 'income'],
  ['Spend crypto', 'Record USDC expense', 'USDC debited', 'expense'],
  ['Convert to CNY', 'Convert to CNY', 'USDC debited', 'wallet_exchange'],
])(
  'submits explicit USDC currency when using %s',
  async (button, title, amountLabel, kind) => {
    const request = vi
      .spyOn(api, 'request')
      .mockResolvedValue({ data: { success: true, data: { id: 89 } } })
    renderFinance()
    await userEvent.click(
      await screen.findByRole('tab', { name: 'Crypto wallet' })
    )
    await userEvent.click(screen.getByRole('button', { name: button }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.selectOptions(
      within(dialog).getByLabelText('Currency'),
      'USDC'
    )
    expect(screen.getByRole('dialog', { name: title })).toBeVisible()
    await userEvent.type(within(dialog).getByLabelText(amountLabel), '0.006658')
    if (kind === 'wallet_exchange') {
      await userEvent.type(
        within(dialog).getByLabelText('CNY actually received'),
        '0.04'
      )
    }
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        expect.objectContaining({
          data: expect.objectContaining({
            currency: 'USDC',
            kind,
            wallet_amount: '0.006658',
            amount_cents: kind === 'wallet_exchange' ? 4 : 0,
          }),
        })
      )
    )
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
  }
)

it('shows USDC in entry details and does not offer CNY reconciliation for crypto receipts', async () => {
  const entry = {
    id: 90,
    kind: 'income',
    currency: 'USDC',
    wallet_amount: '0.006658',
    amount_cents: 0,
    date: '2026-12-08',
    month: '2026-12',
    source: 'payment',
    fee_cents: null,
  }
  vi.mocked(api.get).mockImplementation(async (url) => {
    let data: unknown = { items: [entry], total: 1 }
    if (url.endsWith('/report')) data = report
    else if (url.endsWith('/90')) data = { entry, attachments: [], audits: [] }
    return { data: { success: true, data } }
  })
  renderFinance()
  await userEvent.click(
    await screen.findByRole('tab', { name: 'Crypto wallet' })
  )
  await userEvent.click(await screen.findByRole('button', { name: 'Details' }))
  const dialog = await screen.findByRole('dialog', {
    name: 'Financial entry details',
  })
  expect(await within(dialog).findByText('0.006658 USDC')).toBeVisible()
  expect(
    within(dialog).queryByText('Reconcile payment')
  ).not.toBeInTheDocument()
})

it('opens category-filtered expenses from the overview and clears the filter through the expense tab', async () => {
  const data = {
    ...report,
    summary: { ...report.summary, categories: { upstream_credit: 100 } },
  }
  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.endsWith('/report') ? data : { items: [], total: 0 },
    },
  }))
  renderFinance()
  const overview = await screen.findByRole('region', {
    name: 'Expense categories',
  })
  await userEvent.click(
    within(overview).getByRole('button', { name: 'Upstream credit' })
  )
  expect(
    screen.getByRole('tab', { name: 'Expense management' })
  ).toHaveAttribute('aria-selected', 'true')
  expect(screen.getByRole('combobox', { name: 'Category' })).toHaveValue(
    'upstream_credit'
  )
  await waitFor(() =>
    expect(api.get).toHaveBeenCalledWith(
      '/api/finance/entries',
      expect.objectContaining({
        params: expect.objectContaining({
          kind: 'expense',
          category: 'upstream_credit',
        }),
      })
    )
  )
  await userEvent.click(screen.getByRole('tab', { name: 'Monthly overview' }))
  await userEvent.click(screen.getByRole('tab', { name: 'Expense management' }))
  expect(screen.getByRole('combobox', { name: 'Category' })).toHaveValue('')
})

it('switches between the full current year and the current accounting month', async () => {
  renderFinance()
  await screen.findByRole('tab', { name: 'Monthly overview' })
  const month = (screen.getByLabelText('To month') as HTMLInputElement).value
  await userEvent.click(screen.getByRole('button', { name: 'This year' }))
  expect(screen.getByLabelText('From month')).toHaveValue(
    `${month.slice(0, 4)}-01`
  )
  expect(screen.getByLabelText('To month')).toHaveValue(month)
  await userEvent.click(screen.getByRole('button', { name: 'Current month' }))
  expect(screen.getByLabelText('From month')).toHaveValue(month)
  expect(screen.getByLabelText('To month')).toHaveValue(month)
})
