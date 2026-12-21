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
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'

import { ThemeProvider } from '@/context/theme-provider'

import { DesktopDownloads } from '..'

const state = vi.hoisted(() => ({
  status: { desktop_version: '0.1.8' },
  loading: false,
}))
vi.mock('@/components/layout', () => ({
  PublicLayout: ({ children }: { children: ReactNode }) => children,
}))
vi.mock('@/hooks/use-status', () => ({ useStatus: () => state }))

afterEach(() => {
  state.status.desktop_version = '0.1.8'
  state.loading = false
  vi.restoreAllMocks()
})

it('keeps the Universal Mac download and omits new Skills instructions on older versions', () => {
  state.status.desktop_version = '0.1.3'
  render(<DesktopDownloads />)
  const downloads = screen.getByRole('region', { name: 'All downloads' })
  expect(
    within(downloads).getByRole('link', { name: /Universal/ })
  ).toHaveAttribute(
    'href',
    'https://aiproxycode.com/static/desktop/0.1.3/AiProxy-0.1.3-macOS-Universal.dmg'
  )
  expect(
    screen.queryByRole('tab', { name: 'Skills library' })
  ).not.toBeInTheDocument()
  expect(screen.queryByText(/\$aiproxy-image/)).not.toBeInTheDocument()
})

it.each([
  '',
  '../../invalid',
  '1.2.3/path',
  'https://example.invalid',
  '1.2.1234567890',
])(
  'shows an unavailable notice instead of links for an invalid release: %s',
  (value) => {
    state.status.desktop_version = value
    render(<DesktopDownloads />)
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent(
      'Downloads are temporarily unavailable.'
    )
  }
)

it('does not announce an outage or show download links while waiting for the first status', () => {
  state.status.desktop_version = ''
  state.loading = true
  render(<DesktopDownloads />)
  expect(screen.getByRole('status')).toHaveTextContent('Loading...')
  expect(screen.queryByRole('link')).not.toBeInTheDocument()
})

it.each(['0.1.5', '0.1.8', '0.2.0', '1.0.0'])(
  'offers all four versioned packages with exact download filenames and a checksum list for %s',
  (version) => {
    state.status.desktop_version = version
    render(<DesktopDownloads />)
    const downloads = within(
      screen.getByRole('region', { name: 'All downloads' })
    )
    const root = `https://aiproxycode.com/static/desktop/${version}/`
    const links = downloads.getAllByRole('link')
    for (const suffix of [
      'Windows-x64-Setup.exe',
      'Windows-x64-Portable.zip',
      'macOS-AppleSilicon.dmg',
      'macOS-Intel.dmg',
    ]) {
      const file = `AiProxy-${version}-${suffix}`
      const link = links.find((item) => item.getAttribute('download') === file)
      expect(link).toHaveAttribute('href', root + file)
    }
    expect(links.filter((link) => link.hasAttribute('download'))).toHaveLength(
      4
    )
    expect(
      downloads.getByRole('link', { name: 'SHA-256 checksums' })
    ).toHaveAttribute('href', `${root}SHA256SUMS.txt`)
  }
)

it('keeps signing and upgrade instructions visible alongside the available clients', () => {
  render(<DesktopDownloads />)
  const notice = screen.getByRole('alert')
  expect(notice).toHaveTextContent('unsigned')
  expect(notice).toHaveTextContent('not notarized')
  expect(notice).toHaveTextContent('system tray')
  expect(screen.getByText(/DeepSeek Harness/)).toBeVisible()
  expect(screen.getByText(/About This Mac/)).toBeVisible()
  expect(screen.getByText(/extract the entire ZIP/)).toBeVisible()
})

