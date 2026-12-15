import {
  act,
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { TooltipProvider } from '@/components/ui/tooltip'
import type {
  PlanRecord,
  SubscriptionPlan,
  UserSubscriptionRecord,
} from '@/features/subscriptions/types'
import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import viLocale from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import {
  computeSavingsByPlan,
  type PlanPricingContext,
  type PlanSavings,
} from '../../lib/subscription-savings'
import type { MyWalletTopupInfo } from '../../types'
import { AvailablePlansCard } from '../available-plans-card'

const now = 1800000000
const originalConfig = useSystemConfigStore.getState().config
const topupInfo: MyWalletTopupInfo = {
  enable_hupijiao_topup: true,
  enable_online_topup: false,
  enable_stripe_topup: false,
  pay_methods: [],
  min_topup: 1,
  stripe_min_topup: 1,
  amount_options: [],
  discount: {},
}

function plan(overrides: Partial<SubscriptionPlan> = {}): PlanRecord {
  return {
    plan: {
      id: 1,
      title: '苍穹版',
      subtitle: '仅限 GPT 模型',
      price_cny: 2000,
      price_amount: 280,
      currency: 'USD',
      duration_unit: 'month',
      duration_value: 1,
      quota_reset_period: 'never',
      enabled: true,
      allow_balance_pay: true,
      allow_wallet_overflow: true,
      sort_order: 0,
      max_purchase_per_user: 0,
      total_amount: 3900000000,
      ...overrides,
    },
  }
}

async function renderPlans(
  plans: PlanRecord[],
  options: {
    language?: string
    purchases?: UserSubscriptionRecord[]
    paymentEnabled?: boolean
    planSavings?: Map<number, PlanSavings>
    pricingContext?: PlanPricingContext
    comparisonGroup?: string
  } = {}
) {
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/subscription/plans') {
      return { data: { success: true, data: plans } }
    }
    if (url === '/api/subscription/self') {
      return {
        data: {
          success: true,
          data: {
            subscriptions: [],
            all_subscriptions: options.purchases || [],
          },
        },
      }
    }
    if (url === '/api/user/self/groups') {
      return {
        data: {
          success: true,
          data: {
            '【新】GPT稳定号池': { desc: 'GPT stable', ratio: 0.36 },
          },
        },
      }
    }
    throw new Error(`Unexpected request: ${url}`)
  })
  const i18n = createInstance()
  await i18n.init({
    lng: options.language || 'en',
    fallbackLng: 'en',
    resources: { en, zhCN: zh, zhTW, fr, ja, ru, vi: viLocale },
    initAsync: false,
  })
  const result = render(
    <I18nextProvider i18n={i18n}>
      <TooltipProvider>
        <AvailablePlansCard
          topupInfo={options.paymentEnabled === false ? null : topupInfo}
          planSavings={options.planSavings}
          pricingContext={options.pricingContext}
          comparisonGroup={options.comparisonGroup}
        />
      </TooltipProvider>
    </I18nextProvider>
  )
  await screen.findByText(
    plans.length ? plans[0].plan.title : 'No plans available'
  )
  return { ...result, i18n }
}

beforeEach(() => {
  vi.spyOn(Date, 'now').mockReturnValue(now * 1000)
  useSystemConfigStore.getState().setConfig({
    currency: { ...DEFAULT_CURRENCY_CONFIG },
  })
})

afterEach(() => {
  cleanup()
  useSystemConfigStore.getState().setConfig(originalConfig)
})

it('lays out cards by viewport width and keeps price cycles and action rows compact', async () => {
  const { container } = await renderPlans([
    plan(),
    plan({ id: 2, title: '凌云版', price_cny: 1000, total_amount: 1925000000 }),
    plan({ id: 3, title: '逐光版', price_cny: 500, total_amount: 965000000 }),
  ])
  expect(
    container.querySelector('[data-slot="subscription-plan-grid"]')
  ).toHaveClass(
    'grid-cols-1',
    'sm:grid-cols-[repeat(auto-fill,minmax(20rem,1fr))]',
    'items-stretch'
  )
  const card = screen.getByRole('article', { name: '苍穹版' })
  expect(card.querySelector('[data-slot=card-content]')).toHaveClass('p-4')
  expect(within(card).getByText('¥2,000')).toBeVisible()
  expect(within(card).getByText('$7,800')).toBeVisible()
  expect(within(card).getAllByText(/1 month/)).toHaveLength(1)
  expect(
    within(card).getByRole('button', { name: 'Subscribe Now' })
  ).toHaveClass('min-h-11')
  expect(within(card).getByText('Available Quota')).toBeVisible()
  expect(card.querySelector('[data-slot=plan-price-quota]')).toHaveClass(
    'grid-cols-2'
  )
  expect(within(card).getByText('Recommended')).toBeVisible()
  expect(
    within(screen.getByRole('article', { name: '凌云版' })).queryByText(
      'Recommended'
    )
  ).toBeNull()
  expect(screen.getAllByRole('article')).toHaveLength(3)
  await act(async () => {
    await vi.dynamicImportSettled()
  })
  await waitFor(() =>
    expect(
      card.querySelector('[data-slot="plan-provider-icon"] svg')
    ).toBeInTheDocument()
  )
})

