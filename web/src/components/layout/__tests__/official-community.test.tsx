import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { toast } from 'sonner'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import zh from '@/i18n/locales/zh.json'

import { OfficialCommunity } from '../components/official-community'

const originalAnimations = Object.getOwnPropertyDescriptor(
  Element.prototype,
  'getAnimations'
)

beforeEach(async () => {
  Object.defineProperty(Element.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
  await i18next.changeLanguage('en')
})

afterEach(async () => {
  if (originalAnimations) {
    Object.defineProperty(
      Element.prototype,
      'getAnimations',
      originalAnimations
    )
  } else {
    Reflect.deleteProperty(Element.prototype, 'getAnimations')
  }
  vi.restoreAllMocks()
  await i18next.changeLanguage('en')
})

it('opens a centered community dialog from the keyboard with the official QQ group QR code', async () => {
  const user = userEvent.setup()
  render(<OfficialCommunity />)
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

  screen.getByRole('button', { name: 'Official Community' }).focus()
  await user.keyboard('{Enter}')

  const dialog = await screen.findByRole('dialog', {
    name: 'Join the official community',
  })
  expect(dialog).toHaveAccessibleDescription(
    'Scan to join the QQ group or request a WeChat invitation.'
  )
  expect(dialog).toContainElement(document.activeElement as HTMLElement)
  expect(dialog).toHaveClass('left-1/2', '-translate-x-1/2', '-translate-y-1/2')
  expect(dialog).toHaveClass('max-w-[calc(100%-2rem)]', 'sm:max-w-[480px]')
  const qq = within(dialog).getByRole('region', { name: 'QQ Group' })
  const qr = within(qq).getByRole('img', { name: 'QQ group QR code' })
  expect(qr).toBeVisible()
  expect(qr.getAttribute('src')).toMatch(
    /^\/assets\/community\/qq-group-qr-[a-f0-9]{12}\.png$/
  )
  expect(within(qq).getByText('1077497090')).toBeVisible()
  expect(
    within(qq).getByText('Scan with QQ or search for the group number.')
  ).toBeVisible()
  expect(within(dialog).queryByText(/Telegram/i)).not.toBeInTheDocument()
  expect(within(dialog).queryByRole('link')).not.toBeInTheDocument()
})

it('closes on Escape and returns keyboard focus to the community trigger', async () => {
  const user = userEvent.setup()
  render(<OfficialCommunity />)
  const trigger = screen.getByRole('button', { name: 'Official Community' })
  await user.click(trigger)
  expect(await screen.findByRole('dialog')).toBeInTheDocument()

  await user.keyboard('{Escape}')

  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  await waitFor(() => expect(trigger).toHaveFocus())
})

it('copies the QQ group number with a success toast without leaving the dialog', async () => {
  const user = userEvent.setup()
  const writeText = vi.spyOn(navigator.clipboard, 'writeText')
  const success = vi.spyOn(toast, 'success')
  render(<OfficialCommunity />)
  await user.click(screen.getByRole('button', { name: 'Official Community' }))

  const dialog = await screen.findByRole('dialog')
  await user.click(
    within(dialog).getByRole('button', { name: 'Copy QQ group number' })
  )

  expect(writeText).toHaveBeenCalledWith('1077497090')
  expect(success).toHaveBeenCalledWith('Copied to clipboard')
  expect(dialog).toBeInTheDocument()
})

it('shows the WeChat ID and required verification note when the community dialog opens', async () => {
  const user = userEvent.setup()
  render(<OfficialCommunity />)
  await user.click(screen.getByRole('button', { name: 'Official Community' }))

  const dialog = await screen.findByRole('dialog')
  const wechat = within(dialog).getByRole('region', { name: 'WeChat Group' })
  expect(within(wechat).getByText('ls587657')).toBeVisible()
  expect(within(wechat).getByText(/200 members/)).toBeVisible()
  expect(within(wechat).getByText(/add our support account/i)).toBeVisible()
  expect(
    within(wechat).getByText(
      'When adding on WeChat, include aiproxy in your verification message.'
    )
  ).toBeVisible()
})

it('copies only the WeChat ID and keeps the QQ group copy action independent', async () => {
  const user = userEvent.setup()
  const writeText = vi.spyOn(navigator.clipboard, 'writeText')
  const success = vi.spyOn(toast, 'success')
  render(<OfficialCommunity />)
  await user.click(screen.getByRole('button', { name: 'Official Community' }))

  const dialog = await screen.findByRole('dialog')
  await user.click(
    within(dialog).getByRole('button', { name: 'Copy WeChat ID' })
  )

  expect(writeText).toHaveBeenCalledExactlyOnceWith('ls587657')
  expect(success).toHaveBeenCalledWith('Copied to clipboard')
  expect(
    within(dialog).getByRole('button', { name: 'Copy QQ group number' })
  ).toBeEnabled()
  expect(dialog).toBeInTheDocument()
})

it('updates the open dialog and its QQ group instructions when the language switches to Chinese', async () => {
  const user = userEvent.setup()
  i18next.addResourceBundle('zh', 'translation', zh.translation)
  render(<OfficialCommunity />)
  await user.click(screen.getByRole('button', { name: 'Official Community' }))
  await screen.findByRole('dialog')

  await act(async () => {
    await i18next.changeLanguage('zh')
  })

  const dialog = screen.getByRole('dialog', { name: '加入官方社群' })
  const wechat = within(dialog).getByRole('region', { name: '微信群' })
  expect(within(wechat).getByText(/已满 200 人/)).toBeVisible()
  expect(within(wechat).getByText(/由客服邀请你入群/)).toBeVisible()
  expect(within(dialog).getByText('添加微信时请备注：aiproxy')).toBeVisible()
  expect(
    within(dialog).getByRole('button', { name: '复制微信号' })
  ).toBeEnabled()
  const qq = within(dialog).getByRole('region', { name: 'QQ群' })
  expect(within(qq).getByRole('img', { name: 'QQ群二维码' })).toBeVisible()
  expect(within(qq).getByRole('button', { name: '复制群号' })).toBeEnabled()
})
