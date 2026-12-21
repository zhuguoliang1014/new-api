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
import { ArrowUpRight, ImagePlus } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { PublicLayout } from '@/components/layout'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { useStatus } from '@/hooks/use-status'

import '@/styles/desktop.css'

import { DownloadOptions, DownloadShortcuts } from './download-options'
import { DesktopPreview } from './preview'
import { desktopRelease } from './release'

function ImageSkillGuide() {
  const { t } = useTranslation()
  const example = `$aiproxy-image ${t('Create a travel poster of a sunrise over snowy mountains.')}`
  const steps = [
    t('Open AiProxy Desktop and sign in through your browser.'),
    t(
      'In the Skills library, find AiProxy Image and select One-click install.'
    ),
    t('Start a new chat in the local Codex app and send the prompt below.'),
  ]

  return (
    <section
      id='image-skill'
      aria-labelledby='skill-title'
      className='desktop-guide mt-9 scroll-mt-24 rounded-2xl p-5 sm:p-8'
    >
      <div className='flex items-center gap-3'>
        <ImagePlus
          aria-hidden
          className='size-6 text-[var(--desktop-accent)]'
        />
        <h2
          id='skill-title'
          className='text-xl font-semibold tracking-tight sm:text-2xl'
        >
          {t('Generate images in Codex')}
        </h2>
      </div>
      <p className='text-muted-foreground mt-2 text-sm leading-6'>
        {t(
          'Desktop sets up a dedicated image key without changing your chat model. Installation is free. Image generation is billed as usual.'
        )}
      </p>
      <ol className='my-6 grid gap-4 text-sm leading-6 md:grid-cols-3 md:gap-8'>
        {steps.map((step, index) => (
          <li key={step} className='flex items-start gap-3'>
            <span
              aria-hidden
              className='desktop-step flex size-6 shrink-0 items-center justify-center rounded-full text-xs font-semibold'
            >
              {index + 1}
            </span>
            {step}
          </li>
        ))}
      </ol>
      <div className='bg-background border-border flex items-center justify-between gap-2 rounded-xl border py-2 pr-2 pl-4 shadow-xs'>
        <code className='min-w-0 text-sm leading-6 break-words'>{example}</code>
        <CopyButton
          value={example}
          className='size-10'
          aria-label={t('Copy prompt')}
          notify
        />
      </div>
      <p className='text-muted-foreground mt-3 text-sm leading-6'>
        {t('If the skill is missing, restart Codex and open a new chat.')}
      </p>
    </section>
  )
}

export function DesktopDownloads() {
  const { t } = useTranslation()
  const { status, loading } = useStatus()
  const release = desktopRelease(status?.desktop_version)

  return (
    <PublicLayout showMainContainer={false} showNotifications={false}>
      <main className='desktop-page'>
        <section className='desktop-hero relative isolate overflow-hidden'>
          <div className='mx-auto grid max-w-[1200px] items-center gap-9 px-5 pt-24 pb-10 sm:px-8 sm:pt-28 sm:pb-14 lg:grid-cols-[0.91fr_1.09fr] lg:gap-10 lg:pt-32 lg:pb-16'>
            <div className='flex min-w-0 flex-col items-center text-center lg:items-start lg:pb-10 lg:text-left'>
              {release && (
                <div className='mb-5 flex flex-wrap items-center justify-center gap-x-3 gap-y-2 text-sm lg:justify-start'>
                  <Badge
                    variant='outline'
                    className='desktop-version h-7 gap-2 rounded-full px-3'
                  >
                    <span
                      aria-hidden
                      className='size-1.5 rounded-full bg-current'
                    />
                    v{release.version} · {t('Beta')}
                  </Badge>
                  {release.version === '0.1.8' && (
                    <span className='desktop-note'>
                      {t('Fixed image skill installation on Windows')}
                    </span>
                  )}
                </div>
              )}
              <h1 className='desktop-heading text-[clamp(2.1rem,7.8vw,3.75rem)] leading-[1.1] font-bold tracking-[-0.055em] lg:text-[clamp(3rem,4.6vw,3.625rem)]'>
                AiProxy Desktop
              </h1>
              <p className='desktop-note mt-5 mb-7 max-w-lg text-base leading-7 sm:text-[17px] sm:leading-8 lg:max-w-[29rem]'>
                {release?.hasSkills
                  ? t(
                      'Manage models and connections for Codex, Claude Code and more. Install AiProxy Image in one click to create images right in Codex.'
                    )
                  : t(
                      'Sign in or use an API key. Choose a client, model and connection, then restart the client to apply your changes.'
                    )}
              </p>
              {release ? (
                <DownloadShortcuts release={release} />
              ) : (
                <div role='status'>
                  {loading ? (
                    <LoadingState inline message={t('Loading...')} />
                  ) : (
                    t('Downloads are temporarily unavailable.')
                  )}
                </div>
              )}
            </div>
            {release?.hasSkills && <DesktopPreview />}
          </div>
        </section>
        <div className='mx-auto max-w-[1200px] px-5 pt-9 pb-12 sm:px-8 sm:pt-12'>
          {release && <DownloadOptions release={release} />}
          {release?.hasSkills && <ImageSkillGuide />}
          <section className='mt-10 border-t pt-6'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <h2 className='font-semibold'>{t('Supported clients')}</h2>
              {release && (
                <a
                  className='desktop-jump text-[var(--desktop-accent)]'
                  href='https://aiproxycode.com/docs/'
                >
                  {t('Docs')} <ArrowUpRight aria-hidden className='size-4' />
                </a>
              )}
            </div>
            <p className='text-muted-foreground mt-2 text-sm leading-7'>
              Codex · Claude Desktop · Claude Code CLI · WorkBuddy · DeepSeek
              Harness · Gemini CLI · OpenClaw · OpenCode
            </p>
            {release?.hasSkills && (
              <p className='text-muted-foreground mt-2 text-sm leading-6'>
                {t(
                  'Sign in or use an API key. Choose a client, model and connection, then restart the client to apply your changes.'
                )}
              </p>
            )}
          </section>
        </div>
      </main>
    </PublicLayout>
  )
}