it('keeps long plan names, descriptions and details contained without losing their full text', async () => {
  const title = 'A subscription plan with a very long descriptive name'
  const subtitle =
    'A long description of the models included in this subscription plan'
  await renderPlans([plan({ title, subtitle })])
  const card = screen.getByRole('article', { name: title })
  expect(within(card).getByRole('heading', { name: title })).toHaveClass(
    'break-words'
  )
  expect(within(card).getByRole('heading', { name: title })).toHaveAttribute(
    'title',
    title
  )
  expect(within(card).getByText(subtitle)).toHaveClass(
    'line-clamp-2',
    'break-words'
  )
  expect(within(card).getByText(subtitle)).toHaveAttribute('title', subtitle)
  expect(within(card).queryByText('Recommended')).not.toBeInTheDocument()
})

it('opens the existing purchase dialog for the selected plan using the keyboard', async () => {
  await renderPlans(
    [plan({ allowed_groups: ['GPT stable', 'gpt-ultrafast'] })],
    {
      pricingContext: {
        groups: { 'GPT stable': { desc: '', ratio: 0.36 } },
        rechargePricing: null,
      },
    }
  )
  const button = screen.getByRole('button', { name: 'Subscribe Now' })
  button.focus()
  await userEvent.keyboard('{Enter}')
  const dialog = await screen.findByRole('dialog', {
    name: 'Purchase Subscription',
  })
  expect(within(dialog).getByText('苍穹版')).toBeVisible()
  const groups = within(within(dialog).getByRole('list'))
  expect(groups.getByText('GPT stable')).toBeVisible()
  expect(groups.getByText('gpt-ultrafast').closest('li')).toHaveTextContent(
    'Unavailable in key settings'
  )
  expect(
    within(dialog).getByText(
      'Choose one of these groups in your API key settings.'
    )
  ).toBeVisible()
  expect(within(dialog).getAllByText('¥2,000')[0]).toBeVisible()
  expect(within(dialog).getByRole('radio', { name: /Alipay/ })).toBeEnabled()
})

it.each([
  {
    state: 'upcoming',
    fields: { starts_at: now + 3600 },
    label: 'Not Started',
  },
  { state: 'ended', fields: { expires_at: now - 1 }, label: 'Sale Ended' },
])(
  'disables $state plans and preserves their sale message',
  async ({ fields, label }) => {
    await renderPlans([plan(fields)])
    expect(screen.getByRole('button', { name: label })).toBeDisabled()
  }
)

