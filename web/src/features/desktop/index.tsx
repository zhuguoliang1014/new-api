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
import { Download, Laptop, Monitor, Package, ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import {
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemMedia,
  ItemTitle,
} from '@/components/ui/item'
import { useStatus } from '@/hooks/use-status'

export function DesktopDownloads() {
  const { t } = useTranslation()
  const { status, loading } = useStatus()
  const version = status?.desktop_version
  const released =
    typeof version === 'string' && /^\d{1,9}\.\d{1,9}\.\d{1,9}$/.test(version)
  const directory = `https://aiproxycode.com/static/desktop/${version}`
  const releaseParts = released ? version.split('.').map(Number) : []
  const splitMac =
    released &&
    (releaseParts[0] > 0 ||
      releaseParts[1] > 1 ||
      (releaseParts[1] === 1 && releaseParts[2] >= 5))
  const macFiles = splitMac
    ? [
        {
          title: 'macOS 13+ · Apple Silicon',
          description: 'arm64',
          suffix: 'macOS-AppleSilicon.dmg',
          Icon: Laptop,
        },
        {
          title: 'macOS 13+ · Intel',
          description: 'x86_64',
          suffix: 'macOS-Intel.dmg',
          Icon: Laptop,
        },
      ]
    : [
        {
          title: 'macOS 13+',
          description: 'Apple Silicon · Intel',
          suffix: 'macOS-Universal.dmg',
          Icon: Laptop,
        },
      ]
  const files = [
    {
      title: 'Windows x64',
      description: t('Installer'),
      suffix: 'Windows-x64-Setup.exe',
      Icon: Monitor,
    },
    ...macFiles,
    {
      title: 'Windows x64',
      description: t('Portable edition'),
      suffix: 'Windows-x64-Portable.zip',
      Icon: Package,
    },
  ]
  return (
    <PublicLayout>
      <div className='mx-auto max-w-3xl space-y-7 py-6 md:py-12'>
        <div className='space-y-4'>
          <div className='flex flex-wrap items-center gap-3'>
            <h1 className='text-3xl font-semibold tracking-tight sm:text-4xl'>
              AiProxy Desktop
            </h1>
            {released && (
              <Badge variant='secondary'>
                v{version} · {t('Beta')}
              </Badge>
            )}
          </div>
          <p className='text-muted-foreground text-base leading-relaxed'>
            {t(
              'Sign in or use an API key. Choose a client, model and connection, then restart the client to apply your changes.'
            )}
          </p>
        </div>
        {loading && !version && <LoadingState />}
        {!released && !loading && (
          <p role='status'>{t('Downloads are temporarily unavailable.')}</p>
        )}
        {released && (
          <>
            <Alert>
              <ShieldAlert aria-hidden />
              <AlertTitle>{t('Before installing')}</AlertTitle>
              <AlertDescription>
                {t(
                  'The Windows builds are unsigned. The macOS build is not notarized. Your system may block installation. Keep security protections enabled.'
                )}
              </AlertDescription>
            </Alert>
            <ItemGroup>
              {files.map(({ title, description, suffix, Icon }) => {
                const file = `AiProxy-${version}-${suffix}`
                const format = suffix.split('.').pop()?.toUpperCase()
                return (
                  <Item
                    key={suffix}
                    role='listitem'
                    variant='outline'
                    className='gap-3 px-4 py-4 sm:gap-5 sm:px-5'
                  >
                    <ItemMedia variant='icon'>
                      <Icon aria-hidden className='size-5' />
                    </ItemMedia>
                    <ItemContent>
                      <ItemTitle>{title}</ItemTitle>
                      <ItemDescription className='line-clamp-none'>
                        {description}
                      </ItemDescription>
                    </ItemContent>
                    <ItemActions>
                      <a
                        className={buttonVariants({
                          variant: format === 'ZIP' ? 'outline' : 'default',
                        })}
                        href={`${directory}/${file}`}
                        download={file}
                        aria-label={`${t('Download')} ${title} ${format}`}
                      >
                        <Download aria-hidden />
                        {t('Download')} {format}
                      </a>
                    </ItemActions>
                  </Item>
                )
              })}
            </ItemGroup>
            <div className='flex flex-wrap items-center justify-between gap-2 text-sm'>
              <a
                className='text-primary underline underline-offset-4'
                href={`${directory}/SHA256SUMS.txt`}
                target='_blank'
                rel='noopener noreferrer'
              >
                {t('SHA-256 checksums')}
              </a>
              <a
                className='text-muted-foreground hover:text-foreground underline underline-offset-4'
                href='https://aiproxycode.com/docs/'
              >
                {t('Docs')}
              </a>
            </div>
          </>
        )}
        <div className='border-t pt-6'>
          <h2 className='font-medium'>{t('Supported clients')}</h2>
          <p className='text-muted-foreground mt-2 text-sm leading-7'>
            Codex · Claude Desktop · Claude Code CLI · WorkBuddy · DeepSeek
            Harness · Gemini CLI · OpenClaw · OpenCode
          </p>
        </div>
      </div>
    </PublicLayout>
  )
}
