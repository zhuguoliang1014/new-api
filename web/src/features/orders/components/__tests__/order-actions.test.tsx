import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { toast } from 'sonner'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'
import * as apiLib from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { BillingHistoryList } from '../billing-history-list'

const originalAnimations = Object.getOwnPropertyDescriptor(
  Element.prototype,
  'getAnimations'
)
const originalExecCommand = Object.getOwnPropertyDescriptor(
  document,
  'execCommand'
)
let status = 'pending'
let client: QueryClient
const order = {
  id: 1,
  user_id: 1,
  trade_no: 'test-order',
  payment_provider: 'hupijiao',
  payment_method: 'alipay',
  money: 20,
  amount: 20,
  create_time: 1792129000,
}

beforeEach(async () => {
  Object.defineProperty(Element.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
  useAuthStore.getState().auth.setUser({ id: 1, username: 'admin', role: 10 })
  status = 'pending'
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  i18next.addResourceBundle('zh', 'translation', zh.translation)
  await i18next.changeLanguage('zh')
  vi.spyOn(apiLib, 'getSelf').mockResolvedValue({})
  vi.spyOn(api, 'get').mockImplementation(async () => ({
    data: { success: true, data: { items: [{ ...order, status }], total: 1 } },
  }))
})

afterEach(async () => {
  cleanup()
  vi.useRealTimers()
  if (originalExecCommand) {
    Object.defineProperty(document, 'execCommand', originalExecCommand)
  } else {
    Reflect.deleteProperty(document, 'execCommand')
  }
  if (originalAnimations) {
    Object.defineProperty(
      Element.prototype,
      'getAnimations',
      originalAnimations
    )
  } else {
    Reflect.deleteProperty(Element.prototype, 'getAnimations')
  }
  client.clear()
  useAuthStore.getState().auth.reset()
  vi.restoreAllMocks()
  await i18next.changeLanguage('en')
})

it('shows Chinese statuses and only grants the admin settlement action after provider verification succeeds', async () => {
  const post = vi.spyOn(api, 'post').mockImplementation(async () => {
    status = 'success'
    return { data: { success: true, data: { status } } }
  })
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList />
    </QueryClientProvider>
  )
  expect(await screen.findByText('待支付')).toBeInTheDocument()
  expect(screen.queryByText('Pending')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: '去支付' })
  ).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '核实并补单' }))
  const dialog = screen.getByRole('alertdialog')
  expect(
    within(dialog).getByText('确认支付平台已收款后，才会补发额度或套餐。')
  ).toBeInTheDocument()
  fireEvent.click(within(dialog).getByRole('button', { name: '核实并补单' }))
  expect(await screen.findByText('已支付')).toBeInTheDocument()
  expect(post).toHaveBeenCalledWith('/api/user/topup/complete', {
    trade_no: 'test-order',
  })
})

it('keeps an unpaid order unchanged when the platform refuses settlement', async () => {
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: false, message: '支付平台尚未确认付款，不能补单' },
  })
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList />
    </QueryClientProvider>
  )
  fireEvent.click(await screen.findByRole('button', { name: '核实并补单' }))
  fireEvent.click(
    within(screen.getByRole('alertdialog')).getByRole('button', {
      name: '核实并补单',
    })
  )
  await waitFor(() =>
    expect(screen.getByRole('alertdialog')).toBeInTheDocument()
  )
  expect(screen.getByText('待支付')).toBeInTheDocument()
  expect(screen.queryByText('已支付')).not.toBeInTheDocument()
})

it('cancels a personal order and synchronizes both the personal and admin lists', async () => {
  const remove = vi.spyOn(api, 'delete').mockImplementation(async () => {
    status = 'canceled'
    return { data: { success: true, data: { status } } }
  })
  render(
    <QueryClientProvider client={client}>
      <section aria-label='admin'>
        <BillingHistoryList />
      </section>
      <section aria-label='personal'>
        <BillingHistoryList userOnly />
      </section>
    </QueryClientProvider>
  )
  const personal = within(screen.getByRole('region', { name: 'personal' }))
  expect(await personal.findByRole('button', { name: '去支付' })).toBeEnabled()
  expect(
    personal.queryByRole('button', { name: '核实并补单' })
  ).not.toBeInTheDocument()
  fireEvent.click(personal.getByRole('button', { name: '取消订单' }))
  fireEvent.click(
    within(screen.getByRole('alertdialog')).getByRole('button', {
      name: '确认',
    })
  )
  await waitFor(() => expect(screen.getAllByText('已取消')).toHaveLength(2))
  expect(remove).toHaveBeenCalledWith('/api/user/topup/test-order')
  expect(
    screen.queryByRole('button', { name: '去支付' })
  ).not.toBeInTheDocument()
})

