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
import { Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { IconWeChat } from '@/assets/brand-icons/icon-wechat'
import { CopyButton } from '@/components/copy-button'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'

// Serve community images through the site's public /assets route.
const QQ_GROUP_QR = '/assets/community/qq-group-qr-7b6efafaa4aa.png'
const QQ_GROUP_NUMBER = '1077497090'
const WECHAT_ID = 'ls587657'
const WECHAT_NOTE = 'aiproxy'

export function OfficialCommunity() {
  const { t } = useTranslation()

  return (
    <Dialog
      trigger={
        <Button
          variant='ghost'
          size='sm'
          className='h-8 gap-1.5 border border-emerald-200 bg-emerald-50 px-2 text-emerald-800 hover:bg-emerald-100 hover:text-emerald-900 sm:px-3 dark:border-emerald-800 dark:bg-emerald-950 dark:text-emerald-200 dark:hover:bg-emerald-900 dark:hover:text-emerald-100'
          aria-label={t('Official Community')}
          title={t('Official Community')}
        >
          <Users className='size-4' aria-hidden='true' />
          <span className='hidden sm:inline'>{t('Official Community')}</span>
        </Button>
      }
      title={t('Join the official community')}
      description={t(
        'Scan to join the QQ group or request a WeChat invitation.'
      )}
      contentClassName='gap-4 rounded-3xl p-4 shadow-xl sm:max-w-[480px] sm:p-6'
      headerClassName='gap-3 pr-4'
      titleClassName='text-2xl leading-tight font-semibold tracking-tight'
      descriptionClassName='text-sm leading-6'
      bodyClassName='space-y-3'
    >
      <section
        aria-label={t('QQ Group')}
        className='grid min-w-0 justify-items-center gap-3 rounded-2xl border border-sky-100 bg-sky-50 p-4 text-center sm:grid-cols-[minmax(0,1fr)_auto] sm:items-center sm:justify-items-start sm:gap-4 sm:text-start dark:border-sky-900 dark:bg-sky-950'
      >
        <div className='max-w-full min-w-0 space-y-2'>
          <h3 className='text-lg font-semibold tracking-tight'>
            {t('QQ Group')}
          </h3>
          <p className='text-muted-foreground text-sm leading-5'>
            {t('Scan with QQ or search for the group number.')}
          </p>
          <p className='text-xl leading-tight font-semibold tabular-nums'>
            {QQ_GROUP_NUMBER}
          </p>
          <CopyButton
            value={QQ_GROUP_NUMBER}
            aria-label={t('Copy QQ group number')}
            variant='outline'
            size='sm'
            className='h-auto min-h-9 max-w-full py-1 whitespace-normal'
            notify
          >
            {t('Copy QQ group number')}
          </CopyButton>
        </div>
        <div className='relative size-40 max-w-full overflow-hidden rounded-xl border border-sky-100 bg-white sm:size-44 dark:border-sky-800'>
          {/* Show the square scan area from the original QQ invite poster. */}
          <img
            src={QQ_GROUP_QR}
            alt={t('QQ group QR code')}
            width={1284}
            height={2289}
            loading='lazy'
            className='absolute top-[-68.5%] left-[-14.2%] h-auto w-[128.4%] max-w-none'
          />
        </div>
      </section>

      <section
        aria-label={t('WeChat Group')}
        className='min-w-0 space-y-3 rounded-2xl border border-emerald-100 bg-emerald-50 p-4 dark:border-emerald-900 dark:bg-emerald-950'
      >
        <div className='flex items-center gap-3'>
          <div className='flex size-10 shrink-0 items-center justify-center rounded-xl bg-emerald-600 text-white'>
            <IconWeChat className='size-6' aria-hidden='true' />
          </div>
          <h3 className='text-lg font-semibold tracking-tight'>
            {t('WeChat Group')}
          </h3>
        </div>
        <p className='text-muted-foreground text-sm leading-5'>
          {t(
            'The WeChat group has reached 200 members. Add our support account to get an invitation.'
          )}
        </p>
        <div className='flex flex-wrap items-center gap-x-3 gap-y-2'>
          <p className='text-base font-semibold'>{WECHAT_ID}</p>
          <CopyButton
            value={WECHAT_ID}
            aria-label={t('Copy WeChat ID')}
            variant='outline'
            size='sm'
            className='h-auto min-h-9 max-w-full py-1 whitespace-normal'
            notify
          >
            {t('Copy WeChat ID')}
          </CopyButton>
        </div>
        <p className='text-sm font-medium'>
          {t(
            'When adding on WeChat, include {{note}} in your verification message.',
            { note: WECHAT_NOTE }
          )}
        </p>
      </section>
    </Dialog>
  )
}