it('keeps purchase limits visible and disables plans whose limit has been reached', async () => {
  await renderPlans([plan({ max_purchase_per_user: 1 })], {
    purchases: [
      {
        subscription: {
          id: 1,
          user_id: 1,
          plan_id: 1,
          status: 'expired',
          start_time: now - 100,
          end_time: now - 1,
          amount_total: 100,
          amount_used: 100,
        },
      },
    ],
  })
  expect(screen.getByText('Purchased 1 of 1')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Limit Reached' })).toBeDisabled()
})

it('keeps the administrator payment-disabled message on an unavailable purchase button', async () => {
  await renderPlans([plan()], { paymentEnabled: false })
  expect(
    screen.getByRole('button', { name: 'Online payment disabled by admin' })
  ).toBeDisabled()
})

it('shows unlimited quota and omits sold-count placeholders when there are no sales', async () => {
  await renderPlans([plan({ total_amount: 0 })])
  const card = screen.getByRole('article', { name: '苍穹版' })
  expect(within(card).getByText('Unlimited')).toBeVisible()
  expect(within(card).queryByText(/Sold/)).not.toBeInTheDocument()
})

it('shows the empty state without rendering purchase actions when no plans are available', async () => {
  await renderPlans([])
  expect(screen.queryByRole('article')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Subscribe Now' })
  ).not.toBeInTheDocument()
})

it.each(['zhCN', 'zhTW', 'en', 'fr', 'ja', 'ru', 'vi', 'invalid_locale!'])(
  'preserves decimal CNY and USD prices and quota amounts in %s',
  async (language) => {
    await renderPlans(
      [
        plan({ price_cny: 2000.5, total_amount: 3900062500 }),
        plan({ id: 2, title: 'USD plan', price_cny: 0, price_amount: 10.25 }),
      ],
      { language }
    )
    expect(screen.getByRole('article', { name: '苍穹版' })).toHaveTextContent(
      /2[,.\s\u00a0\u202f]?000[.,]5/
    )
    expect(screen.getByRole('article', { name: '苍穹版' })).toHaveTextContent(
      /7[,.\s\u00a0\u202f]?800[.,]13/
    )
    expect(screen.getByRole('article', { name: 'USD plan' })).toHaveTextContent(
      /\$10[.,]25/
    )
  }
)

it('updates localized labels and number separators when the interface language changes', async () => {
  const { i18n } = await renderPlans([plan({ price_cny: 2000.5 })], {
    language: 'zhCN',
  })
  expect(screen.getByText('可用额度')).toBeVisible()
  expect(screen.getByText('不限次数')).toBeVisible()
  expect(screen.getByText('¥2,000.5')).toBeVisible()
  await act(async () => {
    await i18n.changeLanguage('fr')
  })
  expect(screen.getByText('Quota disponible')).toBeVisible()
  expect(screen.getByRole('article', { name: '苍穹版' })).toHaveTextContent(
    /2[\s\u00a0\u202f]000,5/
  )
})

it('updates quota display currency without converting the CNY purchase price again', async () => {
  await renderPlans([plan()])
  act(() => {
    useSystemConfigStore.getState().setConfig({
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType: 'CNY',
        usdExchangeRate: 7,
      },
    })
  })
  const card = screen.getByRole('article', { name: '苍穹版' })
  expect(within(card).getByText('¥54,600')).toBeVisible()
  expect(within(card).getByText('¥2,000')).toBeVisible()
})

it('submits the native Epay subscription checkout when the original gateway is disabled', async () => {
  const submit = vi
    .spyOn(HTMLFormElement.prototype, 'submit')
    .mockImplementation(() => {})
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      message: 'success',
      url: 'https://pay.example/submit.php',
      data: {
        pid: '2043',
        money: '2000.00',
        out_trade_no: 'native-subscription',
      },
    },
  })
  const nativeInfo = {
    ...topupInfo,
    enable_hupijiao_topup: false,
    enable_online_topup: true,
    pay_methods: [{ type: 'alipay', name: 'Alipay' }],
  }
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data:
        url === '/api/subscription/plans'
          ? [plan()]
          : { subscriptions: [], all_subscriptions: [] },
    },
  }))
  render(
    <TooltipProvider>
      <AvailablePlansCard topupInfo={nativeInfo} />
    </TooltipProvider>
  )
  await userEvent.click(
    await screen.findByRole('button', { name: 'Subscribe Now' })
  )
  const dialog = await screen.findByRole('dialog', {
    name: 'Purchase Subscription',
  })
  await userEvent.click(
    within(dialog).getByRole('button', { name: /Confirm Payment/ })
  )
  expect(post).toHaveBeenCalledWith('/api/subscription/epay/pay', {
    plan_id: 1,
    expected_price_cny: 2000,
    payment_method: 'alipay',
  })
  expect(submit).toHaveBeenCalledOnce()
  expect(
    post.mock.calls.some(([url]) => String(url).includes('hupijiao'))
  ).toBe(false)
})

it('rounds the 1088 CNY plan savings to 50% while keeping its displayed equivalent at 0.18x', async () => {
  const record = {
    ...plan({
      price_cny: 1088,
      total_amount: 3000000000,
      allowed_groups: ['【新】GPT稳定号池'],
    }),
    total_amount_usd: 6000,
  }
  await renderPlans([record], {
    planSavings: computeSavingsByPlan([record], 0.36, { unitPrice: 1 }),
  })

  const card = within(screen.getByRole('article', { name: '苍穹版' }))
  expect(card.getByText('Save ≈50%')).toBeVisible()
  expect(card.getByText('0.18x')).toBeVisible()
  expect(card.getByText('0.36x')).toBeVisible()
})

