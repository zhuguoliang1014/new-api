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
  flexRender,
  getCoreRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterAll, afterEach, beforeEach, expect, test, vi } from 'vitest'

import en from '@/i18n/locales/en.json'
import zh from '@/i18n/locales/zh.json'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import type { UsageLog } from '../../data/schema'
import type { LogOtherData } from '../../types'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { LogEventSummary } from '../log-event-summary'
import { UsageLogsProvider } from '../usage-logs-provider'

vi.mock('@lobehub/icons', () => ({}))
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: (props: {
    to: string
    search?: { image_result?: string }
    children?: React.ReactNode
  }) => (
    <a
      href={`${props.to}${props.search?.image_result ? `?image_result=${props.search.image_result}` : ''}`}
    >
      {props.children}
    </a>
  ),
}))
vi.hoisted(() => {
  vi.stubGlobal('localStorage', {
    getItem: () => null,
    setItem: () => undefined,
    removeItem: () => undefined,
  })
})
afterAll(() => vi.unstubAllGlobals())

function makeLog(other: LogOtherData, type = 2): UsageLog {
  return {
    id: 1,
    user_id: 1,
    created_at: 1,
    type,
    content: '',
    username: 'user',
    token_name: 'token',
    model_name: 'wan2.5-i2v-preview',
    quota: 5000,
    prompt_tokens: 0,
    completion_tokens: 0,
    use_time: 0,
    is_stream: false,
    channel: 1,
    channel_name: '',
    token_id: 1,
    group: 'default',
    ip: '',
    other: JSON.stringify(other),
    request_id: 'req-1',
    upstream_request_id: '',
  }
}

function DetailPreview(props: {
  other: LogOtherData
  isAdmin: boolean
  columnId?: string
  type?: number
}) {
  const table = useReactTable({
    data: [makeLog(props.other, props.type)],
    columns: useCommonLogsColumns(props.isAdmin, false),
    getCoreRowModel: getCoreRowModel(),
  })
  const cell = table
    .getRowModel()
    .rows[0].getAllCells()
    .find((item) => item.column.id === (props.columnId ?? 'content'))
  if (!cell) throw new Error('The log must have a content column')
  return flexRender(cell.column.columnDef.cell, cell.getContext())
}
const plugin = {
  key: 'incho',
  name: 'Incho',
  version: '1.0.1',
  author: { name: 'Plugin maintainer' },
}
const previousConfig = useSystemConfigStore.getState().config
let client: QueryClient
const i18n = createInstance()
beforeEach(async () => {
  await i18n.init({
    lng: 'en',
    resources: { en },
    interpolation: { escapeValue: false },
  })
  useSystemConfigStore
    .getState()
    .setConfig({ currency: { ...DEFAULT_CURRENCY_CONFIG } })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(['status'], {}, { updatedAt: Date.now() + 60_000 })
  client.setQueryData(
    ['pricing'],
    { data: [], vendors: [] },
    { updatedAt: Date.now() + 60_000 }
  )
})
afterEach(() => {
  client.clear()
  useSystemConfigStore.getState().setConfig(previousConfig)
})
function renderPreview(other: LogOtherData, isAdmin = true, type?: number) {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <DetailPreview other={other} isAdmin={isAdmin} type={type} />
      </QueryClientProvider>
    </I18nextProvider>
  )
  return screen.getByRole('button', { name: /./ })
}

test('keeps log details open when the parent refreshes with unchanged data', async () => {
  const other = { model_price: 0.25 }
  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </I18nextProvider>
  )
  const { rerender } = render(<DetailPreview other={other} isAdmin />, {
    wrapper,
  })
  fireEvent.click(screen.getByRole('button', { name: 'Per-call · $0.25' }))
  expect(await screen.findByRole('dialog')).toBeVisible()
  rerender(<DetailPreview other={other} isAdmin />)
  expect(screen.getByRole('dialog')).toBeVisible()
})

