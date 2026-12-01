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
  Bold,
  Heading2,
  ImagePlus,
  Italic,
  Link,
  List,
  Quote,
} from 'lucide-react'
import { useCallback, useRef, useState, type ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'

import { RichContent } from '@/components/rich-content'
import { Button } from '@/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'

type AnnouncementEditorProps = Omit<
  ComponentProps<typeof Textarea>,
  'value' | 'onChange'
> & {
  value: string
  onChange: (value: string) => void
}

// Reuse the shared rich renderer so the preview matches the published notice.
export function AnnouncementEditor(props: AnnouncementEditorProps) {
  const { t } = useTranslation()
  const [mode, setMode] = useState('write')
  const textarea = useRef<HTMLTextAreaElement>(null)
  const forwardedRef = props.ref
  const setTextareaRef = useCallback(
    (element: HTMLTextAreaElement | null) => {
      textarea.current = element
      if (typeof forwardedRef === 'function') return forwardedRef(element)
      if (forwardedRef) forwardedRef.current = element
    },
    [forwardedRef]
  )
  const insert = (before: string, after = '', placeholder = t('Text')) => {
    const element = textarea.current
    if (!element) return
    const start = element.selectionStart
    const end = element.selectionEnd
    const selected = props.value.slice(start, end) || placeholder
    props.onChange(
      props.value.slice(0, start) +
        before +
        selected +
        after +
        props.value.slice(end)
    )
    requestAnimationFrame(() => {
      element.focus()
      element.setSelectionRange(
        start + before.length,
        start + before.length + selected.length
      )
    })
  }
  const tools = [
    { label: t('Heading'), icon: Heading2, before: '\n## ', after: '\n' },
    { label: t('Bold'), icon: Bold, before: '**', after: '**' },
    { label: t('Italic'), icon: Italic, before: '*', after: '*' },
    { label: t('Bullet list'), icon: List, before: '\n- ', after: '\n' },
    { label: t('Quote'), icon: Quote, before: '\n> ', after: '\n' },
    {
      label: t('Insert link'),
      icon: Link,
      before: '[',
      after: '](https://example.com)',
    },
    {
      label: t('Insert image'),
      icon: ImagePlus,
      before: '![',
      after: '](https://example.com/image.png)',
    },
  ]
  return (
    <div className='overflow-hidden rounded-xl border'>
      <div className='bg-muted/40 flex flex-wrap items-center justify-between gap-2 border-b p-2'>
        <div
          className='flex flex-wrap gap-1'
          role='toolbar'
          aria-label={t('Text formatting')}
        >
          {tools.map((tool) => (
            <Button
              key={tool.label}
              type='button'
              variant='ghost'
              size='icon-sm'
              disabled={props.disabled || mode !== 'write'}
              title={tool.label}
              aria-label={tool.label}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => insert(tool.before, tool.after)}
            >
              <tool.icon className='size-4' />
            </Button>
          ))}
        </div>
        <Tabs value={mode} onValueChange={setMode}>
          <TabsList>
            <TabsTrigger value='write'>{t('Write')}</TabsTrigger>
            <TabsTrigger value='preview'>{t('Preview')}</TabsTrigger>
          </TabsList>
        </Tabs>
      </div>
      {mode === 'write' ? (
        <Textarea
          {...props}
          ref={setTextareaRef}
          value={props.value}
          onChange={(event) => props.onChange(event.target.value)}
          rows={10}
          className='min-h-52 rounded-none border-0 shadow-none'
        />
      ) : (
        <div className='min-h-52 p-4' role='region' aria-label={t('Preview')}>
          <RichContent
            breaks
            content={props.value || t('Nothing to preview yet')}
          />
        </div>
      )}
      <p className='text-muted-foreground border-t px-3 py-2 text-xs'>
        {t(
          'Supports headings, bold text, lists, images, links, Markdown and HTML. Up to 20,000 characters.'
        )}
      </p>
    </div>
  )
}
