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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { FreezeCardBalance } from '@/features/my-wallet/components/subscription-controls'
import { SubscriptionQuantity } from '@/features/subscriptions/components/subscription-quantity'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import {
  getServerErrorMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'

import { getUser, giftFreezeCards } from '../api'
import {
  freezeCardGiftSchema,
  MAX_FREEZE_CARD_GIFT,
  type FreezeCardGiftValues,
} from '../lib/user-form'
import { useUsers } from './users-provider'

type Gift = { userId: number; count: number; balance: number }

export function UserFreezeCardsDrawer() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { open, currentRow, setOpen } = useUsers()
  const visible = open === 'gift-freeze-cards' && !!currentRow
  const userId = visible ? currentRow.id : 0
  const queryClient = useQueryClient()
  const [confirmation, setConfirmation] = useState<Gift | null>(null)
  const form = useForm<FreezeCardGiftValues>({
    resolver: zodResolver(freezeCardGiftSchema),
    defaultValues: { count: '1' },
    mode: 'onChange',
  })
  const balance = useQuery({
    queryKey: ['users', userId, 'freeze-cards'],
    enabled: visible,
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    meta: { errorToast: false },
    queryFn: async () => {
      const user = requireServerSuccess(await getUser(userId)).data
      if (
        user?.id !== userId ||
        user.freeze_cards == null ||
        !Number.isSafeInteger(user.freeze_cards) ||
        user.freeze_cards < 0
      ) {
        throw new Error(t('Loading failed'))
      }
      return user.freeze_cards
    },
  })

  function close() {
    setConfirmation(null)
    form.reset()
    setOpen(null)
  }

  const gift = useMutation({
    mutationFn: async (input: Gift) => {
      const result = requireServerSuccess(
        await giftFreezeCards(input.userId, input.count, input.balance)
      )
      if (
        !result.success ||
        result.data?.freeze_cards !== input.balance + input.count
      ) {
        throw new Error(t('Unable to confirm the update result'))
      }
    },
    retry: false,
    onSuccess: (_, input) => {
      toast.success(t('Freeze cards gifted successfully'))
      void queryClient.invalidateQueries({
        queryKey: ['wallet', 'subscriptions', input.userId],
      })
      close()
    },
    onError: (error) => {
      setConfirmation(null)
      handleServerError(error, t('Request failed'))
      void balance.refetch()
    },
  })

  const canSubmit = balance.isSuccess && !balance.isFetching && !gift.isPending
  function onSubmit(values: FreezeCardGiftValues) {
    if (!canSubmit || balance.data == null) return
    setConfirmation({
      userId,
      count: Number(values.count),
      balance: balance.data,
    })
  }

  return (
    <Sheet
      open={visible}
      onOpenChange={(next) => {
        if (!next && !gift.isPending) close()
      }}
    >
      <SheetContent className={sideDrawerContentClassName('sm:max-w-md')}>
        <SheetHeader className={sideDrawerHeaderClassName('pr-12 sm:pr-12')}>
          <SheetTitle>{t('Gift freeze cards')}</SheetTitle>
          <SheetDescription className='break-all'>
            {currentRow?.username} (ID: {currentRow?.id})
          </SheetDescription>
        </SheetHeader>
        <form
          className='flex min-h-0 flex-1 flex-col'
          noValidate
          onSubmit={form.handleSubmit(onSubmit)}
        >
          <div className={sideDrawerFormClassName()}>
            {balance.isPending && <LoadingState />}
            {balance.isError && (
              <ErrorState
                title={t('Loading failed')}
                description={getServerErrorMessage(balance.error)}
                onRetry={() => void balance.refetch()}
              />
            )}
            {balance.isSuccess && (
              <>
                <FreezeCardBalance
                  cards={balance.data}
                  caption={t('Available across subscriptions')}
                />
                <Controller
                  control={form.control}
                  name='count'
                  render={({ field, fieldState }) => (
                    <SubscriptionQuantity
                      label={t('Cards to gift')}
                      value={field.value}
                      onChange={field.onChange}
                      max={MAX_FREEZE_CARD_GIFT}
                      disabled={!canSubmit}
                      hint={
                        fieldState.invalid
                          ? undefined
                          : t('New balance of {{balance}}', {
                              balance: formatNumber(
                                balance.data + Number(field.value),
                                locale
                              ),
                            })
                      }
                    />
                  )}
                />
              </>
            )}
          </div>
          <SheetFooter className={sideDrawerFooterClassName()}>
            <Button
              type='button'
              variant='outline'
              disabled={gift.isPending}
              onClick={close}
            >
              {t('Cancel')}
            </Button>
            <Button
              type='submit'
              disabled={!canSubmit || !form.formState.isValid}
            >
              {t('Gift freeze cards')}
            </Button>
          </SheetFooter>
        </form>
        <ConfirmDialog
          open={!!confirmation}
          onOpenChange={(next) => {
            if (!next && !gift.isPending) setConfirmation(null)
          }}
          title={t('Gift freeze cards')}
          desc={t(
            'Increase the freeze card balance for {{username}} (#{{id}}) by {{cards}}?',
            {
              username: currentRow?.username,
              id: confirmation?.userId,
              cards: formatNumber(confirmation?.count, locale),
            }
          )}
          confirmText={gift.isPending ? t('Submitting...') : t('Confirm')}
          isLoading={gift.isPending}
          handleConfirm={() => {
            if (confirmation && !gift.isPending) gift.mutate(confirmation)
          }}
        />
      </SheetContent>
    </Sheet>
  )
}
