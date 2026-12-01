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

import { useEffect } from 'react'

import { useAuthStore } from '@/stores/auth-store'

import { CreativeWorkspace } from './components/creative-workspace'
import { StudioComposer } from './components/studio-composer'
import { StudioGallery } from './components/studio-gallery'
import { useImageStudio } from './hooks/use-image-studio'
import { useImagePlaygroundStore } from './store'

import '@/styles/image-studio.css'
import '@/styles/fashion-studio.css'

export function ImagePlayground(props: { recoveryId?: string }) {
  const scope = useAuthStore((state) => state.auth.session?.sid)
  return <CreativeWorkspace key={scope} recoveryId={props.recoveryId} />
}

export function QuickImageStudio() {
  useEffect(() => {
    useImagePlaygroundStore.setState({ creativeContext: undefined })
  }, [])
  const studio = useImageStudio()
  return (
    <div className='image-studio'>
      <div className='studio-workspace'>
        <StudioComposer
          refining={studio.refining}
          onRefine={studio.refine}
          onGenerate={studio.generate}
        />
        <StudioGallery />
      </div>
    </div>
  )
}