test.each([
  {
    name: 'fixed expression zero price',
    other: {
      billing_mode: 'tiered_expr',
      billing_unit: 'request' as const,
      fixed_price: 0,
      matched_tier: 'free',
      expr_b64: btoa('tier("free", fixed(0))'),
    },
    expected: 'free · Per-call $0/request',
  },
  {
    name: 'fixed expression trace outside the display grammar',
    other: {
      billing_mode: 'tiered_expr',
      billing_unit: 'request' as const,
      fixed_price: 0.01,
      matched_tier: 'priority',
      expr_b64: btoa(
        'param("fast") == true ? tier("priority", fixed(0.01)) : tier("tokens", p * 2)'
      ),
    },
    expected: 'priority · Per-call $0.01/request',
  },
  {
    name: 'parsed token expression',
    other: {
      billing_mode: 'tiered_expr',
      matched_tier: 'standard',
      expr_b64: btoa('tier("standard", p * 2 + c * 10)'),
    },
    expected: 'standard · $2 / $10/M',
  },
  {
    name: 'per-call',
    other: { model_price: 0.25 },
    expected: 'Per-call · $0.25',
  },
  {
    name: 'standard',
    other: { model_ratio: 1, completion_ratio: 2 },
    expected: 'Standard · $2 / $4/M',
  },
  {
    name: 'zero price fallback',
    other: { model_price: 0, group_ratio: 1 },
    expected: 'Group Ratio 1x',
  },
  { name: 'missing price fallback', other: {}, expected: '—' },
])('$name stays visible without a plugin counter', ({ other, expected }) => {
  const preview = renderPreview({
    ...other,
    admin_info: { task_plugin: plugin },
  })
  expect(preview.textContent).toBe(expected)
})

test.each([
  {
    tier: 'standard',
    billingUnit: 'token' as const,
    fixedPrice: undefined,
    expected: 'Dynamic Pricing · standard',
  },
  {
    tier: 'long_context',
    billingUnit: 'token' as const,
    fixedPrice: undefined,
    expected: 'Dynamic Pricing · long_context',
  },
  {
    tier: 'free_small_output',
    billingUnit: 'request' as const,
    fixedPrice: 0,
    expected: 'free_small_output · Per-call $0/request',
  },
])(
  'nested expression preserves the recorded $tier settlement in the list',
  ({ tier, billingUnit, fixedPrice, expected }) => {
    const expression = `len <= 272000
      ? (c > 5
        ? tier("standard", p * 2 + c * 10 + cr * 0.1 + cc * 2.5)
        : tier("free_small_output", fixed(0)))
      : (c > 5
        ? tier("long_context", p * 5 + c * 22.5 + cr * 0.5)
        : tier("free_small_output", fixed(0)))`
    const preview = renderPreview({
      billing_mode: 'tiered_expr',
      billing_unit: billingUnit,
      fixed_price: fixedPrice,
      matched_tier: tier,
      expr_b64: btoa(expression),
    })
    expect(preview.textContent).toBe(expected)
  }
)

test.each([
  { name: 'missing expression', expr: undefined },
  { name: 'invalid encoded expression', expr: '%' },
  {
    name: 'tier absent from the parsed expression',
    expr: btoa('tier("different", p * 99 + c * 99)'),
  },
])(
  'token pricing with $name preserves the saved tier without guessing prices',
  ({ expr }) => {
    const preview = renderPreview({
      billing_mode: 'tiered_expr',
      matched_tier: 'recorded',
      expr_b64: expr,
    })
    expect(preview.textContent).toBe('Dynamic Pricing · recorded')
  }
)

test.each([false, true])(
  'dynamic pricing without a saved tier uses a localized neutral fallback for task=%s',
  async (isTask) => {
    i18n.addResourceBundle('zh', 'translation', zh.translation)
    const preview = renderPreview({
      is_task: isTask,
      billing_mode: 'tiered_expr',
      expr_b64: btoa(
        isTask
          ? 'tier("base", u("clips") * 0.25)'
          : 'tier("base", p * 2 + c * 10)'
      ),
    })
    expect(preview.textContent).toBe(
      'Dynamic Pricing · Special billing expression'
    )
    await act(() => i18n.changeLanguage('zh'))
    expect(
      screen.getByRole('button', { name: '动态计费 · 特殊计费表达式' })
    ).toBeVisible()
  }
)

