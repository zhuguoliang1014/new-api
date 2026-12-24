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
  getCoreRowModel,
  useReactTable,
  type VisibilityState,
} from '@tanstack/react-table'
import { render, screen, within, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'

import { usageLogSchema, type UsageLog } from '../../data/schema'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { UsageLogsMobileList } from '../usage-logs-mobile-card'
import { UsageLogsProvider, useUsageLogsContext } from '../usage-logs-provider'

const longName = 'enterprise-production-failover-2026-without-any-short-alias'
const log = usageLogSchema.parse({
  id: 1,
  user_id: 2,
  created_at: 1788840000,
  type: 2,
  content: '',
  model_name: longName,
  username: 'production-admin',
  channel: 372,
  channel_name: longName,
  token_name: 'backend-production-token',
  group: 'enterprise-production',
  quota: 123456789,
  use_time: 1.5,
  prompt_tokens: 1200,
  completion_tokens: 800,
  other: JSON.stringify({
    cache_tokens: 300,
    cache_creation_tokens_5m: 200,
    model_ratio: 1,
  }),
})

function Fixture(props: {
  admin?: boolean
  visibility?: VisibilityState
  logs?: UsageLog[]
  loading?: boolean
}) {
  const columns = useCommonLogsColumns(props.admin ?? true, false)
  const context = useUsageLogsContext()
  const table = useReactTable({
    data: props.logs ?? [log],
    columns,
    getCoreRowModel: getCoreRowModel(),
    state: { columnVisibility: props.visibility ?? {} },
  })
  return (
    <>
      <button type='button' onClick={() => context.setSensitiveVisible(false)}>
        Hide sensitive data
      </button>
      <UsageLogsMobileList
        table={table}
        logCategory='common'
        isLoading={props.loading}
      />
    </>
  )
}

function renderLogs(props: Parameters<typeof Fixture>[0] = {}) {
  return render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <UsageLogsProvider>
        <Fixture {...props} />
      </UsageLogsProvider>
    </QueryClientProvider>
  )
}

it('shows model mismatch evidence when tapping the mobile model badge', async () => {
  const user = userEvent.setup()
  renderLogs({
    logs: [
      {
        ...log,
        other: JSON.stringify({
          response_model: {
            requested_model: longName,
            upstream_model: 'mapped-model',
            returned_model: 'unexpected-model',
          },
        }),
      },
    ],
  })
  await user.click(
    screen.getByRole('button', {
      name: `Model: ${longName}, Response model: unexpected-model`,
    })
  )
  const dialog = await screen.findByRole('dialog', { name: 'Model' })
  expect(
    within(dialog).getByText('Response model: unexpected-model')
  ).toBeVisible()
  expect(within(dialog).getByText('mapped-model')).toBeVisible()
  expect(within(dialog).getByText('unexpected-model')).toBeVisible()
})

it('opens long channel text on tap and copies the complete value', async () => {
  const user = userEvent.setup()
  const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
  renderLogs()
  await user.click(
    screen.getByRole('button', { name: `Channel: ${longName} #372` })
  )
  const dialog = await screen.findByRole('dialog', { name: 'Channel' })
  expect(within(dialog).getByText(`${longName} #372`)).toHaveClass(
    '[overflow-wrap:anywhere]'
  )
  await user.click(
    within(dialog).getByRole('button', { name: 'Copy to clipboard' })
  )
  expect(copy).toHaveBeenCalledWith(`${longName} #372`)
  await user.keyboard('{Escape}')
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  expect(
    screen.getByRole('button', { name: `Channel: ${longName} #372` })
  ).toHaveFocus()
})

it.each([false, true])(
  'copies the full mobile model name with the keyboard without opening details when there is no mapping or difference (response observed: %s)',
  async (observed) => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    renderLogs({
      logs: [
        {
          ...log,
          other: observed
            ? JSON.stringify({
                response_model: {
                  requested_model: longName,
                  upstream_model: longName,
                  returned_model: longName,
                },
              })
            : log.other,
        },
      ],
    })
    const button = screen.getByRole('button', { name: `Model: ${longName}` })
    const modelText = within(button).getByText(longName)
    expect(modelText).toHaveClass(
      'line-clamp-2',
      'leading-5',
      '[overflow-wrap:anywhere]'
    )
    expect(modelText.closest('[data-slot="status-badge"]')).toHaveClass(
      'max-w-full',
      'min-h-6',
      'py-px'
    )
    button.focus()
    await user.keyboard('{Enter}')
    expect(copy).toHaveBeenCalledWith(longName)
    expect(
      screen.queryByRole('dialog', { name: 'Model' })
    ).not.toBeInTheDocument()
  }
)

it('hides sensitive names and disables full-text inspection when privacy is enabled', async () => {
  const user = userEvent.setup()
  renderLogs()
  await user.click(screen.getByRole('button', { name: 'Hide sensitive data' }))
  expect(screen.queryByText('production-admin')).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: /Channel:/ })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: /Token:/ })
  ).not.toBeInTheDocument()
})

