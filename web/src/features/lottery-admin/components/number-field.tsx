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
import { useState, useId } from 'react'

import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

// Retain the user's decimal string while editing. Convert amounts only for the draft.
export function NumberField(props: {
  label: string
  value: number
  onChange: (value: number) => void
  decimal?: boolean
  max?: number
  min?: number
  disabled?: boolean
}) {
  const id = useId()
  const [input, setInput] = useState<string | null>(null)
  const [error, setError] = useState('')
  return (
    <div className='min-w-0 space-y-2'>
      <Label htmlFor={id}>{props.label}</Label>
      <Input
        type='number'
        id={id}
        min={props.min ?? 0}
        disabled={props.disabled}
        required
        max={props.max}
        step={props.decimal ? 'any' : 1}
        value={input ?? props.value}
        onChange={(e) => {
          setInput(e.target.value)
          setError(e.target.validationMessage)
          if (e.target.validity.valid) props.onChange(e.target.valueAsNumber)
        }}
        onBlur={(e) => {
          if (e.target.validity.valid) setInput(null)
        }}
        aria-invalid={!!error}
        aria-describedby={error ? `${id}-error` : undefined}
      />
      {error && (
        <p id={`${id}-error`} role='alert' className='text-destructive text-xs'>
          {error}
        </p>
      )}
    </div>
  )
}
