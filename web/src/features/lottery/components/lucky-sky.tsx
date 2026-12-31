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

import mascot from '../assets/lucky-star.webp'
import ticket from '../assets/lucky-ticket.webp'
import spark from '../assets/spark.webp'
import star from '../assets/yellow-star.webp'
import { bindPlushTouch } from '../lib/plush-touch'

// Hand-lettered Lucky Day mark. The localized title is rendered as text below it.
export function LuckySignature() {
  return (
    <svg
      className='lottery-signature'
      viewBox='0 0 252 79'
      fill='none'
      aria-hidden='true'
    >
      <g
        stroke='currentColor'
        strokeWidth='4.7'
        strokeLinecap='round'
        strokeLinejoin='round'
      >
        <path d='M7 28C9 14 44 -2 38 14C33 28 12 57 7 48C2 39 31 50 41 46' />
        <path d='M53 30C38 52 51 52 65 28C51 57 73 38 77 34M88 28C83 21 64 48 80 44C94 41 111 19 110 12C108 5 96 31 90 45M95 39C106 27 120 19 103 34L97 37C101 46 112 43 124 24C110 47 123 45 136 23C131 39 111 70 107 58C105 51 126 40 139 36' />
        <path
          transform='translate(3 0)'
          d='M165 18L146 48M150 24C165 -2 205 2 183 24C173 34 156 42 150 42M200 26C195 17 177 44 187 41C193 40 198 31 202 25C191 46 201 42 216 24C203 45 214 44 228 22C222 40 205 68 199 58C195 51 218 39 230 34M236 31L246 10M232 41L231 42'
        />
        <path
          strokeWidth='3.3'
          d='M29 63C70 52 96 50 107 50M122 52C151 48 175 48 192 48M51 70C74 62 88 60 98 59'
        />
      </g>
    </svg>
  )
}

export function LuckySky(props: { isDrawing: boolean }) {
  const plush = useRef<HTMLDivElement>(null)
  const body = useRef<HTMLImageElement>(null)
  const ticketArt = useRef<HTMLImageElement>(null)
  const fur = useRef<HTMLCanvasElement>(null)
  const reducedMotion = useMediaQuery('(prefers-reduced-motion: reduce)')

  useEffect(() => {
    if (props.isDrawing || reducedMotion) return
    if (!plush.current || !body.current || !ticketArt.current || !fur.current) {
      return
    }
    return bindPlushTouch(
      plush.current,
      body.current,
      ticketArt.current,
      fur.current
    )
  }, [props.isDrawing, reducedMotion])

  return (
    <div className='lottery-sky' aria-hidden='true'>
      <div className='lottery-orbit' />
      <img className='lottery-star-small' alt='' src={star} />
      <img className='lottery-spark' alt='' src={spark} />
      <div className='lottery-mascot' ref={plush}>
        <div className='lottery-squeeze'>
          <img
            ref={body}
            className='lottery-plush'
            src={mascot}
            alt=''
            fetchPriority='high'
          />
          <canvas className='lottery-fur' ref={fur} width={0} height={0} />
          <img
            ref={ticketArt}
            className='lottery-ticket'
            src={ticket}
            alt=''
            fetchPriority='high'
          />
        </div>
      </div>
      <img className='lottery-star-large' alt='' src={star} />
    </div>
  )
}