it('respects hidden columns and omits admin fields in the self view', () => {
  renderLogs({
    admin: false,
    visibility: { token_name: false, model_name: false },
  })
  expect(
    screen.queryByRole('button', {
      name: /Channel:|User:|Token:|Group:|Model:/,
    })
  ).not.toBeInTheDocument()
  expect(screen.queryByText('enterprise-production')).not.toBeInTheDocument()
})

it('keeps input, output and cache quantities readable without empty metric cells', () => {
  renderLogs()
  expect(screen.getByText('Input')).toBeVisible()
  expect(screen.getByText('Output')).toBeVisible()
  expect(screen.getByText(/300/)).toBeVisible()
  expect(screen.getByText('Cache ↑ 200')).toBeVisible()
})

it('shows the established empty state when no logs exist', () => {
  renderLogs({ logs: [] })
  expect(screen.getByText('No Logs Found')).toBeVisible()
})

it.each([false, true])(
  'puts recorded timings in the performance summary for streaming=%s',
  (streaming) => {
    renderLogs({
      logs: [
        {
          ...log,
          is_stream: streaming,
          use_time: 58,
          other: JSON.stringify({ frt: 58000 }),
        },
      ],
    })
    const duration = screen.getByText('Duration')
    expect(duration.nextElementSibling).toHaveTextContent('58.0s')
    if (streaming) {
      expect(
        screen.getByText('First token').nextElementSibling
      ).toHaveTextContent('58.0s')
      expect(screen.getByText('14 t/s')).toBeVisible()
    } else {
      expect(screen.queryByText('First token')).not.toBeInTheDocument()
      expect(screen.queryByText(/ t\/s$/)).not.toBeInTheDocument()
    }
  }
)

it.each([
  {
    scenario: 'a fast first token and sustained throughput',
    frt: 3000,
    tokens: 900,
    firstTokenColor: 'text-success',
    totalTimeColor: 'text-success',
  },
  {
    scenario: 'first-token and throughput warning thresholds',
    frt: 5000,
    tokens: 450,
    firstTokenColor: 'text-warning',
    totalTimeColor: 'text-warning',
  },
  {
    scenario: 'slow first token and a long response with few output tokens',
    frt: 10000,
    tokens: 99,
    firstTokenColor: 'text-destructive',
    totalTimeColor: 'text-destructive',
  },
  {
    scenario: 'missing first-token timing with a fast output rate',
    frt: undefined,
    tokens: 900,
    firstTokenColor: 'text-muted-foreground',
    totalTimeColor: 'text-success',
  },
])(
  'applies the established timing colors on mobile for $scenario',
  ({ frt, tokens, firstTokenColor, totalTimeColor }) => {
    renderLogs({
      logs: [
        {
          ...log,
          is_stream: true,
          use_time: 30,
          completion_tokens: tokens,
          other: JSON.stringify({ frt }),
        },
      ],
    })
    expect(screen.getByText('First token').nextElementSibling).toHaveClass(
      firstTokenColor
    )
    expect(screen.getByText('Duration').nextElementSibling).toHaveClass(
      totalTimeColor
    )
  }
)

it('shows the upload together on narrow cards even for non-streaming requests', () => {
  renderLogs({
    logs: [
      {
        ...log,
        is_stream: false,
        other: JSON.stringify({
          request_body_bytes: 26_700_000,
          request_body_read_ms: 109,
        }),
      },
    ],
  })
  expect(screen.getByText('Upload')).toBeVisible()
  expect(screen.getByText('109ms · 26.7 MB')).toHaveClass('whitespace-nowrap')
  expect(screen.getByText('Duration')).toBeVisible()
  expect(screen.queryByText('First token')).not.toBeInTheDocument()
})

it('retains the user avatar and model badge in the mobile summary', () => {
  renderLogs()
  expect(screen.getByText('P')).toBeVisible()
  const modelButton = screen.getByRole('button', { name: `Model: ${longName}` })
  expect(modelButton.querySelector('[data-slot="status-badge"]')).not.toBeNull()
})

it('omits unused token and throughput placeholders for async jobs', () => {
  renderLogs({
    logs: [
      {
        ...log,
        prompt_tokens: 0,
        completion_tokens: 0,
        other: JSON.stringify({ is_task: true }),
      },
    ],
  })
  expect(screen.getByText('Async')).toBeVisible()
  expect(screen.queryByText('Input')).not.toBeInTheDocument()
  expect(screen.queryByText(/ t\/s$/)).not.toBeInTheDocument()
})

it('labels a task whose result was returned in the response as synchronous', () => {
  renderLogs({
    logs: [
      {
        ...log,
        prompt_tokens: 0,
        completion_tokens: 0,
        other: JSON.stringify({ is_task: true, task_sync: true }),
      },
    ],
  })
  expect(screen.getByText('Sync')).toBeVisible()
  expect(screen.queryByText('Async')).not.toBeInTheDocument()
})

