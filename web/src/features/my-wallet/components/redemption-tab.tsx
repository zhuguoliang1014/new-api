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
import { Gift, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { TitledCard } from '@/components/ui/titled-card'

interface RedemptionTabProps {
  code: string
  onCodeChange: (code: string) => void
  onRedeem: () => void
  redeeming: boolean
  enabled: boolean
}

export function RedemptionTab(props: RedemptionTabProps) {
  const { t } = useTranslation()
  if (!props.enabled) {
    return (
      <Alert>
        <AlertDescription>
          {t('Redemption is currently unavailable.')}
        </AlertDescription>
      </Alert>
    )
  }

  return (
    <TitledCard
      title={t('Redemption Code')}
      icon={<Gift />}
      description={t('Have a code? Redeem it for credit')}
      disableHoverEffect
    >
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (!props.redeeming && props.code.trim()) props.onRedeem()
        }}
        className='w-full max-w-2xl space-y-3'
      >
        <Label htmlFor='redemption-code'>{t('Redemption Code')}</Label>
        <div className='flex min-w-0 gap-2'>
          <Input
            id='redemption-code'
            value={props.code}
            onChange={(event) => props.onCodeChange(event.target.value)}
            placeholder={t('Enter your redemption code')}
            disabled={props.redeeming}
            className='bg-background h-10 min-w-0 flex-1'
          />
          <Button
            type='submit'
            disabled={props.redeeming || !props.code.trim()}
            className='h-10 px-5'
          >
            {props.redeeming && (
              <Loader2 className='size-4 animate-spin' aria-hidden='true' />
            )}
            {t('Redeem')}
          </Button>
        </div>
      </form>
    </TitledCard>
  )
}