test('system logs show the exact subscription credit in the viewer language', async () => {
  i18n.addResourceBundle('zh', 'translation', zh.translation)
  const log = makeLog(
    {
      content_parts: [
        {
          key: 'The remaining {{quota}} from subscription #{{id}} was automatically added to your balance.',
          params: { quota: '＄0.030002', id: 42 },
        },
      ],
    },
    4
  )
  render(
    <I18nextProvider i18n={i18n}>
      <UsageLogsProvider>
        <LogEventSummary log={log} />
      </UsageLogsProvider>
    </I18nextProvider>
  )
  expect(
    screen.getByText(
      'The remaining ＄0.030002 from subscription #42 was automatically added to your balance.'
    )
  ).toBeVisible()
  await act(() => i18n.changeLanguage('zh'))
  expect(
    screen.getByText('订阅 #42 的剩余额度 ＄0.030002 已自动转入你的余额。')
  ).toBeVisible()
})

test('top-up content_parts render in the viewer language', async () => {
  i18n.addResourceBundle('zh', 'translation', {
    'Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}':
      '在线充值成功，充值额度：{{quota}}，支付金额：{{amount}}',
  })
  await i18n.changeLanguage('zh')
  const preview = renderPreview(
    {
      content_parts: [
        {
          key: 'Online top-up succeeded, amount added: {{quota}}, payment amount: {{amount}}',
          params: { quota: '$10.000000', amount: '10.00' },
        },
      ],
    },
    false,
    1
  )
  expect(preview.textContent).toBe(
    '在线充值成功，充值额度：$10.000000，支付金额：10.00'
  )
})

test('quota saturation remains first and only billing adds to the counter', () => {
  const preview = renderPreview({
    model_price: 0.25,
    admin_info: {
      task_plugin: plugin,
      quota_saturation: {
        op: 'round',
        kind: 'overflow',
        original: 3e9,
        clamped: 2147483647,
      },
    },
  })
  expect(preview.textContent).toBe('Quota clamped+1')
})

test.each([true, false])(
  'plugin information in the opened dialog respects admin=%s',
  async (isAdmin) => {
    const preview = renderPreview(
      { model_price: 0.25, admin_info: { task_plugin: plugin } },
      isAdmin
    )
    expect(preview.textContent).toBe('Per-call · $0.25')
    fireEvent.click(preview)
    const dialog = within(await screen.findByRole('dialog'))
    if (isAdmin) {
      expect(dialog.getByText('Incho')).toBeVisible()
      expect(dialog.getByText('1.0.1')).toBeVisible()
      expect(dialog.getByText('Plugin maintainer')).toBeVisible()
    } else {
      expect(dialog.queryByText('Incho')).not.toBeInTheDocument()
      expect(dialog.queryByText('Plugin maintainer')).not.toBeInTheDocument()
    }
  }
)

test.each([
  {
    expression: 'tier("music", u("clips") * 0.25)',
    tier: 'music',
    expected: 'music · clips $0.25/unit',
  },
  {
    expression:
      'u("mode") == "pro" ? tier("pro", u("seconds") * 0.8) : tier("std", u("seconds") * 0.4)',
    tier: 'pro',
    expected: 'pro · seconds $0.8/second',
  },
  {
    expression: 'tier("tokens", u("tokens") * 9.8 / 1000000)',
    tier: 'tokens',
    expected: 'tokens · tokens $9.8/1M token',
  },
  {
    expression: 'tier("free", u("clips") * 0)',
    tier: 'free',
    expected: 'free · clips $0/unit',
  },
  {
    expression: 'tier("mixed", 0.1 + u("clips") * 0.25 + u("units") * 0.14)',
    tier: 'mixed',
    expected:
      'mixed · clips $0.25/unit · units $0.14/credit · Additional charge $0.1/request',
  },
])(
  'task expression $tier shows its recorded unit price',
  ({ expression, tier, expected }) => {
    client.setQueryData(['pricing'], {
      data: [
        {
          model_name: 'wan2.5-i2v-preview',
          billing_expr: 'tier("current", u("clips") * 99)',
          billing_usage_schema: {
            clips: { type: 'number', unit: 'count' },
            seconds: { type: 'number', unit: 'second' },
            tokens: { type: 'number', unit: 'token' },
            units: { type: 'number', unit: 'credit' },
            mode: { enum: ['pro', 'std'] },
          },
        },
      ],
      vendors: [],
    })
    const preview = renderPreview({
      is_task: true,
      billing_mode: 'tiered_expr',
      expr_b64: Buffer.from(expression).toString('base64'),
      matched_tier: tier,
      model_price: 0,
      admin_info: { task_plugin: plugin },
    })
    expect(preview.textContent).toBe(expected)
  }
)