it('shows mapped model names in full when inspecting a mobile model badge', async () => {
  const user = userEvent.setup()
  renderLogs({
    logs: [
      {
        ...log,
        other: JSON.stringify({
          is_model_mapped: true,
          upstream_model_name:
            'provider-production-mapped-model-with-a-long-name',
        }),
      },
    ],
  })
  await user.click(screen.getByRole('button', { name: `Model: ${longName}` }))
  const dialog = await screen.findByRole('dialog', { name: 'Model' })
  expect(within(dialog).getByText('Actual Model')).toBeVisible()
  expect(
    within(dialog).getByText(
      'provider-production-mapped-model-with-a-long-name'
    )
  ).toBeVisible()
})

it('shows loading placeholders without displaying stale log fields', () => {
  renderLogs({ loading: true })
  expect(screen.getByRole('status', { name: 'Loading' })).toHaveAttribute(
    'aria-busy',
    'true'
  )
  expect(
    screen.queryByRole('button', { name: /^Model:/ })
  ).not.toBeInTheDocument()
})

it('mobile log shows the restricted subscription multiplier rather than the API group discount', () => {
  renderLogs({
    logs: [
      {
        ...log,
        other: JSON.stringify({
          billing_source: 'subscription',
          billing_group_ratio: 1,
          billing_ratio_source: 'subscription_unit',
          group_ratio: 0.36,
          user_group_ratio: 0.36,
        }),
      },
    ],
  })
  expect(screen.getByLabelText('Billing multiplier: ×1')).toBeVisible()
  expect(screen.queryByText(/0\.36×/)).not.toBeInTheDocument()
})

it('mobile log shows the purchased plan multiplier instead of the unit deduction rate', () => {
  renderLogs({
    logs: [
      {
        ...log,
        other: JSON.stringify({
          billing_source: 'subscription',
          billing_group_ratio: 1,
          billing_ratio_source: 'subscription_unit',
          subscription_purchase_ratio: 0.18,
        }),
      },
    ],
  })
  expect(screen.getByLabelText('Plan multiplier: ×0.18')).toBeVisible()
  expect(
    screen.queryByText('Restricted subscription: 1×')
  ).not.toBeInTheDocument()
})

it('mobile log shows the recorded billing method alongside the cost', () => {
  renderLogs({
    logs: [{ ...log, other: JSON.stringify({ billing_source: 'wallet' }) }],
  })
  expect(screen.queryByText('Billing method')).not.toBeInTheDocument()
  expect(screen.getByText('Balance')).toBeVisible()
  expect(screen.queryByRole('img', { name: 'Wallet' })).not.toBeInTheDocument()
})

it('surfaces recorded stream failures and their cause without opening details', () => {
  renderLogs({
    logs: [
      {
        ...log,
        is_stream: true,
        other: JSON.stringify({
          stream_status: {
            status: 'error',
            end_reason: 'upstream_disconnect',
            end_error: 'Upstream closed before completion',
          },
        }),
      },
    ],
  })
  const note = screen.getByRole('note', { name: 'Stream Status' })
  expect(note).toHaveTextContent('Upstream closed before completion')
  expect(screen.getByText('Stream Status: Error')).toBeVisible()
})

it('keeps a recorded rejection above the context and billing information', () => {
  renderLogs({
    logs: [{ ...log, type: 5, content: 'Rate limit exceeded for this key' }],
  })
  expect(screen.getByRole('note', { name: 'Error' })).toHaveTextContent(
    'Rate limit exceeded for this key'
  )
})

it('copies the complete request id from the compact action row', async () => {
  const user = userEvent.setup()
  const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
  const requestId = 'request-id-for-investigating-an-upstream-disconnect'
  renderLogs({ logs: [{ ...log, request_id: requestId }] })
  await user.click(
    screen.getByRole('button', { name: `Request ID: ${requestId}` })
  )
  expect(copy).toHaveBeenCalledWith(requestId)
})

it('keeps unmarked legacy requests neutral rather than inventing an error or success', () => {
  renderLogs({ logs: [{ ...log, other: '' }] })
  expect(screen.queryByRole('note')).not.toBeInTheDocument()
  expect(screen.queryByText('Stream Status: Error')).not.toBeInTheDocument()
  expect(screen.queryByText('Success')).not.toBeInTheDocument()
})

it('labels a no-output upstream failure apart from other errors', () => {
  const errorLog = { ...log, type: 5, quota: 0, content: 'status_code=500' }
  renderLogs({
    logs: [
      { ...errorLog, id: 11 },
      {
        ...errorLog,
        id: 12,
        content: 'status_code=400, Invalid signature',
        other: JSON.stringify({ empty_failure: true }),
      },
    ],
  })
  expect(screen.getAllByText('Error')).toHaveLength(1)
  expect(screen.getAllByText('No-output failure')).toHaveLength(1)
})
