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
import { BookOpen, SlidersHorizontal } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Mockup } from '@/components/layout/components/mockup'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useTheme } from '@/context/theme-provider'

// The public site reserves /static/image for separately hosted files.
// Use the app-served /assets route with content hashes for immutable previews.
const modelsDark = '/assets/desktop/models-dark-7a125ecbea84.webp'
const modelsLight = '/assets/desktop/models-light-9aac8d39f028.webp'
const skillsDark = '/assets/desktop/skills-dark-d3a543337257.webp'
const skillsLight = '/assets/desktop/skills-light-4b352c16bd83.webp'

export function DesktopPreview() {
  const { t } = useTranslation()
  const dark = useTheme().resolvedTheme === 'dark'
  const previews = [
    {
      id: 'models',
      title: t('Model setup'),
      alt: t('Codex model and connection settings in AiProxy Desktop'),
      image: dark ? modelsDark : modelsLight,
      Icon: SlidersHorizontal,
    },
    {
      id: 'skills',
      title: t('Skills library'),
      alt: t(
        'One-click installation of AiProxy Image for Codex in the Skills library'
      ),
      image: dark ? skillsDark : skillsLight,
      Icon: BookOpen,
    },
  ]

  return (
    <Tabs
      defaultValue='models'
      className='mx-auto w-full max-w-xl min-w-0 items-center gap-5 lg:max-w-none'
    >
      <TabsList
        aria-label={t('Desktop preview')}
        className='desktop-switch order-last max-w-full rounded-full p-1 group-data-horizontal/tabs:h-10'
      >
        {previews.map((preview) => (
          <TabsTrigger
            key={preview.id}
            value={preview.id}
            className='rounded-full px-3 text-xs sm:px-4 sm:text-sm'
          >
            <preview.Icon aria-hidden className='size-3.5' />
            {preview.title}
          </TabsTrigger>
        ))}
      </TabsList>
      {previews.map((preview) => (
        <TabsContent className='w-full' key={preview.id} value={preview.id}>
          <Mockup className='desktop-window rounded-xl sm:rounded-2xl'>
            <img
              src={preview.image}
              alt={preview.alt}
              width={1422}
              height={936}
              className='h-auto w-full'
            />
          </Mockup>
        </TabsContent>
      ))}
    </Tabs>
  )
}
