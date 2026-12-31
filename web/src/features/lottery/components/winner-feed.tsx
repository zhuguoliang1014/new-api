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
import { useInfiniteQuery } from '@tanstack/react-query'
import { ChevronRight, History, Ticket } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { toIntlLocale } from '@/i18n/languages'
import { useAuthStore } from '@/stores/auth-store'

import { getLotteryWinnings } from '../api'
import type { LotteryWinning, MaskedWinnerFeedItem } from '../types'

interface WinnerFeedProps {
  disabled: boolean
  recentWinners: MaskedWinnerFeedItem[]
}

export function WinnerFeed(props: WinnerFeedProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [paused, setPaused] = useState(false)
  const [index, setIndex] = useState(0)
  const count = props.recentWinners.length
  const winner = count ? props.recentWinners[index % count] : undefined

  useEffect(() => {
    if (paused || open || props.disabled || count < 2) return
    const motion = window.matchMedia?.('(prefers-reduced-motion: reduce)')
    const timer = window.setInterval(() => {
      if (!motion?.matches && !document.hidden) setIndex((n) => (n + 1) % count)
    }, 4200)
    return () => window.clearInterval(timer)
  }, [count, paused, open, props.disabled])

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger
        render={<Button variant='ghost' className='lottery-news' />}
        aria-label={t('Recent Winners')}
        disabled={props.disabled}
        onMouseEnter={() => setPaused(true)}
        onMouseLeave={() => setPaused(false)}
        onFocus={() => setPaused(true)}
        onBlur={() => setPaused(false)}
      >
        <span className='lottery-wave' aria-hidden='true'>
          <i />
          <i />
          <i />
          <i />
        </span>
        <span key={index} className='lottery-announcement'>
          {winner
            ? t('{{name}} won {{prize}}', {
                name: winner.masked_username,
                prize: winner.prize_name,
              })
            : t('No winners yet')}
        </span>
        <ChevronRight aria-hidden='true' />
      </DialogTrigger>
      <DialogContent
        className='lottery-paper sm:max-w-md'
        overlayClassName='bg-slate-950/35'
      >
        <DialogTitle className='lottery-paper-title'>
          {t('Recent Winners')}
        </DialogTitle>
        <WinningList
          rows={props.recentWinners}
          emptyText={t('No winners yet')}
        />
      </DialogContent>
    </Dialog>
  )
}

export function MyWinningsButton(props: { disabled: boolean }) {
  const { t } = useTranslation()
  return (
    <Dialog>
      <DialogTrigger
        render={<Button variant='ghost' className='lottery-history' />}
        disabled={props.disabled}
      >
        <History aria-hidden='true' />
        {t('My winnings')}
        <ChevronRight aria-hidden='true' />
      </DialogTrigger>
      <DialogContent
        className='lottery-paper sm:max-w-md'
        overlayClassName='bg-slate-950/35'
      >
        <DialogTitle className='lottery-paper-title'>
          {t('My winnings')}
        </DialogTitle>
        <MyWinnings />
      </DialogContent>
    </Dialog>
  )
}

function MyWinnings() {
  const { t } = useTranslation()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const history = useInfiniteQuery({
    queryKey: ['lottery', 'winnings', userId],
    initialPageParam: '0',
    queryFn: ({ pageParam }) => getLotteryWinnings(pageParam),
    getNextPageParam: (page) =>
      page.next_before_id === '0' ? undefined : page.next_before_id,
    gcTime: 0,
    retry: false,
  })
  if (history.isPending) {
    return (
      <p role='status' className='py-7 text-center'>
        {t('Loading...')}
      </p>
    )
  }
  return (
    <>
      {history.data && (
        <WinningList
          rows={history.data.pages.flatMap((page) => page.items)}
          emptyText={t('No prizes won yet')}
        />
      )}
      {history.isError && (
        <p role='alert' className='text-center'>
          {t('Failed to load draw records')}
        </p>
      )}
      {(history.hasNextPage || history.isError) && (
        <Button
          variant='ghost'
          className='lottery-more'
          disabled={history.isFetching}
          onClick={() =>
            history.hasNextPage
              ? void history.fetchNextPage()
              : void history.refetch()
          }
        >
          {history.isError ? t('Retry') : t('Show more')}
        </Button>
      )}
    </>
  )
}

function WinningList(props: {
  rows: (LotteryWinning | MaskedWinnerFeedItem)[]
  emptyText: string
}) {
  const { i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const dates = new Intl.DateTimeFormat(locale, {
    dateStyle: 'short',
    timeStyle: 'short',
  })
  if (props.rows.length === 0) {
    return <p className='py-7 text-center'>{props.emptyText}</p>
  }
  return (
    <ul className='lottery-log'>
      {props.rows.map((row, i) => (
        <li key={'id' in row ? row.id : `${row.created_at}-${i}`}>
          <Ticket aria-hidden='true' />
          <div>
            {'masked_username' in row && <span>{row.masked_username}</span>}
            <strong>{row.prize_name}</strong>
          </div>
          <time dateTime={new Date(row.created_at * 1000).toISOString()}>
            {dates.format(row.created_at * 1000)}
          </time>
        </li>
      ))}
    </ul>
  )
}
