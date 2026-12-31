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
import {
  createRootRoute,
  createRoute,
  createRouter,
  createMemoryHistory,
  Outlet,
  RouterProvider,
} from '@tanstack/react-router'
import { act, render, screen } from '@testing-library/react'
import { it, expect, vi, afterEach } from 'vitest'

import { GeneralError } from '@/features/errors/general-error'
import { clearAuthentication, resolveAuthentication } from '@/lib/auth-session'
import { Route as protectedRoute } from '@/routes/_authenticated/route'
import { useAuthStore } from '@/stores/auth-store'

vi.mock('@/components/layout', () => ({ AuthenticatedLayout: () => null }))

afterEach(() => {
  vi.useRealTimers()
  clearAuthentication(false, 'idle')
})

it.each([200, 401])(
  'holds the original URL on refresh 429, then rechecks the session before navigation (HTTP %i)',
  async (result) => {
    vi.useFakeTimers()
    let requests = 0
    vi.spyOn(XMLHttpRequest.prototype, 'getAllResponseHeaders').mockReturnValue(
      'Retry-After: 3\r\n'
    )
    vi.spyOn(XMLHttpRequest.prototype, 'send').mockImplementation(function (
      this: XMLHttpRequest
    ) {
      const status = ++requests === 1 ? 429 : result
      const data = {
        access_token: 'test',
        token_type: 'Bearer',
        access_expires_at: Date.now() / 1000 + 600,
        user: { id: 42, username: 'test', role: 1, email: 'test@example.com' },
        session: {
          sid: 'test',
          current: true,
          login_method: 'password',
          ip: '',
          user_agent: 'test',
          created_at: 1,
          last_active_at: 1,
          expires_at: Date.now() / 1000 + 3600,
        },
      }
      Object.defineProperties(this, {
        status: { value: status, configurable: true },
        responseText: {
          value: JSON.stringify({
            success: status === 200,
            data: status === 200 ? data : undefined,
          }),
          configurable: true,
        },
        readyState: { value: 4, configurable: true },
      })
      this.onloadend?.(new ProgressEvent('loadend'))
    })
    const root = createRootRoute({
      component: Outlet,
      errorComponent: GeneralError,
      beforeLoad: async () => {
        await resolveAuthentication()
      },
    })
    const page = createRoute({
      getParentRoute: () => root,
      path: '/lottery',
      // Only the location is read by this guard. This router has a smaller route tree.
      beforeLoad: protectedRoute.options.beforeLoad as (args: {
        location: { pathname: string; href: string }
      }) => Promise<void>,
      component: () => <div>Private pool</div>,
    })
    const login = createRoute({
      getParentRoute: () => root,
      path: '/sign-in',
      component: () => <div>Sign in</div>,
    })
    const router = createRouter({
      routeTree: root.addChildren([page, login]),
      history: createMemoryHistory({ initialEntries: ['/lottery'] }),
    })
    render(<RouterProvider router={router} />)
    await act(() => vi.advanceTimersByTimeAsync(20))
    expect(requests).toBe(1)
    expect(router.state.location.pathname).toBe('/lottery')
    expect(useAuthStore.getState().auth.user).toBeNull()
    expect(screen.queryByText('Private pool')).toBeNull()
    expect(screen.getByText(/Your session will be checked again/)).toBeVisible()
    await act(() => vi.advanceTimersByTimeAsync(2900))
    expect(requests).toBe(1)
    await act(() => vi.advanceTimersByTimeAsync(200))
    expect(requests).toBe(2)
    expect(
      screen.getByText(result === 200 ? 'Private pool' : 'Sign in')
    ).toBeVisible()
    expect(router.state.location.pathname).toBe(
      result === 200 ? '/lottery' : '/sign-in'
    )
  }
)
