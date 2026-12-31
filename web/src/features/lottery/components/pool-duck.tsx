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
import { useEffect, useRef } from 'react'

import { useMediaQuery } from '@/hooks/use-media-query'

import { poolLap } from '../lib/pool-lap'

export function PoolDuck() {
  const lane = useRef<HTMLDivElement>(null)
  const swimmer = useRef<HTMLSpanElement>(null)
  const duck = useRef<HTMLSpanElement>(null)
  const wake = useRef<HTMLSpanElement>(null)
  const reducedMotion = useMediaQuery('(prefers-reduced-motion: reduce)')

  useEffect(() => {
    const track = lane.current
    const body = swimmer.current
    const art = duck.current
    const trail = wake.current
    if (
      reducedMotion ||
      !track ||
      !body?.animate ||
      !art ||
      !trail ||
      typeof ResizeObserver === 'undefined'
    ) {
      return
    }

    let animations: Animation[] = []
    const resize = new ResizeObserver(([entry]) => {
      const { width, height } = entry.contentRect
      const progress = animations[0]?.effect?.getComputedTiming().progress ?? 0
      animations.forEach((animation) => animation.cancel())
      if (!width || !height) return
      const { duration, frames } = poolLap(width, height)
      const timing = {
        duration,
        iterations: Infinity,
        iterationStart: progress,
      }
      animations = [
        body.animate(
          frames.map(({ x, y, offset }) => ({
            offset,
            transform: `translate(${x - frames[0].x}px, ${y}px)`,
          })),
          timing
        ),
        art.animate(
          frames.map(({ frame, offset }) => ({
            offset,
            backgroundPosition: `${(frame / 31) * 100}% 0%`,
            easing: 'step-end',
          })),
          timing
        ),
        trail.animate(
          frames.map(({ angle, offset }) => ({
            offset,
            transform: `scaleY(0.62) rotate(${-angle}rad)`,
          })),
          timing
        ),
      ]
    })
    resize.observe(track)
    return () => {
      resize.disconnect()
      animations.forEach((animation) => animation.cancel())
    }
  }, [reducedMotion])

  return (
    <div className='lottery-swim-lane' aria-hidden='true' ref={lane}>
      <span className='lottery-swimmer' ref={swimmer}>
        <span className='lottery-wake' ref={wake} />
        <span className='lottery-duck' ref={duck} />
      </span>
    </div>
  )
}
