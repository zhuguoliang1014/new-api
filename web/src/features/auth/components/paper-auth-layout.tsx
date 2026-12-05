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
import { Link } from '@tanstack/react-router'
import { Moon, Sun } from 'lucide-react'
import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useTheme } from '@/context/theme-provider'
import { useSystemConfig } from '@/hooks/use-system-config'
import { cn } from '@/lib/utils'

import '@/styles/paper-auth.css'

const marqueeRows = [
  { id: 'top-models', content: 'Claude · GPT · Gemini · DeepSeek · Qwen ·' },
  {
    id: 'tagline',
    content: (
      <>
        <em>one key,</em> every model <em>—</em>
      </>
    ),
  },
  { id: 'bottom-models', content: 'Kimi · GLM · Grok · Llama · Mistral ·' },
]

type PaperAuthLayoutProps = {
  title: string
  accountLink?: ReactNode
  children: ReactNode
}

export function PaperAuthLayout({
  title,
  accountLink,
  children,
}: PaperAuthLayoutProps) {
  const { t, i18n } = useTranslation()
  const titleId = useId()
  const { systemName, logo, loading } = useSystemConfig()
  const { resolvedTheme, setTheme } = useTheme()
  const isDark = resolvedTheme === 'dark'
  const tagline = t('One key, every model')
  const isCjk = (i18n.resolvedLanguage ?? i18n.language ?? '').startsWith('zh')

  return (
    <div className={cn('paper-auth', isCjk && 'paper-auth--cjk')}>
      <div className='paper-auth-marquee' aria-hidden='true'>
        {marqueeRows.map(({ id, content }) => (
          <div key={id} className='paper-auth-marquee-row'>
            <div className='paper-auth-marquee-track'>
              {[0, 1, 2, 3].map((copy) => (
                <span key={copy}>{content}</span>
              ))}
            </div>
          </div>
        ))}
      </div>

      <header className='paper-auth-header'>
        <Link to='/' className='paper-auth-brand'>
          {loading ? (
            <>
              <Skeleton className='size-7 rounded-sm' />
              <Skeleton className='h-5 w-24' />
              <span className='sr-only'>{systemName}</span>
            </>
          ) : (
            <>
              <img src={logo} alt='' width={28} height={28} />
              <span>{systemName}</span>
            </>
          )}
        </Link>
        <Button
          type='button'
          variant='ghost'
          size='icon'
          className='paper-auth-control'
          aria-label={t('Toggle theme')}
          aria-pressed={isDark}
          onClick={() => setTheme(isDark ? 'light' : 'dark')}
        >
          {isDark ? <Sun /> : <Moon />}
        </Button>
      </header>

      <main className='paper-auth-main'>
        <section className='paper-auth-card' aria-labelledby={titleId}>
          <div className='paper-auth-heading'>
            <p className='paper-auth-eyebrow'>{t('AI Gateway')}</p>
            <h1 id={titleId}>{title}</h1>
            {accountLink && (
              <p className='paper-auth-account-link'>{accountLink}</p>
            )}
          </div>
          {children}
        </section>
      </main>

      <footer className='paper-auth-footer'>{tagline}</footer>
    </div>
  )
}
