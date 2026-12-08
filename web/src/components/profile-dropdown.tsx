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
import { useNavigate } from '@tanstack/react-router'
import {
  User,
  Wallet,
  LogOut,
  Settings,
  ShieldCheck,
  ChevronsUpDown,
  KeyRound,
} from 'lucide-react'
import { useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { LanguageSwitcher } from '@/components/language-switcher'
import { SignOutDialog } from '@/components/sign-out-dialog'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import useDialogState from '@/hooks/use-dialog'
import { useIsSidebarModuleVisible } from '@/hooks/use-sidebar-config'
import { useUserDisplay } from '@/hooks/use-user-display'
import { getUserAvatarFallback, getUserAvatarStyle } from '@/lib/avatar'
import { ROLE } from '@/lib/roles'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

const avatarFallbackClassName = 'font-semibold text-white'

export function ProfileDropdown(
  props: {
    placement?: 'header' | 'sidebar'
    triggerClassName?: string
    onNavigate?: () => void
  } = {}
) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [open, setOpen] = useDialogState()
  const user = useAuthStore((state) => state.auth.user)
  const { displayName, roleLabel } = useUserDisplay(user)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const sidebar = props.placement === 'sidebar'
  const isKeysVisible = useIsSidebarModuleVisible('/keys')
  const isSuperAdmin = user?.role === ROLE.SUPER_ADMIN
  const isWalletVisible = useIsSidebarModuleVisible('/wallet')
  const isSecurityVisible = useIsSidebarModuleVisible('/security')
  const avatarName = user?.username || displayName
  const avatarFallback = getUserAvatarFallback(avatarName)
  const avatarFallbackStyle = useMemo(
    () => getUserAvatarStyle(avatarName),
    [avatarName]
  )

  return (
    <>
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger
          render={
            <Button
              ref={triggerRef}
              variant='ghost'
              aria-label={t('Account menu')}
              className={cn(
                sidebar
                  ? 'h-11 w-full min-w-0 justify-start gap-2 rounded-md px-2 text-left group-data-[collapsible=icon]:size-8 group-data-[collapsible=icon]:p-0'
                  : 'relative size-6 p-0',
                props.triggerClassName
              )}
            />
          }
        >
          <Avatar className={sidebar ? 'size-8 shrink-0' : 'size-6'}>
            <AvatarFallback
              className={`${avatarFallbackClassName} text-[11px]`}
              style={avatarFallbackStyle}
            >
              {avatarFallback}
            </AvatarFallback>
          </Avatar>
          {sidebar && (
            <>
              <span className='min-w-0 flex-1 group-data-[collapsible=icon]:hidden'>
                <span className='block truncate text-sm font-semibold'>
                  {displayName}
                </span>
                <span className='text-muted-foreground block truncate text-xs font-normal'>
                  {roleLabel}
                </span>
              </span>
              <ChevronsUpDown
                className='text-muted-foreground size-4 shrink-0 group-data-[collapsible=icon]:hidden'
                aria-hidden='true'
              />
            </>
          )}
        </DropdownMenuTrigger>
        <DropdownMenuContent
          positionerClassName='z-70'
          align={sidebar ? 'start' : 'end'}
          side={sidebar ? 'top' : 'bottom'}
          sideOffset={8}
          className='w-64 max-w-[calc(100vw-1.5rem)] rounded-lg p-1.5 shadow-lg [&_[data-slot=dropdown-menu-item]]:gap-2 [&_[data-slot=dropdown-menu-item]]:rounded-md [&_[data-slot=dropdown-menu-item]]:px-2.5 [&_[data-slot=dropdown-menu-item]]:py-2'
        >
          <div className='space-y-1 px-2.5 py-2.5'>
            <div className='flex min-w-0 items-center gap-2'>
              <p className='truncate text-sm font-semibold'>{displayName}</p>
              <Badge variant='outline' className='shrink-0 text-[10px]'>
                {roleLabel}
              </Badge>
            </div>
            {user?.email && (
              <p className='text-muted-foreground truncate text-xs'>
                {user.email}
              </p>
            )}
          </div>

          <DropdownMenuSeparator />

          {!sidebar && (
            <>
              <DropdownMenuItem
                onClick={() => {
                  props.onNavigate?.()
                  void navigate({ to: '/profile' })
                }}
              >
                <User className='size-4' />
                {t('Profile')}
              </DropdownMenuItem>

              {isKeysVisible && (
                <DropdownMenuItem
                  onClick={() => {
                    props.onNavigate?.()
                    void navigate({ to: '/keys' })
                  }}
                >
                  <KeyRound className='size-4' />
                  {t('API Keys')}
                </DropdownMenuItem>
              )}

              {isSecurityVisible && (
                <DropdownMenuItem
                  onClick={() => {
                    props.onNavigate?.()
                    void navigate({ to: '/security' })
                  }}
                >
                  <ShieldCheck className='size-4' />
                  {t('Security & Access')}
                </DropdownMenuItem>
              )}

              {isWalletVisible && (
                <DropdownMenuItem
                  onClick={() => {
                    props.onNavigate?.()
                    void navigate({ to: '/my-wallet' })
                  }}
                >
                  <Wallet className='size-4' />
                  {t('Wallet')}
                </DropdownMenuItem>
              )}
            </>
          )}

          {!sidebar && isSuperAdmin && (
            <DropdownMenuItem
              onClick={() => {
                props.onNavigate?.()
                void navigate({
                  to: '/system-settings/site/$section',
                  params: { section: 'system-info' },
                })
              }}
            >
              <Settings className='size-4' />
              {t('System Settings')}
            </DropdownMenuItem>
          )}

          <LanguageSwitcher submenu />
          <DropdownMenuSeparator />
          <DropdownMenuItem variant='destructive' onClick={() => setOpen(true)}>
            <LogOut className='size-4' />
            {t('Sign out')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <SignOutDialog
        open={!!open}
        onOpenChange={setOpen}
        className={sidebar ? 'z-80' : undefined}
        finalFocus={triggerRef}
      />
    </>
  )
}
