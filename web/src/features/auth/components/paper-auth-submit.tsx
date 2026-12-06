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
import { ArrowRight, Loader2 } from 'lucide-react'
import type { ReactNode } from 'react'

import { Button } from '@/components/ui/button'

type PaperAuthSubmitProps = {
  children: ReactNode
  loading: boolean
  disabled?: boolean
}

export function PaperAuthSubmit({
  children,
  loading,
  disabled,
}: PaperAuthSubmitProps) {
  return (
    <Button
      type='submit'
      className='paper-auth-submit'
      disabled={loading || disabled}
      aria-busy={loading}
    >
      {children}
      <span className='paper-auth-arrow' aria-hidden='true'>
        {loading ? (
          <Loader2 className='size-5 animate-spin' />
        ) : (
          <ArrowRight className='size-5' />
        )}
      </span>
    </Button>
  )
}