it.each([0.4, 0.3])(
  'shows each group and its own rates directly on the card with a wallet rate of %s',
  async (walletRatio) => {
    await renderPlans(
      [
        {
          ...plan({
            title: 'Mixed plan',
            allowed_groups: [
              'GPT stable',
              'gpt-ultrafast',
              'unavailable group',
            ],
            group_billing_rules: { 'gpt-ultrafast': 'wallet' },
            total_amount: 55000000,
            discount_rate: 0.5,
            discount_starts_at: now - 60,
            discount_ends_at: now + 60,
          }),
          total_amount_usd: 110,
          regular_price_cny: 60,
          regular_price_amount: 110,
        },
      ],
      {
        pricingContext: {
          groups: {
            'GPT stable': { desc: '', ratio: 0.36 },
            'gpt-ultrafast': { desc: '', ratio: walletRatio },
            unrelated: { desc: '', ratio: 0.88 },
          },
          rechargePricing: { unitPrice: 1 },
        },
      }
    )
    const card = within(screen.getByRole('article', { name: 'Mixed plan' }))
    const table = within(card.getByRole('table', { name: 'Pricing details' }))
    const stableRow = within(table.getByRole('row', { name: /GPT stable/ }))
    expect(stableRow.getByText('0.36x')).toBeVisible()
    expect(stableRow.getByText('0.27x')).toBeVisible()
    expect(stableRow.getByText('Save ≈24%')).toBeVisible()
    const walletRow = within(table.getByRole('row', { name: /gpt-ultrafast/ }))
    expect(walletRow.getAllByText(`${walletRatio}x`)).toHaveLength(2)
    expect(walletRow.queryByText(/Save ≈/)).not.toBeInTheDocument()
    expect(table.queryByText('unrelated')).not.toBeInTheDocument()
    const unavailable = within(
      table.getByRole('row', { name: /unavailable group/ })
    )
    expect(unavailable.getByText('Unavailable in key settings')).toBeVisible()
    expect(unavailable.getAllByLabelText('Unavailable')).toHaveLength(2)
    expect(card.getAllByText('GPT stable')).toHaveLength(1)
    expect(
      card.queryByRole('button', { name: 'Pricing details' })
    ).not.toBeInTheDocument()
  }
)

it('shows rates directly even when the plan has no savings', async () => {
  await renderPlans(
    [
      {
        ...plan({
          allowed_groups: ['gpt-ultrafast'],
          group_billing_rules: { 'gpt-ultrafast': 'wallet' },
        }),
        total_amount_usd: 7800,
      },
    ],
    {
      pricingContext: {
        groups: { 'gpt-ultrafast': { desc: '', ratio: 0.3 } },
        rechargePricing: { unitPrice: 1 },
      },
    }
  )
  expect(screen.queryByText(/Save ≈/)).not.toBeInTheDocument()
  const table = within(screen.getByRole('table', { name: 'Pricing details' }))
  expect(table.getAllByText('0.3x')).toHaveLength(2)
})

it('keeps unknown rates separate from the comparison group and never hides the comparison behind a dialog', async () => {
  await renderPlans(
    [
      plan({ allowed_groups: ['GPT stable', 'another group'] }),
      plan({ id: 2, title: '凌云版' }),
    ],
    {
      comparisonGroup: 'GPT stable',
      planSavings: new Map([
        [1, { planRatio: 0.2597, rechargeRatio: 0.36, savings: 0.2785 }],
      ]),
    }
  )
  const card = within(screen.getByRole('article', { name: '苍穹版' }))
  expect(card.getByText('Save ≈28%')).toBeVisible()
  expect(card.getByText('0.36x')).toBeVisible()
  expect(card.getByText('0.26x')).toBeVisible()
  expect(card.getByRole('columnheader', { name: 'Wallet rate' })).toBeVisible()
  expect(
    card.getByRole('columnheader', { name: 'Plan equivalent' })
  ).toBeVisible()
  expect(
    screen.getByText('Assumes quota is used before expiry or reset')
  ).toBeVisible()
  const unknown = within(card.getByRole('row', { name: /another group/ }))
  expect(unknown.getAllByLabelText('Unavailable')).toHaveLength(2)
  expect(unknown.queryByText(/Save ≈/)).not.toBeInTheDocument()
  expect(
    card.queryByRole('button', { name: 'Pricing details' })
  ).not.toBeInTheDocument()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  const other = within(screen.getByRole('article', { name: '凌云版' }))
  expect(other.getByText('Applicable groups')).toBeVisible()
  expect(other.queryByRole('table')).not.toBeInTheDocument()
  expect(other.queryByText(/Save ≈/)).not.toBeInTheDocument()
})

