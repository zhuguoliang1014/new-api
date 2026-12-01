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
import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { expect, it, vi } from 'vitest'

import { AnnouncementEditor } from '../../announcement-editor'

it('wraps the selected text in bold and retains form attributes', async () => {
  const onChange = vi.fn()
  render(
    <AnnouncementEditor
      value='Hello world'
      onChange={onChange}
      id='content'
      name='content'
      aria-label='Content'
      aria-describedby='hint'
    />
  )
  const textbox = screen.getByRole('textbox', {
    name: 'Content',
  }) as HTMLTextAreaElement
  textbox.setSelectionRange(6, 11)
  await userEvent.click(screen.getByRole('button', { name: /^Bold$/ }))
  expect(onChange).toHaveBeenCalledWith('Hello **world**')
  expect(textbox).toHaveAttribute('name', 'content')
  expect(textbox).toHaveAttribute('aria-describedby', 'hint')
})

it('previews headings, images and links while removing executable HTML', async () => {
  render(
    <AnnouncementEditor
      value={
        '## Update\n\n![Banner](https://example.com/banner.png)\n\n[Details](https://example.com/docs)\n<script>alert(1)</script><img src="x" onerror="alert(1)" />'
      }
      onChange={() => undefined}
    />
  )
  await userEvent.click(screen.getByRole('tab', { name: 'Preview' }))
  expect(await screen.findByRole('heading', { name: 'Update' })).toBeVisible()
  expect(screen.getByRole('img', { name: 'Banner' })).toHaveAttribute(
    'src',
    'https://example.com/banner.png'
  )
  expect(screen.getByRole('link', { name: 'Details' })).toHaveAttribute(
    'rel',
    'noopener noreferrer'
  )
  expect(
    screen
      .getByRole('region', { name: 'Preview' })
      .querySelector('script, [onerror]')
  ).toBeNull()
})

it('switching between preview and editing preserves the draft', async () => {
  function Editor() {
    const [value, setValue] = useState('Draft')
    return (
      <AnnouncementEditor
        value={value}
        onChange={setValue}
        aria-label='Content'
      />
    )
  }
  render(<Editor />)
  fireEvent.change(screen.getByRole('textbox'), {
    target: { value: 'Updated draft' },
  })
  await userEvent.click(screen.getByRole('tab', { name: 'Preview' }))
  expect(await screen.findByText('Updated draft')).toBeVisible()
  await userEvent.click(screen.getByRole('tab', { name: 'Write' }))
  expect(screen.getByRole('textbox')).toHaveValue('Updated draft')
})

it('disabling the editor prevents toolbar mutations', () => {
  render(<AnnouncementEditor value='' onChange={() => undefined} disabled />)
  expect(screen.getByRole('textbox')).toBeDisabled()
  for (const button of screen.getAllByRole('button')) {
    expect(button).toBeDisabled()
  }
})
