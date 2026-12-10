import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { FinanceOverview } from '../components/overview'
import type { FinanceReport } from '../types'

function report(): FinanceReport {
  return {
    summary: {
      month: '2026-12',
      net_income_cents: 445025,
      gross_income_cents: 445900,
      fee_cents: 875,
      expense_cents: 360019,
      customer_refund_cents: 0,
      supplier_refund_cents: 0,
      fee_refund_cents: 0,
      balance_cents: 85006,
      historical_net: false,
      estimated_fees: 2,
      unresolved: 0,
      count: 12,
      categories: { server: 32800, upstream_credit: 327219 },
      crypto_cash: {
        USDT: {
          net_income: '200.000000000000000001',
          expense: '1',
          surplus: '199.000000000000000001',
        },
      },
    },
    categories: [],
    months: [],
    periods: [],
    rules: [],
    synced_at: 0,
  }
}

it('keeps native-currency cash surplus separate and closes the cash calculation with the reported result', () => {
  render(<FinanceOverview report={report()} onMonth={vi.fn()} />)
  const surplus = within(screen.getByRole('region', { name: 'Cash surplus' }))
  expect(surplus.getByText('CN¥850.06')).toBeVisible()
  expect(surplus.getByText('199.000000000000000001 USDT')).toBeVisible()
  const calculation = within(
    screen.getByRole('region', { name: 'Cash calculation' })
  )
  expect(calculation.getByText('Cash surplus')).toBeVisible()
  expect(calculation.getByText('CN¥850.06')).toBeVisible()
  expect(calculation.getByText('199.000000000000000001 USDT')).toBeVisible()
})

it('labels category shares as CNY only and sorts them by recorded amount', () => {
  render(<FinanceOverview report={report()} onMonth={vi.fn()} />)
  const categories = within(
    screen.getByRole('region', { name: 'Expense categories' })
  )
  expect(categories.getByText('CNY expenses only')).toBeVisible()
  const bars = categories.getAllByRole('progressbar')
  expect(bars[0]).toHaveAccessibleName('Upstream credit')
  expect(Number(bars[0].getAttribute('aria-valuenow'))).toBeCloseTo(90.89, 1)
  expect(bars[1]).toHaveAccessibleName('Servers and domains')
})

it('shows empty categories without inventing chart values and preserves unavailable historical fees', () => {
  const data = report()
  data.summary.categories = {}
  data.summary.historical_net = true
  data.summary.gross_income_cents = 0
  render(<FinanceOverview report={data} onMonth={vi.fn()} />)
  const categories = within(
    screen.getByRole('region', { name: 'Expense categories' })
  )
  expect(
    categories.getByText('No expenses recorded in this period')
  ).toBeVisible()
  expect(categories.queryByRole('progressbar')).not.toBeInTheDocument()
  const fees = within(screen.getByRole('region', { name: 'Payment fees' }))
  expect(fees.getByText('Included in historical net income')).toBeVisible()
  expect(fees.queryByText('CN¥8.75')).not.toBeInTheDocument()
})

it('opens the selected accounting month from the report', async () => {
  const data = report()
  data.months = [data.summary]
  const onMonth = vi.fn()
  render(<FinanceOverview report={data} onMonth={onMonth} />)
  await userEvent.click(screen.getByRole('button', { name: '2026-12' }))
  expect(onMonth).toHaveBeenCalledWith('2026-12')
})