it.each([
  ['en', 'Save ≈28%'],
  ['zhCN', '约省 28%'],
  ['zhTW', '約省 28%'],
  ['fr', 'Économie ≈28 %'],
  ['ja', '約28%お得'],
  ['ru', 'Экономия ≈28%'],
  ['vi', 'Tiết kiệm ≈28%'],
])(
  'explains savings in %s without falling back to the English key',
  async (language, headline) => {
    await renderPlans([plan()], {
      language,
      planSavings: new Map([
        [1, { planRatio: 0.2597, rechargeRatio: 0.36, savings: 0.2785 }],
      ]),
    })
    expect(screen.getByText(headline)).toBeVisible()
  }
)

it('updates savings explanations when the interface language changes', async () => {
  const { i18n } = await renderPlans([plan()], {
    planSavings: new Map([
      [1, { planRatio: 0.2597, rechargeRatio: 0.36, savings: 0.2785 }],
    ]),
  })
  expect(screen.getByText('Save ≈28%')).toBeVisible()
  await act(() => i18n.changeLanguage('zhCN'))
  expect(screen.getByText('约省 28%')).toBeVisible()
  expect(screen.getByRole('table', { name: '费用说明' })).toBeVisible()
})

it('keeps the sale countdown between the plan identity and purchase action', async () => {
  await renderPlans(
    [plan({ expires_at: now + 3 * 86400 + 23 * 3600 + 57 * 60 + 31 })],
    { language: 'zhCN' }
  )
  const timer = screen.getByRole('timer', { name: '距结束' })
  expect(timer).toHaveTextContent('距结束 3 天 23:57:31')
  const title = screen.getByRole('heading', { name: '苍穹版' })
  const button = screen.getByRole('button', { name: '立即订阅' })
  expect(
    title.compareDocumentPosition(timer) & Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy()
  expect(
    timer.compareDocumentPosition(button) & Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy()
  expect(timer).toHaveAttribute('aria-live', 'off')
})

it('keeps the flush catalog heading outside any rounded clipping mask', async () => {
  await renderPlans([plan()])
  const catalog = screen
    .getByText('Subscription Plans')
    .closest('[data-slot="card"]')
  expect(catalog).toHaveClass('rounded-none', 'overflow-visible')
  expect(screen.getByRole('article', { name: '苍穹版' })).toHaveClass(
    'overflow-hidden'
  )
})

it.each([true, false])(
  'shows sold out with online payments enabled=%s when all 30 places are sold',
  async (paymentEnabled) => {
    await renderPlans(
      [
        {
          ...plan({ sales_limit: 30 }),
          paid_count: 30,
          remaining_count: 0,
          sold_out: true,
          sales_unavailable: true,
        },
      ],
      { language: 'zhCN', paymentEnabled }
    )
    expect(screen.getByRole('button', { name: '售罄' })).toBeDisabled()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  }
)

it('shows temporary unavailability when pending payments reserve the remaining places', async () => {
  await renderPlans([
    {
      ...plan({ sales_limit: 30 }),
      paid_count: 29,
      reserved_count: 1,
      remaining_count: 0,
      sold_out: false,
      sales_unavailable: true,
    },
  ])
  expect(screen.getByRole('button', { name: 'Places reserved' })).toBeDisabled()
  expect(screen.getByLabelText('Limited to 30 · 0 available')).toBeVisible()
})

it('deducts two display sales from five available places while keeping the remaining three purchasable', async () => {
  await renderPlans([
    {
      ...plan({ sales_limit: 5, display_sold_count: 2 }),
      sold_count: 2,
      paid_count: 0,
      reserved_count: 0,
      sold_out: false,
      sales_unavailable: false,
    },
  ])
  expect(screen.getByRole('button', { name: 'Subscribe Now' })).toBeEnabled()
  expect(screen.getByLabelText('Limited to 5 · 3 available')).toBeVisible()
})

it('keeps the period with the purchase price and separates the available credit', async () => {
  await renderPlans([plan({ duration_value: 3 })])
  const card = screen.getByRole('article', { name: '苍穹版' })
  const price = card.querySelector('[data-slot=plan-price]')
  expect(price).toHaveTextContent('¥2,000')
  expect(price).toHaveTextContent('/ 3 months')
  const quota = card.querySelector('[data-slot=plan-quota]')
  expect(quota).toHaveAttribute('title', 'Site credits')
  expect(quota).toHaveTextContent('Available Quota')
  expect(quota).toHaveTextContent('$7,800')
  expect(quota).not.toHaveTextContent('¥2,000')
})

it('emphasizes only the recommended action while keeping other plans available', async () => {
  await renderPlans([plan(), plan({ id: 2, title: 'Regular' })])
  const [featured, regular] = screen.getAllByRole('button', {
    name: 'Subscribe Now',
  })
  expect(featured).toHaveClass('bg-[#216bd1]')
  expect(regular).toHaveClass('border-border', 'bg-background')
  expect(regular).toBeEnabled()
})

it('shows an active price discount independently from sales limits and wallet savings', async () => {
  await renderPlans(
    [
      {
        ...plan({
          price_cny: 1088,
          total_amount: 3000000000,
          discount_rate: 0.8,
          discount_starts_at: now - 100,
          discount_ends_at: now + 100,
          limited_sale: true,
          sales_limit: 5,
        }),
        regular_price_cny: 1360,
        regular_price_amount: 280,
        discount_price_cny: 1088,
        paid_count: 1,
        reserved_count: 1,
        remaining_count: 3,
        sold_count: 1,
      },
    ],
    {
      planSavings: new Map([
        [1, { planRatio: 0.1813, rechargeRatio: 0.36, savings: 0.4963 }],
      ]),
    }
  )
  const card = screen.getByRole('article', { name: '苍穹版' })
  expect(within(card).getByText('Limited-time offer')).toBeVisible()
  expect(within(card).getByText('Save ¥272')).toBeVisible()
  expect(within(card).getByLabelText('20% off')).toBeVisible()
  expect(within(card).getByText('¥1,360').tagName).toBe('DEL')
  expect(within(card).getByText('¥1,088')).toBeVisible()
  expect(within(card).getByText('$6,000')).toBeVisible()
  expect(within(card).getByText('Save ≈50%')).toBeVisible()
  expect(
    within(card).getByLabelText('Limited to 5 · 3 available')
  ).toBeVisible()
  expect(within(card).getByText('Payment reservations: 1')).toBeVisible()
  expect(
    within(card).getByRole('button', { name: 'Subscribe Now' })
  ).toBeEnabled()
})

it.each([
  { state: 'future discount', starts: now + 10, ends: now + 20 },
  { state: 'expired discount', starts: now - 20, ends: now },
])(
  'keeps $state at regular price without promotional urgency',
  async ({ starts, ends }) => {
    await renderPlans([
      {
        ...plan({
          price_cny: 1088,
          discount_rate: 0.8,
          discount_starts_at: starts,
          discount_ends_at: ends,
        }),
        regular_price_cny: 1360,
        regular_price_amount: 280,
      },
    ])
    expect(screen.getByText('¥1,360')).toBeVisible()
    expect(screen.queryByText('Limited-time offer')).not.toBeInTheDocument()
    expect(screen.queryByText('¥1,088')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Subscribe Now' })).toBeEnabled()
  }
)

it('restores the regular price at discount expiry without changing quota or ending sales', async () => {
  vi.spyOn(Date, 'now').mockRestore()
  vi.useFakeTimers({ shouldAdvanceTime: true })
  vi.setSystemTime(now * 1000)
  try {
    await renderPlans([
      {
        ...plan({
          price_cny: 1088,
          total_amount: 3000000000,
          discount_rate: 0.8,
          discount_starts_at: now - 100,
          discount_ends_at: now + 1,
        }),
        regular_price_cny: 1360,
        regular_price_amount: 280,
      },
    ])
    expect(screen.getByText('¥1,088')).toBeVisible()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000)
    })
    expect(screen.getByText('¥1,360')).toBeVisible()
    expect(screen.queryByText('Limited-time offer')).not.toBeInTheDocument()
    expect(screen.getByText('$6,000')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Subscribe Now' })).toBeEnabled()
  } finally {
    vi.useRealTimers()
  }
})

it('stops a timed sale even if its price discount still has time remaining', async () => {
  vi.spyOn(Date, 'now').mockRestore()
  vi.useFakeTimers({ shouldAdvanceTime: true })
  vi.setSystemTime(now * 1000)
  try {
    await renderPlans([
      {
        ...plan({
          expires_at: now + 1,
          discount_rate: 0.8,
          discount_starts_at: now - 100,
          discount_ends_at: now + 100,
        }),
        regular_price_cny: 2000,
        regular_price_amount: 280,
      },
    ])
    expect(screen.getByRole('button', { name: 'Subscribe Now' })).toBeEnabled()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000)
    })
    expect(screen.getByRole('button', { name: 'Sale Ended' })).toBeDisabled()
    expect(screen.queryByText('Limited-time offer')).not.toBeInTheDocument()
  } finally {
    vi.useRealTimers()
  }
})

