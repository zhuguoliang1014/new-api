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

// The star and its ticket are square renders in the same coordinate system.
// Only read the images on first contact. Leave the original WebPs visible at rest.
function prepareFur(
  canvas: HTMLCanvasElement,
  body: HTMLImageElement,
  ticket: HTMLImageElement
) {
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  const maskSize = 96
  canvas.width = canvas.height = maskSize
  ctx.drawImage(body, 0, 0, maskSize, maskSize)
  ctx.drawImage(ticket, 0, 0, maskSize, maskSize)
  const mask = ctx.getImageData(0, 0, maskSize, maskSize).data
  const size = body.naturalWidth
  canvas.width = canvas.height = size
  ctx.drawImage(body, 0, 0, size, size)
  const original = ctx.getImageData(0, 0, size, size)
  const radius = Math.ceil(size * 0.145)
  const diameter = radius * 2
  const patch = ctx.createImageData(diameter, diameter)
  // Copy the untouched corners one pixel at a time, including alpha.
  const originalRGBA = new Uint32Array(original.data.buffer)
  const patchRGBA = new Uint32Array(patch.data.buffer)
  let left = 0
  let top = 0

  const restore = () => {
    ctx.putImageData(original, 0, 0, left, top, diameter, diameter)
  }

  const press = (
    x: number,
    y: number,
    depth: number,
    dragX: number,
    dragY: number
  ) => {
    restore()
    left = Math.round(x * size) - radius
    top = Math.round(y * size) - radius
    const source = original.data
    const pixels = patch.data
    const pushX = (x - 0.5) * 0.55 - dragX
    const pushY = (y - 0.5) * 0.55 - dragY
    for (let j = 0; j < diameter; j++) {
      const py = j + top
      if (py < 0 || py >= size) continue
      const dy = j / radius - 1
      for (let i = 0; i < diameter; i++) {
        const px = i + left
        if (px < 0 || px >= size) continue
        const dx = i / radius - 1
        const falloff = 1 - dx * dx - dy * dy
        const dest = j * diameter + i
        if (falloff <= 0) {
          patchRGBA[dest] = originalRGBA[py * size + px]
          continue
        }
        const weight = falloff * falloff * depth
        // Pull fibers inward, brush them along the stroke, then fade to an
        // undisturbed rim. The key light hits the lower wall of the dent.
        const u = px + (dx * 0.35 + pushX) * weight * radius
        const v = py + (dy * 0.35 + pushY) * weight * radius
        const light = 1 + weight * (0.75 * dy + 0.5 * dx - 0.16 * falloff)
        const sx = Math.floor(u)
        const sy = Math.floor(v)
        if (sx < 0 || sy < 0 || sx + 1 >= size || sy + 1 >= size) {
          patchRGBA[dest] = 0
          continue
        }
        const index = (sy * size + sx) * 4
        const out = dest * 4
        // Bilinear interpolation keeps the fine hair stable on a slow stroke.
        const fx = u - sx
        const fy = v - sy
        for (let c = 0; c < 4; c++) {
          const a = index + c
          const b = a + size * 4
          const upper = source[a] + fx * (source[a + 4] - source[a])
          const lower = source[b] + fx * (source[b + 4] - source[b])
          pixels[out + c] =
            (upper + fy * (lower - upper)) * (c === 3 ? 1 : light)
        }
      }
    }
    ctx.putImageData(patch, left, top)
  }

  return {
    hit(x: number, y: number) {
      const index =
        Math.floor(y * maskSize) * maskSize + Math.floor(x * maskSize)
      return x >= 0 && y >= 0 && x < 1 && y < 1 && mask[index * 4 + 3] > 75
    },
    press,
    restore,
  }
}

function spring() {
  let value = 0
  let velocity = 0
  return (target: number, dt: number, impulse = 0) => {
    velocity += impulse
    velocity += ((target - value) * 335 - velocity * 19) * dt
    value += velocity * dt
    if (Math.abs(velocity) < 0.01 && Math.abs(target - value) < 0.001) {
      value = target
      velocity = 0
    }
    return value
  }
}

