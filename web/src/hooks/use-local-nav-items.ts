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
import type { TFunction } from 'i18next'
import {
  Gift,
  Megaphone,
  Receipt,
  ScrollText,
  Sparkles,
  Wallet,
  Users,
} from 'lucide-react'

import type { NavItem, SidebarData } from '@/components/layout/types'
import { LOCAL_CONFIG } from '@/lib/local-config'
import { ROLE } from '@/lib/roles'

// Local-only sidebar entries. Kept in a sibling hook so future merges only
// have to keep the single injectLocalNavItems() call in use-sidebar-data.ts.

function getLocalPersonalItems(t: TFunction): NavItem[] {
  return [
    {
      title: t('Wallet'),
      url: LOCAL_CONFIG.walletRoute,
      icon: Wallet,
    },
    {
      title: t('My Orders'),
      url: '/orders',
      icon: Receipt,
    },
    {
      title: t('Referral Program'),
      url: '/referrals',
      icon: Users,
    },
    {
      title: t('Daily Lottery'),
      url: '/lottery',
      icon: Gift,
    },
  ]
}

function getLocalAdminItems(t: TFunction): NavItem[] {
  return [
    {
      title: t('Order History'),
      url: '/all-orders',
      icon: ScrollText,
    },
    {
      title: t('Lottery Management'),
      url: '/lottery-admin',
      icon: Sparkles,
      requiredRole: ROLE.ADMIN,
    },
  ]
}

// Inserts local items into the matching upstream group; falls back to
// appending a new group if the upstream group is missing.
function injectInto(
  base: SidebarData,
  groupId: string,
  items: NavItem[],
  insertIndex: number
): SidebarData {
  return {
    ...base,
    navGroups: base.navGroups.map((g) => {
      if (g.id !== groupId) return g
      const next = [...g.items]
      next.splice(insertIndex, 0, ...items)
      return { ...g, items: next }
    }),
  }
}

export function injectLocalNavItems(
  base: SidebarData,
  t: TFunction
): SidebarData {
  // Personal: prepend wallet, orders and referrals.
  const personalItems = getLocalPersonalItems(t)
  let next = injectInto(base, 'personal', personalItems, 0)
  // Admin: insert Order History after Channels (index 1).
  next = injectInto(next, 'admin', getLocalAdminItems(t), 1)
  next = injectInto(
    next,
    'admin',
    [
      {
        title: t('Telegram Announcements'),
        url: '/telegram-announcements',
        icon: Megaphone,
        requiredRole: ROLE.SUPER_ADMIN,
      },
    ],
    99
  )
  return next
}
