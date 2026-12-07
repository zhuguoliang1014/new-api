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
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'

import { ThemeProvider } from '@/context/theme-provider'
import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

import { SignIn } from '..'
import type { SystemStatus } from '../../types'

function renderSignIn(status: SystemStatus = {}) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  queryClient.setQueryData(STATUS_QUERY_KEY, status)
  const root = createRootRoute({ component: Outlet })
  const auth = createRoute({ getParentRoute: () => root, id: '(auth)' })
  const signIn = createRoute({
    getParentRoute: () => auth,
    path: '/sign-in',
    component: SignIn,
  })
  const otp = createRoute({
    getParentRoute: () => auth,
    path: '/otp',
    component: () => <h1>Verify sign-in</h1>,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([signIn, otp])]),
    history: createMemoryHistory({ initialEntries: ['/sign-in'] }),
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <ThemeProvider defaultTheme='light' storageKey='sign-in-test-theme'>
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
  localStorage.removeItem('sign-in-test-theme')
  useAuthStore.getState().auth.reset('idle')
})

test('updates the accessible theme state when toggled with the keyboard', async () => {
  renderSignIn()
  const user = userEvent.setup()
  const theme = await screen.findByRole('button', { name: 'Toggle theme' })
  expect(theme).toHaveAttribute('aria-pressed', 'false')

  theme.focus()
  await user.keyboard('{Enter}')

  expect(theme).toHaveAttribute('aria-pressed', 'true')
  expect(document.documentElement).toHaveClass('dark')
})

test('shows only the theme control in the header', async () => {
  renderSignIn()
  const header = within(await screen.findByRole('banner'))

  expect(header.getAllByRole('button')).toEqual([
    header.getByRole('button', { name: 'Toggle theme' }),
  ])
})

test('can reveal and hide the password without losing the field value', async () => {
  renderSignIn()
  const user = userEvent.setup()
  const password = await screen.findByLabelText('Password', { exact: true })
  await user.type(password, 'fixture-password')

  await user.click(screen.getByRole('button', { name: 'Show password' }))
  expect(password).toHaveAttribute('type', 'text')
  await user.click(screen.getByRole('button', { name: 'Hide password' }))
  expect(password).toHaveAttribute('type', 'password')
  expect(password).toHaveValue('fixture-password')
})

test('keeps configured providers clickable and requires consent before starting authorization', async () => {
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: 'fixture-oauth-state' },
  })
  const open = vi.spyOn(window, 'open').mockReturnValue(null)
  renderSignIn({
    password_login_enabled: false,
    register_enabled: false,
    github_oauth: true,
    github_client_id: 'fixture-client',
    user_agreement_enabled: true,
  })
  const user = userEvent.setup()
  const github = await screen.findByRole('button', { name: 'GitHub' })
  expect(github).toBeEnabled()
  expect(
    screen.queryByRole('textbox', { name: 'Username or Email' })
  ).toBeNull()
  expect(screen.queryByRole('link', { name: 'Sign up' })).toBeNull()
  expect(screen.queryByText('Or', { exact: true })).toBeNull()

  const consent = screen.getByRole('checkbox')
  await user.click(github)

  expect(consent).toHaveFocus()
  expect(post).not.toHaveBeenCalled()
  expect(open).not.toHaveBeenCalled()

  await user.click(consent)
  await user.click(github)

  await waitFor(() =>
    expect(open).toHaveBeenCalledWith(
      expect.stringContaining('state=fixture-oauth-state'),
      '_self'
    )
  )
})

