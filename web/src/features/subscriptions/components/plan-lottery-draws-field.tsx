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
import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

export function PlanLotteryDrawsField() {
  const { t } = useTranslation()
  const form = useFormContext<{ lottery_draws: number }>()
  return (
    <FormField
      control={form.control}
      name='lottery_draws'
      render={({ field }) => (
        <FormItem>
          <FormLabel>{t('Bonus lottery draws')}</FormLabel>
          <FormControl>
            <Input {...field} type='number' min={0} max={1000} step={1} />
          </FormControl>
          <FormDescription>
            {t(
              'Granted as bonus lottery chances after each successful purchase; 0 means no bonus draws.'
            )}
          </FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}
