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
import {
  ChartPie,
  SlidersHorizontal,
  Gift,
  Ticket,
  History,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

import { ConfigTab } from './components/config-tab'
import { GrantsTab } from './components/grants-tab'
import { PrizesTab } from './components/prizes-tab'
import { RecordsTab } from './components/records-tab'
import { TodayPoolTab } from './components/today-pool-tab'

export function LotteryAdmin() {
  const { t } = useTranslation()

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Lottery Management')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <Tabs defaultValue='today' className='min-w-0 gap-5'>
          <div className='max-w-full overflow-x-auto border-b pb-1'>
            <TabsList
              variant='line'
              className='h-10! gap-2 max-sm:h-auto! max-sm:w-full max-sm:gap-0 max-sm:[&>button]:h-auto max-sm:[&>button]:flex-col max-sm:[&>button]:px-1 max-sm:[&>button]:text-xs'
            >
              <TabsTrigger className='px-3' value='today'>
                <ChartPie aria-hidden='true' />
                {t("Today's Pool")}
              </TabsTrigger>
              <TabsTrigger className='px-3' value='config'>
                <SlidersHorizontal aria-hidden='true' />
                {t('Config & Visibility')}
              </TabsTrigger>
              <TabsTrigger className='px-3' value='prizes'>
                <Gift aria-hidden='true' />
                {t('Prizes')}
              </TabsTrigger>
              <TabsTrigger className='px-3' value='grants'>
                <Ticket aria-hidden='true' />
                {t('Grants & Batches')}
              </TabsTrigger>
              <TabsTrigger className='px-3' value='records'>
                <History aria-hidden='true' />
                {t('History & Records')}
              </TabsTrigger>
            </TabsList>
          </div>
          <TabsContent value='today'>
            <TodayPoolTab />
          </TabsContent>
          <TabsContent value='config' keepMounted>
            <ConfigTab />
          </TabsContent>
          <TabsContent value='prizes'>
            <PrizesTab />
          </TabsContent>
          <TabsContent value='grants'>
            <GrantsTab />
          </TabsContent>
          <TabsContent value='records'>
            <RecordsTab />
          </TabsContent>
        </Tabs>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