export function bindPlushTouch(
  plush: HTMLDivElement,
  body: HTMLImageElement,
  ticket: HTMLImageElement,
  canvas: HTMLCanvasElement
) {
  const pressure = spring()
  const wrist = spring()
  let fur: ReturnType<typeof prepareFur> | undefined
  let frame = 0
  let lastTime = 0
  let target = 0
  let impulse = 0
  let x = 0.5
  let y = 0.5
  let aimX = x
  let aimY = y

  function reset() {
    cancelAnimationFrame(frame)
    frame = lastTime = 0
    plush.removeAttribute('data-touching')
    plush.style.removeProperty('--plush-pose')
    plush.style.removeProperty('--ticket-tilt')
    plush.style.removeProperty('--ticket-lift')
    fur?.restore()
  }

  function animate(now: number) {
    frame = 0
    if (!fur) return
    const dt = lastTime ? Math.min((now - lastTime) / 1000, 1 / 30) : 1 / 60
    lastTime = now
    const depth = pressure(target, dt, impulse)
    impulse = 0
    const lag = wrist(depth, dt)
    const follow = 1 - Math.exp(-34 * dt)
    x += (aimX - x) * follow
    y += (aimY - y) * follow
    const settled =
      depth === target &&
      lag === target &&
      Math.hypot(aimX - x, aimY - y) < 0.0005
    if (settled && !target) return reset()

    const tiltX = (x - 0.5) * depth
    const tiltY = (y - 0.5) * depth
    const brush = (delta: number) => Math.max(-0.32, Math.min(0.32, delta * 6))
    fur.press(x, y, depth, brush(aimX - x), brush(aimY - y))
    plush.toggleAttribute('data-touching', true)
    plush.style.setProperty(
      '--plush-pose',
      [
        'perspective(850px)',
        `translate(${-tiltX * 5}%, ${depth * 1.2 - tiltY * 4}%)`,
        `rotateX(${-tiltY * 30}deg) rotateY(${tiltX * 30}deg) rotateZ(${tiltX * 7}deg)`,
        `scale(${1 - depth * 0.036}, ${1 - depth * 0.057})`,
      ].join(' ')
    )
    plush.style.setProperty('--ticket-tilt', `${lag * (x - 0.42) * 9}deg`)
    plush.style.setProperty(
      '--ticket-lift',
      `${(lag - depth) * 3 + lag * (0.5 - y) * 3}%`
    )
    if (!settled) frame = requestAnimationFrame(animate)
    else lastTime = 0
  }

  function release() {
    if (!target) return
    target = 0
    if (!frame) frame = requestAnimationFrame(animate)
  }

  function touch(event: PointerEvent) {
    if (
      event.pointerType !== 'mouse' ||
      !body.naturalWidth ||
      !ticket.naturalWidth
    ) {
      return
    }
    const width = plush.clientWidth
    if (!width) return
    if (fur === undefined) {
      try {
        fur = prepareFur(canvas, body, ticket)
      } catch {
        // A browser may block canvas reads. Keep using the original art.
        fur = null
      }
    }
    const nextX = event.offsetX / width
    const nextY = event.offsetY / width
    if (!fur?.hit(nextX, nextY)) return release()
    aimX = nextX
    aimY = nextY
    if (!frame && !target) {
      x = aimX
      y = aimY
    }
    // Keep a brief tap perceptible even when down and up share one frame.
    if (event.type === 'pointerdown' && event.button === 0) impulse = 8
    target = event.buttons & 1 ? 1 : 0.58
    if (!frame) frame = requestAnimationFrame(animate)
  }

  const controller = new AbortController()
  const options = { signal: controller.signal }
  plush.addEventListener('pointerenter', touch, options)
  plush.addEventListener('pointermove', touch, options)
  plush.addEventListener('pointerdown', touch, options)
  plush.addEventListener('pointerup', touch, options)
  plush.addEventListener('pointerleave', release, options)
  plush.addEventListener('pointercancel', release, options)
  window.addEventListener('blur', release, options)
  return () => {
    controller.abort()
    reset()
    canvas.width = canvas.height = 0
  }
}