it('opens the existing payment dialog when the owner resumes an unpaid order', async () => {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'user', role: 1 })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        trade_no: 'resumed-order',
        pay_url: 'https://pay.example/resume',
      },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList userOnly />
    </QueryClientProvider>
  )
  fireEvent.click(await screen.findByRole('button', { name: '去支付' }))
  expect(await screen.findByRole('dialog')).toBeInTheDocument()
  expect(post).toHaveBeenCalledWith('/api/user/topup/test-order/repay')
  expect(
    screen.queryByRole('button', { name: '核实并补单' })
  ).not.toBeInTheDocument()
})

it('refreshes status from the server without manual refresh and translates canceled and expired states', async () => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList userOnly />
    </QueryClientProvider>
  )
  expect(await screen.findByText('待支付')).toBeInTheDocument()
  status = 'expired'
  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(await screen.findByText('已过期')).toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: '去支付' })
  ).not.toBeInTheDocument()
})

it.each([false, true])(
  'copies only the order number and shows a success toast when clicked (userOnly: %s)',
  async (userOnly) => {
    const user = userEvent.setup()
    const writeText = vi.spyOn(navigator.clipboard, 'writeText')
    const success = vi.spyOn(toast, 'success')
    render(
      <QueryClientProvider client={client}>
        <BillingHistoryList userOnly={userOnly} />
      </QueryClientProvider>
    )

    await user.click(await screen.findByText(order.trade_no))

    expect(writeText).toHaveBeenCalledWith(order.trade_no)
    expect(success).toHaveBeenCalledWith('已复制到剪贴板')
    expect(screen.getByText('订单号：')).toBeInTheDocument()
  }
)

it('shows an error instead of a success toast when copying the order number fails', async () => {
  const user = userEvent.setup()
  vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
    new Error('denied')
  )
  Object.defineProperty(document, 'execCommand', {
    configurable: true,
    value: () => false,
  })
  vi.spyOn(console, 'warn').mockImplementation(() => {})
  const success = vi.spyOn(toast, 'success')
  const error = vi.spyOn(toast, 'error')
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList />
    </QueryClientProvider>
  )

  await user.click(
    await screen.findByRole('button', {
      name: `复制到剪贴板: ${order.trade_no}`,
    })
  )

  expect(error).toHaveBeenCalledWith('复制到剪贴板失败')
  expect(success).not.toHaveBeenCalled()
})

it('shows a closed-payment exception without reporting the order as paid', async () => {
  status = 'canceled'
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [{ ...order, status, payment_exception: true }],
        total: 1,
      },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList />
    </QueryClientProvider>
  )
  expect(await screen.findByRole('alert')).toHaveTextContent(
    i18next.t(
      'Payment received for a cancelled order. Please contact support for review.'
    )
  )
})

it('personal expired orders have no pay-again action', async () => {
  status = 'expired'
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList userOnly />
    </QueryClientProvider>
  )
  expect(await screen.findByText('已过期')).toBeVisible()
  expect(
    screen.queryByRole('button', { name: '立即支付' })
  ).not.toBeInTheDocument()
})

it.each([
  [undefined, 'https://bscscan.com/tx/chain-payment'],
  ['bep20', 'https://bscscan.com/tx/chain-payment'],
  ['erc20', 'https://etherscan.io/tx/chain-payment'],
  ['trc20', 'https://tronscan.org/#/transaction/chain-payment'],
  ['polygon', 'https://polygonscan.com/tx/chain-payment'],
  ['arbitrum', 'https://arbiscan.io/tx/chain-payment'],
])(
  'opens the correct explorer for a history record with network %s',
  async (network, expectedURL) => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        success: true,
        data: {
          items: [
            {
              ...order,
              status: 'success',
              chain_network: network,
              chain_tx_hash: 'chain-payment',
              payment_provider: 'chain_usdt',
              payment_method: 'usdt',
            },
          ],
          total: 1,
        },
      },
    })
    render(
      <QueryClientProvider client={client}>
        <BillingHistoryList userOnly />
      </QueryClientProvider>
    )
    const link = await screen.findByRole('link', { name: '查看交易' })
    expect(link).toHaveAttribute('href', expectedURL)
  }
)

