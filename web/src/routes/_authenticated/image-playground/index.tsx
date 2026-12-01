import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { Main } from '@/components/layout'
import { ImagePlayground } from '@/features/image-playground'

export const Route = createFileRoute('/_authenticated/image-playground/')({
  validateSearch: (search: Record<string, unknown>) => ({
    image_result:
      typeof search.image_result === 'string' &&
      /^[a-zA-Z0-9_-]{20,64}$/.test(search.image_result)
        ? search.image_result
        : undefined,
  }),
  component: ImagePlaygroundPage,
})

function ImagePlaygroundPage() {
  const { t } = useTranslation()
  const { image_result } = Route.useSearch()
  return (
    <Main
      className='studio-page-scroll overflow-y-auto p-0'
      aria-label={t('Creative studio')}
    >
      <ImagePlayground recoveryId={image_result} />
    </Main>
  )
}