it('keeps zero-stock editions and future sales unavailable without misleading discount claims', async () => {
  await renderPlans([
    plan({ limited_sale: true, sales_limit: 0 }),
    {
      ...plan({
        id: 2,
        title: 'Future plan',
        starts_at: now + 86400,
        discount_rate: 0.8,
        discount_starts_at: now - 100,
        discount_ends_at: now + 100,
      }),
      regular_price_cny: 2000,
      regular_price_amount: 280,
    },
  ])
  expect(screen.getByRole('button', { name: 'Sold Out' })).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Not Started' })).toBeDisabled()
  expect(screen.queryByText('Limited-time offer')).not.toBeInTheDocument()
})

it('renders the Chinese eight-tenths discount without confusing it with 80% off', async () => {
  await renderPlans(
    [
      {
        ...plan({
          price_cny: 1088,
          discount_rate: 0.8,
          discount_starts_at: now - 1,
          discount_ends_at: now + 100,
        }),
        regular_price_cny: 1360,
        regular_price_amount: 280,
      },
    ],
    { language: 'zhCN' }
  )
  const discount = screen.getByLabelText('优惠 20%')
  expect(discount).toHaveTextContent('8折')
  expect(screen.getByText('立省 ¥272')).toBeVisible()
  expect(screen.getByText('¥1,360').tagName).toBe('DEL')
})

