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
import { useQuery } from '@tanstack/react-query'
import { Check, ChevronsUpDown, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { getUser, searchUsers } from '@/features/users/api'
import type { User } from '@/features/users/types'

export interface SelectedLotteryUser {
  id: number
  username: string
  display_name?: string
  email?: string
}

interface UserSearchPickerProps {
  id?: string
  value: SelectedLotteryUser | null
  onChange: (user: SelectedLotteryUser | null) => void
}

function toSelectedUser(u: User): SelectedLotteryUser {
  return {
    id: u.id,
    username: u.username,
    display_name: u.display_name,
    email: u.email,
  }
}

export function UserSearchPicker(props: UserSearchPickerProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [keyword, setKeyword] = useState('')
  const [debounced, setDebounced] = useState('')

  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(keyword.trim()), 250)
    return () => window.clearTimeout(timer)
  }, [keyword])

  const searchQuery = useQuery({
    queryKey: ['lottery-admin', 'user-search', debounced],
    enabled: open,
    queryFn: async (): Promise<SelectedLotteryUser[]> => {
      const results: SelectedLotteryUser[] = []
      const seen = new Set<number>()

      if (/^\d+$/.test(debounced)) {
        const numericId = Number.parseInt(debounced, 10)
        if (numericId > 0) {
          try {
            const byId = await getUser(numericId)
            const isEnabled =
              byId.data?.status === undefined || byId.data.status === 1
            if (byId.success && byId.data?.id && isEnabled) {
              results.push(toSelectedUser(byId.data))
              seen.add(byId.data.id)
            }
          } catch {
            // Fall through to keyword search when no exact ID matches.
          }
        }
      }

      const res = await searchUsers({
        keyword: debounced,
        status: '1',
        p: 1,
        page_size: 10,
      })
      if (!res.success) {
        throw new Error(res.message || 'Failed to search users')
      }
      const items = res.data?.items ?? []
      for (const item of items) {
        if (!seen.has(item.id)) {
          results.push(toSelectedUser(item))
          seen.add(item.id)
        }
      }
      return results
    },
  })

  const users = searchQuery.data ?? []

  let emptyContent = t('No matching users found')
  if (searchQuery.isFetching) {
    emptyContent = t('Searching...')
  } else if (searchQuery.isError) {
    emptyContent = t('Failed to search users')
  }

  return (
    <div className='flex items-center gap-1'>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          render={
            <Button
              id={props.id}
              type='button'
              variant='outline'
              role='combobox'
              aria-label={
                props.value
                  ? `${props.value.username} (#${props.value.id})`
                  : t('Select User')
              }
              aria-expanded={open}
              className='min-w-0 flex-1 justify-between font-normal'
            />
          }
        >
          <span className='truncate'>
            {props.value
              ? `${props.value.username} (#${props.value.id})`
              : t('Select User')}
          </span>
          <ChevronsUpDown
            className='text-muted-foreground ml-2 size-4 shrink-0'
            aria-hidden='true'
          />
        </PopoverTrigger>
        <PopoverContent className='w-72 p-0' align='start'>
          <Command shouldFilter={false}>
            <CommandInput
              value={keyword}
              onValueChange={setKeyword}
              placeholder={t('Search by username, email, or ID...')}
            />
            <CommandList>
              <CommandEmpty>{emptyContent}</CommandEmpty>
              <CommandGroup>
                {users.map((user) => {
                  const isSelected = props.value?.id === user.id
                  const subtitle = user.display_name || user.email || ''
                  return (
                    <CommandItem
                      key={user.id}
                      value={String(user.id)}
                      onSelect={() => {
                        props.onChange(user)
                        setOpen(false)
                        setKeyword('')
                      }}
                    >
                      <div className='flex min-w-0 flex-1 flex-col'>
                        <span className='truncate font-medium'>
                          {user.username} (#{user.id})
                        </span>
                        {subtitle ? (
                          <span className='text-muted-foreground truncate text-xs'>
                            {subtitle}
                          </span>
                        ) : null}
                      </div>
                      {isSelected ? (
                        <Check
                          className='text-primary ml-2 size-4 shrink-0'
                          aria-hidden='true'
                        />
                      ) : null}
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
      {props.value ? (
        <Button
          type='button'
          variant='ghost'
          size='icon'
          className='shrink-0'
          aria-label={t('Clear selection')}
          onClick={() => props.onChange(null)}
        >
          <X className='size-4' aria-hidden='true' />
        </Button>
      ) : null}
    </div>
  )
}