it('offers the installer, not the portable archive, as the Windows x64 shortcut', () => {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64)'
  )
  render(<DesktopDownloads />)
  const shortcut = screen.getByRole('link', {
    name: 'Download for Windows x64',
  })
  expect(shortcut).toHaveAttribute(
    'download',
    'AiProxy-0.1.8-Windows-x64-Setup.exe'
  )
  expect(shortcut).toHaveAttribute(
    'href',
    'https://aiproxycode.com/static/desktop/0.1.8/AiProxy-0.1.8-Windows-x64-Setup.exe'
  )
})

it.each([
  [
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)',
    'Choose a Mac build',
    '#macos',
  ],
  [
    'Mozilla/5.0 (iPhone; CPU iPhone OS 17_1 like Mac OS X)',
    'Choose a download',
    '#downloads',
  ],
  [
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15) Mobile/15E148',
    'Choose a download',
    '#downloads',
  ],
  [
    'Mozilla/5.0 (Windows NT 10.0; Win64; ARM64)',
    'Choose a download',
    '#downloads',
  ],
  ['Mozilla/5.0 (X11; Linux x86_64)', 'Choose a download', '#downloads'],
])(
  'lets the user choose rather than guessing a processor for %s',
  (ua, label, target) => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(ua)
    render(<DesktopDownloads />)
    const shortcut = screen.getByRole('link', { name: label })
    expect(shortcut).toHaveAttribute('href', target)
    expect(shortcut).not.toHaveAttribute('download')
    expect(document.querySelector(target)).toHaveClass('scroll-mt-24')
  }
)

it('stacks the two platform groups on small screens and places them side by side on desktop', () => {
  render(<DesktopDownloads />)
  const groups = screen.getByRole('list', { name: 'All platforms' })
  expect(groups).toHaveClass('grid', 'grid-cols-1', 'md:grid-cols-2')
  expect(within(groups).getAllByRole('listitem')).toHaveLength(2)
})

it('changes from the model preview to the Skills library with the keyboard', async () => {
  const user = userEvent.setup()
  render(<DesktopDownloads />)
  const models = screen.getByRole('tab', {
    name: 'Model setup',
    selected: true,
  })
  const skills = screen.getByRole('tab', {
    name: 'Skills library',
    selected: false,
  })
  expect(screen.getByRole('tabpanel', { name: 'Model setup' })).toBeVisible()
  models.focus()
  await user.keyboard('{ArrowRight}{Enter}')
  expect(skills).toHaveFocus()
  expect(skills).toHaveAttribute('aria-selected', 'true')
  expect(
    within(screen.getByRole('tabpanel', { name: 'Skills library' })).getByRole(
      'img'
    )
  ).toHaveAccessibleName(/AiProxy Image/)
})

it('copies the complete Codex example with its skill prefix, without running it', async () => {
  const user = userEvent.setup()
  render(<DesktopDownloads />)
  const example = screen.getByText(/\$aiproxy-image/)
  await user.click(screen.getByRole('button', { name: 'Copy prompt' }))
  expect(await navigator.clipboard.readText()).toBe(example.textContent)
  expect(screen.getByRole('button', { name: 'Copied' })).toBeVisible()
})

it.each(['light', 'dark'] as const)(
  'serves both %s previews from the public assets route, not the external static directory',
  async (mode) => {
    const user = userEvent.setup()
    render(
      <ThemeProvider defaultTheme={mode}>
        <DesktopDownloads />
      </ThemeProvider>
    )
    const models = within(screen.getByRole('tabpanel', { name: 'Model setup' }))
    expect(models.getByRole('img').getAttribute('src')).toMatch(
      new RegExp(`^/assets/desktop/models-${mode}-[a-f0-9]{12}\\.webp$`)
    )
    await user.click(screen.getByRole('tab', { name: 'Skills library' }))
    const skills = within(
      screen.getByRole('tabpanel', { name: 'Skills library' })
    )
    expect(skills.getByRole('img').getAttribute('src')).toMatch(
      new RegExp(`^/assets/desktop/skills-${mode}-[a-f0-9]{12}\\.webp$`)
    )
  }
)