test('shows both agreement links and requires consent before signing in', async () => {
  const post = vi.spyOn(api, 'post')
  renderSignIn()
  const user = userEvent.setup()
  const username = await screen.findByLabelText('Username or Email')
  const password = screen.getByLabelText('Password', { exact: true })

  expect(screen.getByRole('link', { name: 'User Agreement' })).toHaveAttribute(
    'href',
    '/user-agreement'
  )
  expect(screen.getByRole('link', { name: 'Privacy Policy' })).toHaveAttribute(
    'href',
    '/privacy-policy'
  )
  expect(screen.getByRole('checkbox')).not.toBeChecked()

  await user.type(username, 'test-user')
  await user.type(password, 'fixture-password')
  const submit = screen.getByRole('button', { name: 'Sign in' })
  expect(submit).toBeEnabled()
  await user.click(submit)

  expect(screen.getByRole('checkbox')).toHaveFocus()
  expect(post).not.toHaveBeenCalled()
})

test('shakes the missing fields and consent on submit and focuses the first invalid field', async () => {
  const post = vi.spyOn(api, 'post')
  const matchMedia = window.matchMedia
  vi.spyOn(window, 'matchMedia').mockImplementation((query) => {
    const media = matchMedia(query)
    return query === '(prefers-reduced-motion: reduce)'
      ? { ...media, matches: false }
      : media
  })
  renderSignIn()
  const user = userEvent.setup()
  const username = await screen.findByLabelText('Username or Email')
  const password = screen.getByLabelText('Password', { exact: true })
  const consent = screen.getByRole('checkbox')
  const targets = [
    username.closest('[data-slot="form-item"]'),
    password.closest('[data-slot="form-item"]'),
    consent.parentElement,
  ]
  const animations = targets.map((target) => {
    const animate = vi.fn()
    Object.defineProperties(target, {
      animate: { value: animate },
      getAnimations: { value: () => [] },
    })
    return animate
  })

  const submit = screen.getByRole('button', { name: 'Sign in' })
  expect(submit).toBeEnabled()
  await user.click(submit)

  expect(username).toHaveAttribute('aria-invalid', 'true')
  expect(username).toHaveFocus()
  expect(password).toHaveAttribute('aria-invalid', 'true')
  for (const animate of animations) expect(animate).toHaveBeenCalledTimes(1)

  await user.type(username, 'test-user')
  await user.click(consent)
  await user.click(username)
  await user.keyboard('{Enter}')

  const [animateUsername, animatePassword, animateConsent] = animations
  expect(animateUsername).toHaveBeenCalledTimes(1)
  expect(animatePassword).toHaveBeenCalledTimes(2)
  expect(animateConsent).toHaveBeenCalledTimes(1)
  expect(post).not.toHaveBeenCalled()
})

test('submits credentials after consent and routes a second-factor challenge to verification', async () => {
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        require_verification: true,
        flow_token: 'sign-in-challenge',
        expires_at: Math.floor(Date.now() / 1000) + 300,
        methods: [{ method: '2fa', available: true }],
      },
    },
  })
  renderSignIn({ user_agreement_enabled: true })
  const user = userEvent.setup()
  const username = await screen.findByLabelText('Username or Email')
  const password = screen.getByLabelText('Password', { exact: true })
  const credentialForm = username.closest('form')

  expect(credentialForm).toHaveAttribute('id', 'sign-in-form')
  expect(credentialForm).toHaveAttribute('method', 'post')
  expect(credentialForm).toHaveAttribute('autocomplete', 'on')
  expect(credentialForm).toContainElement(password)
  expect(username).toHaveAttribute('autocomplete', 'username')
  expect(password).toHaveAttribute('type', 'password')
  expect(password).toHaveAttribute('autocomplete', 'current-password')

  await user.type(username, 'test-user')
  await user.type(password, 'fixture-password')
  const submit = screen.getByRole('button', { name: 'Sign in' })

  await user.click(submit)
  expect(post).not.toHaveBeenCalled()
  await user.click(screen.getByRole('checkbox'))
  await user.click(submit)

  expect(
    await screen.findByRole('heading', { name: 'Verify sign-in' })
  ).toBeVisible()
  expect(post).toHaveBeenCalledExactlyOnceWith(
    '/api/user/login?turnstile=',
    { username: 'test-user', password: 'fixture-password' },
    { skipAuthRefresh: true }
  )
  expect(useAuthStore.getState().auth.user).toBeNull()
})
