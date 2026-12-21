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
import { ArrowDown, ArrowUpRight, Download, ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { FaApple, FaWindows } from 'react-icons/fa6'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { buttonVariants } from '@/components/ui/button'
import {
  Item,
  ItemContent,
  ItemGroup,
  ItemMedia,
  ItemTitle,
} from '@/components/ui/item'

import type { DesktopRelease } from './release'

export function DownloadShortcuts(props: { release: DesktopRelease }) {
  const { t } = useTranslation()
  const ua = navigator.userAgent
  // Mac browsers commonly report Intel on both chip families. Never guess the DMG.
  const windows =
    /Windows NT.*(Win64|WOW64|x64)/i.test(ua) && !/ARM|Mobile/i.test(ua)
  const mac =
    /Macintosh/i.test(ua) &&
    !/Mobile/i.test(ua) &&
    (navigator.maxTouchPoints ?? 0) < 2
  const primary = buttonVariants({
    size: 'lg',
    className:
      'desktop-install h-12 gap-2.5 rounded-xl px-5 text-[15px] font-semibold',
  })

  return (
    <div className='flex flex-wrap items-center justify-center gap-x-5 gap-y-2 lg:justify-start'>
      {windows ? (
        <a {...props.release.setup} className={primary}>
          <FaWindows aria-hidden className='size-4' />
          {t('Download for Windows x64')}
          <Download aria-hidden className='size-4' />
        </a>
      ) : (
        <a className={primary} href={mac ? '#macos' : '#downloads'}>
          {mac ? (
            <FaApple aria-hidden className='size-5' />
          ) : (
            <Download aria-hidden className='size-5' />
          )}
          {mac ? t('Choose a Mac build') : t('Choose a download')}
        </a>
      )}
      {windows && (
        <a className='desktop-jump' href='#downloads'>
          {t('All downloads')} <ArrowDown aria-hidden className='size-4' />
        </a>
      )}
      {!windows && props.release.hasSkills && (
        <a className='desktop-jump' href='#image-skill'>
          {t('Image generation guide')}{' '}
          <ArrowDown aria-hidden className='size-4' />
        </a>
      )}
    </div>
  )
}

export function DownloadOptions(props: { release: DesktopRelease }) {
  const { t } = useTranslation()
  const platforms = [
    {
      id: 'windows',
      name: 'Windows',
      requirement: 'x64',
      help: t(
        'For the portable edition, extract the entire ZIP into a new folder.'
      ),
      icon: <FaWindows aria-hidden className='text-[var(--desktop-accent)]' />,
      packages: [
        { name: t('Installer'), format: 'EXE', file: props.release.setup },
        {
          name: t('Portable edition'),
          format: 'ZIP',
          file: props.release.portable,
        },
      ],
    },
    {
      id: 'macos',
      name: 'macOS',
      requirement: '13+',
      help:
        props.release.mac.length > 1
          ? t('Check your chip in the Apple menu under About This Mac.')
          : null,
      icon: <FaApple aria-hidden />,
      packages: props.release.mac.map((item) => ({
        name: item.name,
        format: 'DMG',
        detail: item.cpu,
        file: item.file,
      })),
    },
  ]

  return (
    <section
      id='downloads'
      aria-labelledby='downloads-title'
      className='scroll-mt-24'
    >
      <div className='mb-5 flex flex-wrap items-center justify-between gap-x-4 gap-y-1'>
        <h2
          id='downloads-title'
          className='text-2xl font-semibold tracking-tight'
        >
          {t('All downloads')}
        </h2>
        <a
          className='desktop-jump text-[var(--desktop-accent)]'
          href={props.release.checksums}
          target='_blank'
          rel='noopener noreferrer'
        >
          {t('SHA-256 checksums')}{' '}
          <ArrowUpRight aria-hidden className='size-4' />
        </a>
      </div>
      <ItemGroup
        aria-label={t('All platforms')}
        className='grid grid-cols-1 gap-5 md:grid-cols-2'
      >
        {platforms.map((platform) => (
          <Item
            id={platform.id}
            key={platform.id}
            variant='outline'
            role='listitem'
            className='bg-card min-w-0 scroll-mt-24 flex-col items-stretch gap-4 rounded-2xl p-5 shadow-xs sm:p-6'
          >
            <div className='flex items-center gap-3'>
              <ItemMedia className='text-2xl'>{platform.icon}</ItemMedia>
              <ItemTitle className='gap-2 text-xl font-semibold tracking-tight'>
                {platform.name}
                <span className='text-muted-foreground text-sm font-normal'>
                  {platform.requirement}
                </span>
              </ItemTitle>
            </div>
            <ItemContent className='gap-1'>
              {platform.packages.map((pkg) => (
                <a
                  key={pkg.file.download}
                  {...pkg.file}
                  className='desktop-package group'
                  aria-label={`${t('Download')} ${platform.name} ${platform.requirement} ${pkg.name} ${pkg.format}`}
                >
                  <span className='flex flex-wrap items-baseline gap-x-2 font-medium'>
                    {pkg.name}
                    {'detail' in pkg && (
                      <span className='text-muted-foreground text-xs font-normal'>
                        {pkg.detail}
                      </span>
                    )}
                  </span>
                  <span className='flex shrink-0 items-center gap-2 text-xs font-semibold text-[var(--desktop-accent)]'>
                    {pkg.format}
                    <Download
                      aria-hidden
                      className='size-4 motion-safe:transition-transform motion-safe:group-hover:translate-y-0.5'
                    />
                  </span>
                </a>
              ))}
            </ItemContent>
            {platform.help && (
              <p className='text-muted-foreground text-[13px] leading-5'>
                {platform.help}
              </p>
            )}
          </Item>
        ))}
      </ItemGroup>
      <Alert className='mt-4 gap-y-1 rounded-xl border-none bg-transparent px-0 py-2'>
        <ShieldAlert aria-hidden />
        <AlertTitle>{t('Before installing')}</AlertTitle>
        <AlertDescription className='leading-6'>
          {t('Before updating, quit AiProxy from the system tray or menu bar.')}{' '}
          {t(
            'The Windows builds are unsigned. The macOS build is not notarized. Your system may block installation. Keep security protections enabled.'
          )}
        </AlertDescription>
      </Alert>
    </section>
  )
}
