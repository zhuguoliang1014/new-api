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
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { ThemeProvider } from '@/context/theme-provider'
import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'

import { SignUp } from '..'
import { saveAffiliateCode } from '../../lib/storage'
import type { SystemStatus } from '../../types'

function renderSignUp(status: SystemStatus = {}) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient.setQueryData(STATUS_QUERY_KEY, status)
  const root = createRootRoute({ component: Outlet })
  const auth = createRoute({ getParentRoute: () => root, id: '(auth)' })
  const signUp = createRoute({
    getParentRoute: () => auth,
    path: '/sign-up',
    component: SignUp,
  })
  const signIn = createRoute({
    getParentRoute: () => auth,
    path: '/sign-in',
    component: () => <h1>Sign in</h1>,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([signUp, signIn])]),
    history: createMemoryHistory({ initialEntries: ['/sign-up'] }),
  })
  render(
    <QueryClientProvider client={queryClient}>
      <ThemeProvider defaultTheme='light' storageKey='sign-up-test-theme'>
        <RouterProvider router={router} />
      </ThemeProvider>
    </QueryClientProvider>
  )
}

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})

afterEach(() => {
  document.documentElement.classList.remove('light', 'dark')
  localStorage.removeItem('aff')
  localStorage.removeItem('sign-up-test-theme')
})

test('submits the registration with the stored invitation after consent and opens sign-in', async () => {
  saveAffiliateCode('invitation')
  const post = vi
    .spyOn(api, 'post')
    .mockResolvedValue({ data: { success: true } })
  renderSignUp({ user_agreement_enabled: true })
  const user = userEvent.setup()
  const username = await screen.findByLabelText('Username')
  const password = screen.getByLabelText('Password', { exact: true })
  const confirmation = screen.getByLabelText('Confirm password', {
    exact: true,
  })
  const credentialForm = username.closest('form')

  expect(credentialForm).toHaveAttribute('id', 'sign-up-form')
  expect(credentialForm).toHaveAttribute('method', 'post')
  expect(credentialForm).toHaveAttribute('autocomplete', 'on')
  expect(username).toHaveAttribute('autocomplete', 'username')
  expect(password).toHaveAttribute('id', 'sign-up-password')
  expect(confirmation).toHaveAttribute('id', 'sign-up-confirm-password')
  for (const input of [password, confirmation]) {
    expect(credentialForm).toContainElement(input)
    expect(input).toHaveAttribute('type', 'password')
    expect(input).toHaveAttribute('autocomplete', 'new-password')
  }

  await user.type(username, 'preview-user')
  await user.type(password, 'FixturePassword!')
  await user.type(confirmation, 'FixturePassword!')
  const submit = screen.getByRole('button', { name: 'Create account' })
  expect(submit).toBeDisabled()

  await user.click(screen.getByRole('checkbox'))
  await user.click(submit)

  expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeVisible()
  expect(credentialForm).not.toBeInTheDocument()
  expect(post).toHaveBeenCalledExactlyOnceWith(
    '/api/user/register',
    expect.objectContaining({
      username: 'preview-user',
      password: 'FixturePassword!',
      aff_code: 'invitation',
    }),
    { params: { turnstile: '' } }
  )
})

test('shows both agreement links and requires consent before creating an account', async () => {
  const post = vi.spyOn(api, 'post')
  renderSignUp()
  const user = userEvent.setup()
  const username = await screen.findByLabelText('Username')
  const password = screen.getByLabelText('Password', { exact: true })
  const confirmation = screen.getByLabelText('Confirm password', {
    exact: true,
  })

  expect(screen.getByRole('link', { name: 'User Agreement' })).toHaveAttribute(
    'href',
    '/user-agreement'
  )
  expect(screen.getByRole('link', { name: 'Privacy Policy' })).toHaveAttribute(
    'href',
    '/privacy-policy'
  )
  expect(screen.getByRole('checkbox')).not.toBeChecked()
  expect(screen.getByRole('button', { name: 'Create account' })).toBeDisabled()

  await user.type(username, 'preview-user')
  await user.type(password, 'FixturePassword!')
  await user.type(confirmation, 'FixturePassword!')
  await user.click(screen.getByRole('button', { name: 'Create account' }))

  expect(post).not.toHaveBeenCalled()
})

test('shows password guidance only when a submission fails validation', async () => {
  const post = vi.spyOn(api, 'post')
  renderSignUp()
  const user = userEvent.setup()
  const username = await screen.findByLabelText('Username')
  const password = screen.getByLabelText('Password', { exact: true })
  const confirmation = screen.getByLabelText('Confirm password', {
    exact: true,
  })

  expect(screen.queryByRole('meter')).not.toBeInTheDocument()
  expect(screen.queryByText('For a stronger password')).not.toBeInTheDocument()
  expect(
    screen.queryByText('Password must contain between 8 and 128 characters.')
  ).not.toBeInTheDocument()

  await user.type(username, 'preview-user')
  await user.type(password, 'short')
  await user.type(confirmation, 'different')
  await user.click(screen.getByRole('checkbox'))
  await user.click(screen.getByRole('button', { name: 'Create account' }))

  expect(password).toHaveAccessibleDescription(
    'Password must contain between 8 and 128 characters.'
  )
  expect(confirmation).toHaveAccessibleDescription("Passwords don't match.")
  expect(post).not.toHaveBeenCalled()
})

test('sends a verification email and exposes the resend countdown when email verification is configured', async () => {
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true } })
  renderSignUp({ email_verification: true })
  const user = userEvent.setup()
  const email = await screen.findByLabelText(
    'Email (required for verification)'
  )
  const send = screen.getByRole('button', { name: 'Send code' })
  expect(send).toBeDisabled()
  expect(
    screen.getByRole('textbox', { name: 'Verification code' })
  ).toHaveAttribute('autocomplete', 'one-time-code')

  await user.type(email, 'preview@example.com')
  await user.click(send)

  expect(await screen.findByRole('button', { name: /^Resend/ })).toBeDisabled()
  expect(get).toHaveBeenCalledWith('/api/verification', {
    params: { email: 'preview@example.com', turnstile: '' },
  })
})

test('hides third-party entry points when third-party registration is disabled', async () => {
  renderSignUp({ oauth_register_enabled: false, github_oauth: true })

  expect(
    await screen.findByRole('heading', { name: 'Create an account' })
  ).toBeVisible()
  expect(screen.queryByRole('button', { name: 'GitHub' })).toBeNull()
  expect(screen.getByRole('link', { name: 'Sign in' })).toHaveAttribute(
    'href',
    '/sign-in'
  )
})
