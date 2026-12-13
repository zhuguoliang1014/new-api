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
import { cleanup, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'

import { DesktopDownloads } from '..'

const status = vi.hoisted(() => ({ desktop_version: '0.1.3' }))
vi.mock('@/components/layout', () => ({
  PublicLayout: ({ children }: { children: ReactNode }) => children,
}))
vi.mock('@/hooks/use-status', () => ({
  useStatus: () => ({ status, loading: false }),
}))
afterEach(cleanup)
it('offers versioned official builds and checksums with the signing notice', () => {
  status.desktop_version = '0.1.3'
  render(<DesktopDownloads />)
  const root = 'https://aiproxycode.com/static/desktop/0.1.3/'
  for (const file of [
    'AiProxy-0.1.3-Windows-x64-Setup.exe',
    'AiProxy-0.1.3-Windows-x64-Portable.zip',
    'AiProxy-0.1.3-macOS-Universal.dmg',
    'SHA256SUMS.txt',
  ]) {
    expect(
      screen
        .getAllByRole('link')
        .some((link) => link.getAttribute('href') === root + file)
    ).toBe(true)
  }
  expect(screen.getByRole('alert')).toHaveTextContent('unsigned')
  expect(screen.getByText(/DeepSeek Harness/)).toBeVisible()
})
it.each(['', '../../invalid', '1.2.3/path', 'https://example.invalid'])(
  'hides invalid release paths %s',
  (value) => {
    status.desktop_version = value
    render(<DesktopDownloads />)
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
    expect(screen.getByRole('status')).toBeVisible()
  }
)

it.each(['0.1.5', '0.1.6', '0.2.0', '1.0.0'])(
  'offers separate Mac architectures for %s',
  (version) => {
    status.desktop_version = version
    render(<DesktopDownloads />)
    for (const architecture of ['AppleSilicon', 'Intel']) {
      const file = `AiProxy-${version}-macOS-${architecture}.dmg`
      expect(
        screen
          .getAllByRole('link')
          .some(
            (link) =>
              link.getAttribute('href') ===
              `https://aiproxycode.com/static/desktop/${version}/${file}`
          )
      ).toBe(true)
    }
    expect(
      screen
        .getAllByRole('link')
        .some((link) => link.getAttribute('href')?.includes('Universal'))
    ).toBe(false)
  }
)