test('task log prices use localized unit labels from pricing metadata', async () => {
  client.setQueryData(['pricing'], {
    data: [
      {
        model_name: 'wan2.5-i2v-preview',
        billing_usage_schema: {
          images: {
            type: 'number',
            unit: 'count',
            unitLabel: { en: 'image', zh: '张' },
          },
        },
      },
    ],
    vendors: [],
  })
  const preview = renderPreview({
    is_task: true,
    billing_mode: 'tiered_expr',
    expr_b64: btoa('tier("images", u("images") * 0.25)'),
    matched_tier: 'images',
  })
  expect(preview).toHaveTextContent('images · images $0.25/image')
  await act(() => i18n.changeLanguage('zh-CN'))
  expect(
    screen.getByRole('button', { name: /images · images/ })
  ).toHaveTextContent('images · images $0.25/张')
})

test('task log prices select the executing provider’s schema', () => {
  client.setQueryData(['pricing'], {
    data: [
      {
        model_name: 'wan2.5-i2v-preview',
        billing_usage_schema: { seconds: { type: 'number', unit: 'second' } },
        billing_plugin_variants: [
          {
            plugin_key: 'beta',
            plugin_name: 'Beta',
            billing_expr: 'tier("images", u("images") * 0.25)',
            billing_usage_schema: {
              images: {
                type: 'number',
                unit: 'count',
                unitLabel: { en: 'image' },
              },
            },
          },
        ],
      },
    ],
    vendors: [],
  })
  const preview = renderPreview({
    is_task: true,
    billing_mode: 'tiered_expr',
    expr_b64: btoa('tier("images", u("images") * 0.25)'),
    matched_tier: 'images',
    admin_info: {
      task_plugin: { key: 'beta', name: 'Beta', version: '1.0.0' },
    },
  })
  expect(preview).toHaveTextContent('images · images $0.25/image')
})

test.each(['missing schema', 'unsupported expression', 'unknown tier'])(
  'task pricing with %s preserves the saved tier without guessing prices',
  (scenario) => {
    if (scenario !== 'missing schema') {
      client.setQueryData(['pricing'], {
        data: [
          {
            model_name: 'wan2.5-i2v-preview',
            billing_usage_schema: { clips: { type: 'number', unit: 'count' } },
          },
        ],
        vendors: [],
      })
    }
    const expression =
      scenario === 'unsupported expression'
        ? 'tier("music", max(u("clips"), 1) * 0.25)'
        : 'tier("music", u("clips") * 0.25)'
    const preview = renderPreview({
      is_task: true,
      billing_mode: 'tiered_expr',
      expr_b64: Buffer.from(expression).toString('base64'),
      matched_tier: scenario === 'unknown tier' ? 'old' : 'music',
    })
    expect(preview.textContent).toBe(
      `Dynamic Pricing · ${scenario === 'unknown tier' ? 'old' : 'music'}`
    )
  }
)

test.each([
  { source: 'wallet', label: 'Balance' },
  { source: 'subscription', label: 'Subscription' },
])('cost includes the recorded $label billing method', ({ source, label }) => {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <UsageLogsProvider>
          <DetailPreview
            isAdmin={false}
            columnId='quota'
            other={{ billing_source: source as 'wallet' | 'subscription' }}
          />
        </UsageLogsProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
  expect(screen.getByText(label)).toBeVisible()
})

test('historical costs without a billing source omit the badge', () => {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <UsageLogsProvider>
          <DetailPreview isAdmin={false} columnId='quota' other={{}} />
        </UsageLogsProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
  expect(screen.getByText('$0.01')).toBeVisible()
  expect(screen.queryByText('Balance')).not.toBeInTheDocument()
  expect(screen.queryByText('Subscription')).not.toBeInTheDocument()
})

test('token column keeps only the key and group while cost owns multipliers', () => {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <UsageLogsProvider>
          <DetailPreview
            isAdmin={false}
            columnId='token_name'
            other={{
              billing_source: 'subscription',
              billing_group_ratio: 1,
              billing_ratio_source: 'subscription_unit',
              subscription_purchase_ratio: 0.225,
              endpoint: 'us.aiproxycode.com',
              endpoint_ratio: 0.95,
            }}
          />
        </UsageLogsProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
  expect(screen.getByText('token')).toBeVisible()
  expect(screen.queryByText(/0\.225|0\.95/)).not.toBeInTheDocument()
})