it.each([true, false])(
  'distinguishes multiple subscriptions from single purchases without multiplying the payment (userOnly: %s)',
  async (userOnly) => {
    const plan = {
      ...order,
      status: 'success',
      order_type: 'subscription',
      order_title: 'GPT-6.3-astra-专属',
      subscription_unit_amount: 280,
      payment_currency: 'CNY',
    }
    const items = [
      { ...plan, subscription_quantity: 2, amount: 560, money: 78.4 },
      {
        ...plan,
        id: 2,
        trade_no: 'single',
        subscription_quantity: 1,
        amount: 280,
        money: 39.2,
      },
      {
        ...order,
        id: 3,
        trade_no: 'wallet',
        status: 'success',
        amount: 10.5,
        bonus_usd: 0.5,
        money: 10,
      },
    ]
    vi.mocked(api.get).mockResolvedValue({
      data: { success: true, data: { items, total: items.length } },
    })
    render(
      <QueryClientProvider client={client}>
        <BillingHistoryList userOnly={userOnly} />
      </QueryClientProvider>
    )
    expect(await screen.findByText('2 份')).toBeVisible()
    expect(screen.getAllByText(plan.order_title)).toHaveLength(2)
    expect(screen.getByText('总额度')).toBeVisible()
    expect(screen.getByText('$560')).toBeVisible()
    expect(screen.getByText('$280 × 2')).toBeVisible()
    expect(screen.getByText('78.4 CNY')).toBeVisible()
    expect(screen.getByText('$280')).toBeVisible()
    expect(screen.getByText('39.2 CNY')).toBeVisible()
    expect(screen.queryByText('1 份')).not.toBeInTheDocument()
    expect(screen.getByText('$10.5')).toBeVisible()
    expect(screen.getByText('赠送额度 +$0.5')).toBeVisible()
  }
)

it('distinguishes unlimited subscriptions from orders with missing quota information', async () => {
  const unlimited = {
    ...order,
    status: 'success',
    order_type: 'subscription',
    subscription_quantity: 3,
    subscription_unit_amount: 0,
    amount: 0,
  }
  const unavailable = {
    ...unlimited,
    id: 2,
    trade_no: 'archived',
    subscription_quantity: 2,
    subscription_unit_amount: undefined,
  }
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: { items: [unlimited, unavailable], total: 2 },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList userOnly />
    </QueryClientProvider>
  )
  expect(await screen.findByText('3 份')).toBeVisible()
  expect(screen.getByText('2 份')).toBeVisible()
  expect(screen.getByText('无限制')).toBeVisible()
  expect(screen.getByText('无法展示')).toBeVisible()
  expect(screen.queryByText(/\$0/)).not.toBeInTheDocument()
})

it('preserves six payment and credit decimals in USDT history', async () => {
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [
          {
            ...order,
            status: 'success',
            payment_provider: 'chain_usdt',
            payment_method: 'usdt',
            payment_currency: 'USDT',
            money: 0.132481,
            amount: 0.006658,
          },
        ],
        total: 1,
      },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList userOnly />
    </QueryClientProvider>
  )
  expect(await screen.findByText('0.132481 USDT')).toBeVisible()
  expect(screen.getByText('$0.006658')).toBeVisible()
})

it('shows USDC history payments with their actual currency and sub-cent wallet credit', async () => {
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [
          {
            ...order,
            status: 'success',
            payment_provider: 'chain_usdt',
            payment_method: 'usdt',
            chain_asset: 'USDC',
            payment_currency: 'USDC',
            money: 0.001,
            amount: 0.006658,
          },
        ],
        total: 1,
      },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList userOnly />
    </QueryClientProvider>
  )
  expect(await screen.findByText('0.001 USDC')).toBeVisible()
  expect(screen.getByText('USDC')).toBeVisible()
  expect(screen.getByText('$0.006658')).toBeVisible()
})

it('shows the USDT bonus and only allows cancellation for a pending on-chain order', async () => {
  vi.mocked(api.get).mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [
          {
            ...order,
            status: 'pending',
            payment_provider: 'chain_usdt',
            payment_method: 'usdt',
            payment_currency: 'USDT',
            money: 3.215128,
            amount: 25.38,
            chain_amount_cny: 25,
            chain_bonus_usd: 0.38,
            create_time: Math.floor(Date.now() / 1000),
          },
        ],
        total: 1,
      },
    },
  })
  render(
    <QueryClientProvider client={client}>
      <BillingHistoryList userOnly />
    </QueryClientProvider>
  )
  expect(await screen.findByText(/赠送额度.*0.38/)).toBeVisible()
  expect(screen.getByRole('button', { name: '取消订单' })).toBeVisible()
  expect(
    screen.queryByRole('button', { name: '立即支付' })
  ).not.toBeInTheDocument()
})
