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
// The strip contains 32 camera views, starting in profile looking left. Turn
// a little towards the viewer on the two long horizontal stretches.
const headings = [2, 8, 14, 24, 34]

export function poolLap(width: number, height: number) {
  const radius = Math.min(width * 0.12, height * 0.42, 84)
  const corners = [
    [radius, radius],
    [radius, height - radius],
    [width - radius, height - radius],
    [width - radius, radius],
  ]
  const start = width * 0.8
  const points = [{ x: start, y: 0, angle: 0, frame: headings[0] }]
  corners.forEach(([cx, cy], corner) => {
    for (let step = 0; step <= 8; step++) {
      const t = step / 8
      const angle = (corner + t) * (Math.PI / 2)
      points.push({
        x: cx - radius * Math.sin(angle),
        y: cy - radius * Math.cos(angle),
        angle,
        frame:
          Math.round(headings[corner] * (1 - t) + headings[corner + 1] * t) %
          32,
      })
    }
  })
  points.push({ ...points[0], angle: Math.PI * 2 })

  // Allocate time by distance so a tall, many-row pool doesn't speed up on the sides.
  let length = 0
  const distances = points.map(({ x, y }, i) => {
    const prev = points[i - 1]
    if (prev) length += Math.hypot(x - prev.x, y - prev.y)
    return length
  })
  const speed = Math.min(88, Math.max(48, width * 0.09))
  return {
    duration: (length / speed) * 1000,
    frames: points.map((point, i) => ({
      ...point,
      offset: distances[i] / length,
    })),
  }
}