it('preserves USD-only discount currency in its original price and saving', async () => {
  await renderPlans([
    {
      ...plan({
        price_cny: 0,
        price_amount: 8,
        discount_rate: 0.8,
        discount_starts_at: now - 1,
        discount_ends_at: now + 100,
      }),
      regular_price_cny: 0,
      regular_price_amount: 10,
    },
  ])
  expect(screen.getByText('$8')).toBeVisible()
  expect(screen.getByText('$10').tagName).toBe('DEL')
  expect(screen.getByText('Save $2')).toBeVisible()
  expect(screen.queryByText(/¥/)).not.toBeInTheDocument()
})

it('keeps plain and timed cards at a shared row height while preserving touch-sized purchase actions', async () => {
  const { container } = await renderPlans([
    plan({ sales_limit: 20 }),
    plan({ id: 2, title: 'Timed plan', expires_at: now + 3600 }),
  ])
  expect(
    container.querySelector('[data-slot="subscription-plan-grid"]')
  ).toHaveClass('items-stretch')
  expect(
    container.querySelector('[data-slot=subscription-plan-grid]')
  ).not.toHaveClass('auto-rows-fr')
  for (const card of screen.getAllByRole('article')) {
    expect(card.querySelector('[data-slot="card-content"]')).toHaveClass(
      'h-full'
    )
    expect(card.querySelector('[data-slot="plan-price-quota"]')).toHaveClass(
      'grid-cols-2',
      'items-end'
    )
    expect(
      within(card).getByRole('button', { name: 'Subscribe Now' })
    ).toHaveClass('min-h-11')
  }
  expect(container.querySelectorAll('[data-slot=plan-stock]')).toHaveLength(1)
  expect(screen.getByLabelText('Limited to 20 · 20 available')).toBeVisible()
  expect(screen.getByRole('timer', { name: 'Ends in' })).toBeVisible()
})

it('shows allowed groups instead of obsolete GPT-only subtitles and preserves custom copy', async () => {
  await renderPlans([
    plan({ allowed_groups: ['【新】GPT稳定号池', 'claude混池'] }),
    plan({ id: 2, title: 'Custom plan', subtitle: 'Team allowance' }),
  ])
  const mixed = within(screen.getByRole('article', { name: '苍穹版' }))
  expect(
    within(mixed.getByRole('list')).getByText('【新】GPT稳定号池')
  ).toBeVisible()
  expect(mixed.getByText('claude混池')).toBeVisible()
  const legacy = within(screen.getByRole('article', { name: 'Custom plan' }))
  expect(
    within(legacy.getByRole('list')).getByText('【新】GPT稳定号池')
  ).toBeVisible()
  expect(screen.queryByText('仅限 GPT 模型')).not.toBeInTheDocument()
  expect(screen.getByText('Team allowance')).toBeVisible()
})

