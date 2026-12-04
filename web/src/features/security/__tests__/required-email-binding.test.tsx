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
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { AuthenticatedLayout } from '@/components/layout/components/authenticated-layout'
import { bindEmail } from '@/features/profile/api'
import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

import RequiredEmailBinding from '../components/required-email-binding'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useNavigate: () => vi.fn(),
}))

let client: QueryClient
const originalAdapter = api.defaults.adapter
beforeEach(() => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(STATUS_QUERY_KEY, {})
  useAuthStore
    .getState()
    .auth.setUser({ id: 1, username: 'oauth-user', role: 1, email: '' })
})
afterEach(() => {
  cleanup()
  client.clear()
  vi.restoreAllMocks()
  api.defaults.adapter = originalAdapter
  useAuthStore.getState().auth.reset()
})

it('applies the rotated browser credentials after required enrollment and keeps ordinary email changes compatible', async () => {
  const now = Math.floor(Date.now() / 1000)
  const session = {
    sid: 'required-email-session',
    current: true,
    login_method: 'oauth',
    ip: '127.0.0.1',
    user_agent: 'test',
    created_at: now,
    last_active_at: now,
    expires_at: now + 86400,
  }
  useAuthStore.getState().auth.setBundle({
    access_token: 'initial-access-token',
    token_type: 'Bearer',
    access_expires_at: now + 600,
    user: { id: 1, username: 'oauth-user', role: 1, email: '' },
    session,
  })
  api.defaults.adapter = async (config) => {
    let data: unknown = {}
    if (config.url === '/api/oauth/email/required/start') {
      data = {
        flow_token: 'flow',
        email: 'user@example.com',
        old_email_required: false,
        expires_at: now + 600,
        resend_at: now + 60,
      }
    } else if (config.acceptAuthRotation) {
      data = {
        access_token: 'enrolled-access-token',
        token_type: 'Bearer',
        access_expires_at: now + 900,
        session,
      }
    }
    return {
      status: 200,
      statusText: 'OK',
      config,
      headers: {},
      data: { success: true, data },
    }
  }
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={client}>
      <RequiredEmailBinding />
    </QueryClientProvider>
  )
  await user.type(
    screen.getByRole('textbox', { name: 'Email Address' }),
    'user@example.com'
  )
  await user.click(screen.getByRole('button', { name: 'Send code' }))
  await user.type(
    await screen.findByRole('textbox', { name: 'New email verification code' }),
    '123456'
  )
  await user.click(screen.getByRole('button', { name: 'Confirm email' }))
  await waitFor(() =>
    expect(useAuthStore.getState().auth.user?.email).toBe('user@example.com')
  )
  expect(useAuthStore.getState().auth.accessToken).toBe('enrolled-access-token')
  await expect(
    bindEmail('ordinary-flow', '123456', '', new AbortController().signal)
  ).resolves.toEqual({})
})

it('blocks dashboard content and keeps the binding dialog open after Escape and backdrop clicks', async () => {
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={client}>
      <AuthenticatedLayout>
        <p>Protected dashboard content</p>
      </AuthenticatedLayout>
    </QueryClientProvider>
  )
  expect(
    await screen.findByRole('dialog', { name: 'Bind Email' })
  ).toBeVisible()
  expect(
    screen.queryByText('Protected dashboard content')
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Cancel' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('button', { name: 'Close' })
  ).not.toBeInTheDocument()
  await user.keyboard('{Escape}')
  await user.click(document.body)
  expect(screen.getByRole('dialog', { name: 'Bind Email' })).toBeVisible()
  expect(screen.getByRole('textbox', { name: 'Email Address' })).toBeEnabled()
  await user.click(screen.getByRole('button', { name: 'Sign out' }))
  expect(
    await screen.findByRole('alertdialog', { name: 'Sign out' })
  ).toBeVisible()
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(
    await screen.findByRole('dialog', { name: 'Bind Email' })
  ).toBeVisible()
})

it('enrolls a pure OAuth account and unlocks it only after the server confirms the email code', async () => {
  let rejectCode = true
  const post = vi.spyOn(api, 'post').mockImplementation(async (url) => {
    if (url === '/api/oauth/email/required/start') {
      return {
        data: {
          success: true,
          data: {
            flow_token: 'required-email-flow',
            email: 'user@example.com',
            old_email_required: false,
            expires_at: Math.floor(Date.now() / 1000) + 600,
            resend_at: Math.floor(Date.now() / 1000) + 60,
          },
        },
      }
    }
    if (url === '/api/oauth/email/bind' && rejectCode) {
      return {
        data: {
          success: false,
          code: 'EMAIL_BINDING_CODE_INVALID',
          message: 'Email verification code is incorrect.',
        },
      }
    }
    return { data: { success: true, data: {} } }
  })
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={client}>
      <RequiredEmailBinding />
    </QueryClientProvider>
  )
  await user.type(
    screen.getByRole('textbox', { name: 'Email Address' }),
    'user@example.com'
  )
  await user.click(screen.getByRole('button', { name: 'Send code' }))
  expect(
    await screen.findByRole('textbox', { name: 'New email verification code' })
  ).toBeEnabled()
  expect(useAuthStore.getState().auth.user?.email).toBe('')
  expect(screen.getByRole('button', { name: 'Resend in 60s' })).toBeDisabled()
  expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()
  await user.type(
    screen.getByRole('textbox', { name: 'New email verification code' }),
    '123456'
  )
  await user.click(screen.getByRole('button', { name: 'Confirm email' }))
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Confirm email' })).toBeEnabled()
  )
  expect(useAuthStore.getState().auth.user?.email).toBe('')
  rejectCode = false
  await user.click(screen.getByRole('button', { name: 'Confirm email' }))
  await waitFor(() =>
    expect(useAuthStore.getState().auth.user?.email).toBe('user@example.com')
  )
  expect(post).toHaveBeenCalledWith(
    '/api/oauth/email/bind',
    {
      flow_token: 'required-email-flow',
      new_code: '123456',
      old_code: '',
    },
    expect.objectContaining({ singleUseAuthorization: true })
  )
})

it('keeps the account locked when sending fails and lets the user correct the address', async () => {
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: false,
      code: 'EMAIL_BINDING_DELIVERY_FAILED',
      message:
        'Verification email could not be sent. Start email verification again.',
    },
  })
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={client}>
      <RequiredEmailBinding />
    </QueryClientProvider>
  )
  await user.type(
    screen.getByRole('textbox', { name: 'Email Address' }),
    'wrong@example.com'
  )
  await user.click(screen.getByRole('button', { name: 'Send code' }))
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Send code' })).toBeEnabled()
  )
  expect(useAuthStore.getState().auth.user?.email).toBe('')
  await user.clear(screen.getByRole('textbox', { name: 'Email Address' }))
  await user.type(
    screen.getByRole('textbox', { name: 'Email Address' }),
    'correct@example.com'
  )
  await user.click(screen.getByRole('button', { name: 'Send code' }))
  await waitFor(() =>
    expect(post).toHaveBeenLastCalledWith(
      '/api/oauth/email/required/start',
      { email: 'correct@example.com' },
      expect.objectContaining({ singleUseAuthorization: true })
    )
  )
})
