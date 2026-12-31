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
import { render } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { LuckySky } from '../components/lucky-sky'

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

function mountStar(reducedMotion = false) {
  vi.useFakeTimers({
    toFake: ['requestAnimationFrame', 'cancelAnimationFrame'],
  })
  const preference = window.matchMedia('(prefers-reduced-motion: reduce)')
  vi.spyOn(window, 'matchMedia').mockReturnValue({
    ...preference,
    matches: reducedMotion,
  })
  const { container, rerender, unmount } = render(
    <LuckySky isDrawing={false} />
  )
  const star = container.querySelector<HTMLDivElement>('.lottery-mascot')
  const canvas = container.querySelector('canvas')
  if (!star || !canvas) throw new Error('Missing mascot')
  Object.defineProperty(star, 'clientWidth', { value: 100 })
  for (const image of star.querySelectorAll('img')) {
    Object.defineProperty(image, 'naturalWidth', { value: 100 })
  }

  // A flat swatch with a transparent top edge. Only the contact
  // patch should change color, and its alpha should remain intact.
  const putImageData = vi.fn()
  const getContext = vi.spyOn(canvas, 'getContext').mockReturnValue({
    drawImage: vi.fn(),
    getImageData: (_x: number, _y: number, size: number) => {
      const data = new Uint8ClampedArray(size * size * 4).fill(160)
      data.fill(0, 0, size * 4 * 10)
      return { data }
    },
    createImageData: (size: number) => ({
      width: size,
      data: new Uint8ClampedArray(size * size * 4),
    }),
    putImageData,
  } as unknown as CanvasRenderingContext2D)

  const point = (type: string, x = 50, y = 50, pointerType = 'mouse') => {
    const event = new PointerEvent(type, {
      pointerType,
      buttons: type === 'pointerdown' ? 1 : 0,
    })
    Object.defineProperties(event, {
      offsetX: { value: x },
      offsetY: { value: y },
    })
    star.dispatchEvent(event)
  }
  return { star, canvas, point, putImageData, getContext, rerender, unmount }
}

describe('Lottery plush touch', () => {
  it('responds only over the silhouette, deepens on press and settles after leaving', () => {
    const { star, point, putImageData } = mountStar()
    point('pointermove', 4, 4)
    vi.advanceTimersByTime(100)
    expect(putImageData).not.toHaveBeenCalled()
    point('pointermove')
    vi.advanceTimersByTime(1400)
    expect(star).toHaveAttribute('data-touching')
    expect(vi.getTimerCount()).toBe(0)
    const patch: ImageData = putImageData.mock.lastCall?.[0]
    const center = ((patch.width / 2) * patch.width + patch.width / 2) * 4
    const hover = patch.data[center]
    expect(hover).toBeLessThan(160)
    expect(patch.data[center + 3]).toBe(160)
    expect(patch.data[0]).toBe(160)
    point('pointerdown')
    vi.advanceTimersByTime(1100)
    expect(patch.data[center]).toBeLessThan(hover)
    point('pointerup')
    vi.advanceTimersByTime(1100)
    expect(patch.data[center]).toBe(hover)
    point('pointerleave')
    vi.advanceTimersByTime(50)
    expect(star).toHaveAttribute('data-touching')
    vi.advanceTimersByTime(1400)
    expect(star).not.toHaveAttribute('data-touching')
    expect(star.style.cssText).toBe('')
    expect(vi.getTimerCount()).toBe(0)
  })

  it('responds to a quick tap between frames and releases over a blank area', () => {
    const { star, point, putImageData } = mountStar()
    point('pointermove')
    vi.advanceTimersByTime(1200)
    const patch: ImageData = putImageData.mock.lastCall?.[0]
    const hover = new Uint8ClampedArray(patch.data)
    point('pointerdown')
    point('pointerup')
    vi.advanceTimersByTime(65)
    expect(patch.data).not.toEqual(hover)
    point('pointermove', 3, 5)
    vi.advanceTimersByTime(1400)
    expect(star).not.toHaveAttribute('data-touching')
  })

  it('cancels the stroke during a draw, then allows another after the draw', () => {
    const { star, canvas, point, rerender, unmount } = mountStar()
    point('pointermove', 30)
    vi.advanceTimersByTime(90)
    expect(star).toHaveAttribute('data-touching')
    rerender(<LuckySky isDrawing />)
    point('pointermove')
    vi.advanceTimersByTime(90)
    expect(star).not.toHaveAttribute('data-touching')
    expect(canvas.width).toBe(0)
    rerender(<LuckySky isDrawing={false} />)
    point('pointermove', 70)
    vi.advanceTimersByTime(90)
    expect(star).toHaveAttribute('data-touching')
    unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('leaves the artwork untouched when reduced motion is turned on', () => {
    const { point, getContext } = mountStar(true)
    point('pointermove')
    expect(getContext).not.toHaveBeenCalled()
  })

  it('ignores touch scrolling and falls back to the images when canvas is unavailable', () => {
    const { point, star, getContext } = mountStar()
    point('pointermove', 50, 50, 'touch')
    expect(getContext).not.toHaveBeenCalled()
    getContext.mockReturnValue(null)
    point('pointermove')
    vi.advanceTimersByTime(90)
    expect(star).not.toHaveAttribute('data-touching')
    expect(vi.getTimerCount()).toBe(0)
  })
})