it('aligns pricing before offers and keeps freeze card counts in the shared benefits list', async () => {
  const discounted = {
    ...plan({
      id: 1,
      title: 'Discount plan',
      freeze_cards: 2,
      discount_rate: 0.8,
      discount_starts_at: now - 60,
      discount_ends_at: now + 3600,
    }),
    regular_price_cny: 2000,
    regular_price_amount: 280,
  }
  await renderPlans([
    discounted,
    plan({ id: 2, title: 'Regular plan', freeze_cards: 0 }),
  ])
  const card = screen.getByRole('article', { name: 'Discount plan' })
  const pricing = card.querySelector('[data-slot=plan-price-quota]')
  const promotion = card.querySelector('[data-slot=plan-promotion]')
  const benefits = card.querySelector('[data-slot=plan-benefits]')
  if (!pricing || !promotion || !benefits) {
    throw new Error('Missing plan comparison sections')
  }
  expect(
    pricing.compareDocumentPosition(promotion) &
      Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy()
  expect(
    promotion.compareDocumentPosition(benefits) &
      Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy()
  expect(within(benefits as HTMLElement).getByText('2 cards')).toBeVisible()
  expect(card.querySelector('[data-slot=plan-identity]')).not.toHaveTextContent(
    'Bonus freeze cards'
  )
  const regular = screen.getByRole('article', { name: 'Regular plan' })
  expect(regular.querySelector('[data-slot=plan-promotion]')).toBeNull()
  expect(
    within(regular).queryByText('Bonus freeze cards')
  ).not.toBeInTheDocument()
  expect(
    within(regular).getByRole('button', { name: 'Subscribe Now' })
  ).toBeEnabled()
})

it.each([0, undefined])(
  'omits the freeze card benefit when the configured bonus is %s',
  async (freezeCards) => {
    await renderPlans([plan({ freeze_cards: freezeCards })])
    const card = within(screen.getByRole('article', { name: '苍穹版' }))
    expect(card.queryByText('Bonus freeze cards')).not.toBeInTheDocument()
    expect(card.getByText('Quota Reset')).toBeVisible()
    expect(card.getByText('Unlimited purchases')).toBeVisible()
  }
)

it('shows group rates together below the divider without a separate savings trigger', async () => {
  await renderPlans([plan()], {
    planSavings: new Map([
      [1, { planRatio: 0.27, rechargeRatio: 0.36, savings: 0.25 }],
    ]),
  })
  const card = screen.getByRole('article', { name: '苍穹版' })
  const content = card.querySelector('[data-slot=plan-benefits-content]')
  if (!content) throw new Error('Missing benefit content area')
  expect(content).toHaveClass('border-t')
  const table = within(content as HTMLElement).getByRole('table', {
    name: 'Pricing details',
  })
  expect(within(table).getByText('【新】GPT稳定号池')).toBeVisible()
  expect(within(table).getByText('0.27x')).toBeVisible()
  expect(within(table).getByText('0.36x')).toBeVisible()
  expect(within(content as HTMLElement).getByText('Quota Reset')).toBeVisible()
  expect(
    within(card).queryByRole('button', { name: 'Pricing details' })
  ).not.toBeInTheDocument()
  expect(card.querySelector('[data-slot=accordion-content]')).toBeNull()
})

it('keeps flexible space above the reset rules so actions line up across group counts', async () => {
  await renderPlans(
    [
      plan({ allowed_groups: ['GPT'] }),
      plan({
        id: 2,
        title: 'Multiple groups',
        allowed_groups: ['GPT', 'fast'],
      }),
    ],
    { pricingContext: { groups: undefined, rechargePricing: null } }
  )
  expect(
    screen.getAllByRole('table', { name: 'Pricing details' })
  ).toHaveLength(2)
  expect(
    screen.getAllByText('Assumes quota is used before expiry or reset')
  ).toHaveLength(1)
  for (const card of screen.getAllByRole('article')) {
    const benefits = card.querySelector('[data-slot=plan-benefits-content]')
    expect(benefits).toHaveClass('flex-1', 'flex-col')
    expect(card.querySelector('[data-slot=plan-benefits]')).toHaveClass(
      'mt-auto'
    )
  }
})

it('keeps the disabled payment explanation readable in the action area', async () => {
  await renderPlans([plan()], { paymentEnabled: false })
  expect(
    screen.getByRole('button', { name: 'Online payment disabled by admin' })
  ).toHaveClass('min-h-11', 'whitespace-normal')
})
