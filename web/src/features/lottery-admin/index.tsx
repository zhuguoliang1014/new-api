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
        <Tabs defaultValue='today' className='space-y-4'>
          <TabsList className='flex-wrap'>
            <TabsTrigger value='today'>{t("Today's Pool")}</TabsTrigger>
            <TabsTrigger value='config'>{t('Config & Visibility')}</TabsTrigger>
            <TabsTrigger value='prizes'>{t('Prizes')}</TabsTrigger>
            <TabsTrigger value='grants'>{t('Grants & Batches')}</TabsTrigger>
            <TabsTrigger value='records'>{t('History & Records')}</TabsTrigger>
          </TabsList>
          <TabsContent value='today'>
            <TodayPoolTab />
          </TabsContent>
          <TabsContent value='config'>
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