test.each([
  { ratio: 0.2353, expected: '0.235' },
  { ratio: 0.2308, expected: '0.23' },
  { ratio: 0.99999, expected: '0.999' },
  { ratio: 1.001, expected: '1.001' },
  { ratio: 0.45, expected: '0.45' },
  { ratio: 0, expected: '0' },
  { ratio: 1e-7, expected: '0' },
])(
  'cost column truncates $ratio to $expected with at most three decimal places',
  ({ ratio, expected }) => {
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <UsageLogsProvider>
            <DetailPreview
              isAdmin={false}
              columnId='quota'
              other={{ billing_group_ratio: ratio }}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(
      screen.getByLabelText(`Billing multiplier: ×${expected}`)
    ).toBeVisible()
  }
)

test.each([
  { ratio: 0.2353, expected: '0.235' },
  { ratio: 0.2308, expected: '0.23' },
  { ratio: 0.99999, expected: '0.999' },
])(
  'cost column truncates purchased plan ratio $ratio to $expected',
  ({ ratio, expected }) => {
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <UsageLogsProvider>
            <DetailPreview
              isAdmin={false}
              columnId='quota'
              other={{
                billing_source: 'subscription',
                billing_group_ratio: 1,
                billing_ratio_source: 'subscription_unit',
                subscription_purchase_ratio: ratio,
              }}
            />
          </UsageLogsProvider>
        </QueryClientProvider>
      </I18nextProvider>
    )
    expect(screen.getByLabelText(`Plan multiplier: ×${expected}`)).toBeVisible()
  }
)

test('cost column identifies restricted subscription rate even when legacy group fields contain 0.36', () => {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <UsageLogsProvider>
          <DetailPreview
            isAdmin={false}
            columnId='quota'
            other={{
              billing_source: 'subscription',
              billing_group_ratio: 1,
              billing_ratio_source: 'subscription_unit',
              group_ratio: 0.36,
              user_group_ratio: 0.36,
            }}
          />
        </UsageLogsProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
  expect(screen.getByLabelText('Billing multiplier: ×1')).toBeVisible()
  expect(screen.queryByText(/0\.36x/)).not.toBeInTheDocument()
})

test('cost column shows the purchased plan multiplier and updates its explanation when switching language', async () => {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <UsageLogsProvider>
          <DetailPreview
            isAdmin={false}
            columnId='quota'
            other={{
              billing_source: 'subscription',
              billing_group_ratio: 1,
              billing_ratio_source: 'subscription_unit',
              subscription_purchase_ratio: 0.18,
              group_ratio: 0.36,
            }}
          />
        </UsageLogsProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
  expect(screen.getByLabelText('Plan multiplier: ×0.18')).toBeVisible()
  expect(screen.getByLabelText('Plan multiplier: ×0.18')).toHaveAttribute(
    'title',
    'The plan discount is already included in the credited quota. Usage is deducted at 1x without applying the purchase multiplier again.'
  )
  i18n.addResourceBundle('zh', 'translation', zh.translation)
  await act(async () => {
    await i18n.changeLanguage('zh')
  })
  expect(screen.getByLabelText('套餐倍率: ×0.18')).toHaveAttribute(
    'title',
    '套餐优惠已折算为到账额度，使用时按 1 倍扣减，不会重复计算套餐倍率。'
  )
  expect(
    screen.queryByText('Restricted subscription · 1x')
  ).not.toBeInTheDocument()
})

test.each([
  { isAdmin: true, type: 2, visible: true },
  { isAdmin: false, type: 2, visible: false },
  { isAdmin: true, type: 6, visible: false },
])(
  'subscription cost equivalent visibility for admin=$isAdmin, log type=$type',
  ({ isAdmin, type, visible }) => {
    render(
      <I18nextProvider i18n={i18n}>
        <DetailPreview
          isAdmin={isAdmin}
          type={type}
          columnId='quota'
          other={{
            billing_source: 'subscription',
            billing_ratio_source: 'subscription_unit',
            billing_group_ratio: 1,
            subscription_purchase_ratio: 0.25,
            subscription_consumed: 10901,
            group_ratio: 0.36,
          }}
        />
      </I18nextProvider>
    )
    expect(screen.getByText('$0.021802')).toBeVisible()
    if (visible) {
      const equivalent = screen.getByLabelText(
        'Subscription equivalent: $0.005451'
      )
      expect(equivalent).toBeVisible()
      expect(
        screen.getByText('$0.021802').compareDocumentPosition(equivalent) &
          Node.DOCUMENT_POSITION_FOLLOWING
      ).toBeTruthy()
    } else {
      expect(
        screen.queryByLabelText(/Subscription equivalent/)
      ).not.toBeInTheDocument()
    }
  }
)

test('subscription equivalent applies the purchase rate once and follows currency and language changes', async () => {
  render(
    <I18nextProvider i18n={i18n}>
      <DetailPreview
        isAdmin
        columnId='quota'
        other={{
          billing_source: 'subscription',
          billing_ratio_source: 'subscription_plan',
          billing_group_ratio: 0.75,
          subscription_purchase_ratio: 0.2,
          subscription_consumed: 12500,
        }}
      />
    </I18nextProvider>
  )
  expect(screen.getByText('$0.025')).toBeVisible()
  expect(screen.getByLabelText('Subscription equivalent: $0.005')).toBeVisible()

  i18n.addResourceBundle('zh', 'translation', zh.translation)
  await act(() => i18n.changeLanguage('zh'))
  expect(screen.getByLabelText('订阅折算: $0.005')).toBeVisible()
  act(() => {
    useSystemConfigStore.getState().setConfig({
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType: 'CNY',
        usdExchangeRate: 7,
      },
    })
  })
  expect(screen.getByText('¥0.175')).toBeVisible()
  expect(screen.getByLabelText('订阅折算: ¥0.035')).toBeVisible()
})

test.each([
  {
    name: 'missing purchase rate',
    source: 'subscription',
    purchaseRatio: undefined,
  },
  { name: 'invalid purchase rate', source: 'subscription', purchaseRatio: -1 },
  {
    name: 'wallet log with subscription metadata',
    source: 'wallet',
    purchaseRatio: 0.25,
  },
])('does not invent an equivalent for $name', ({ source, purchaseRatio }) => {
  render(
    <I18nextProvider i18n={i18n}>
      <DetailPreview
        isAdmin
        columnId='quota'
        other={{
          billing_source: source,
          billing_ratio_source: 'subscription_unit',
          billing_group_ratio: 1,
          subscription_purchase_ratio: purchaseRatio,
        }}
      />
    </I18nextProvider>
  )
  expect(screen.getByText('$0.01')).toBeVisible()
  expect(
    screen.queryByLabelText(/Subscription equivalent/)
  ).not.toBeInTheDocument()
})

test('shows zero equivalent for a subscription request with no deduction', () => {
  render(
    <I18nextProvider i18n={i18n}>
      <DetailPreview
        isAdmin
        columnId='quota'
        other={{
          billing_source: 'subscription',
          billing_ratio_source: 'subscription_unit',
          billing_group_ratio: 1,
          subscription_purchase_ratio: 0.25,
          subscription_consumed: 0,
        }}
      />
    </I18nextProvider>
  )
  expect(screen.getByText('$0')).toBeVisible()
  expect(screen.getByLabelText('Subscription equivalent: $0')).toBeVisible()
})

test('offers a free recovery link only for logs with saved image results', async () => {
  const id = 'image-recovery-fixture-0001'
  fireEvent.click(renderPreview({ image_recovery_id: id }, false))
  const dialog = screen.getByRole('dialog')
  expect(
    within(dialog).getByRole('link', { name: 'View saved images' })
  ).toHaveAttribute('href', `/image-playground?image_result=${id}`)
  expect(
    within(dialog).getByText(
      'Images are kept for 10 hours after submission. Retrieving them does not generate or charge again.'
    )
  ).toBeVisible()
})

test('does not offer retrieval after the saved image has expired', async () => {
  fireEvent.click(
    renderPreview(
      {
        image_recovery_id: 'image-recovery-fixture-0001',
        image_recovery_expires_at: 1,
      },
      false
    )
  )
  const dialog = screen.getByRole('dialog')
  expect(
    within(dialog).queryByRole('link', { name: 'View saved images' })
  ).not.toBeInTheDocument()
  expect(within(dialog).getByText('Expired')).toBeVisible()
})
