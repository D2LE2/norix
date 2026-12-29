import { useEffect, useRef } from 'react'

type Color = [number, number, number]
const mix = (a: Color, b: Color, part: number) => a.map((value, i) => value + (b[i] - value) * part) as Color
const rgb = (color: Color, opacity = 1) => `rgb(${color.map(Math.round).join(' ')} / ${opacity})`

/** The same numbers every time, so the valley is always the same one. */
function numbers(seed: number) {
  return () => (seed = (seed * 16807) % 2147483647) / 2147483647
}

/** Six ranges, one in front of the other; the near ones have trees. Nothing is downloaded (#733). */
function draw(canvas: HTMLCanvasElement, day: boolean) {
  const width = (canvas.width = innerWidth), height = (canvas.height = innerHeight)
  const x = canvas.getContext('2d')
  if (!x || !width || !height) return
  const high: Color = day ? [120, 172, 160] : [11, 32, 34], low: Color = day ? [240, 240, 212] : [112, 150, 122]
  const sun: Color = day ? [255, 252, 226] : [214, 232, 190], dark: Color = day ? [32, 78, 56] : [6, 18, 13]
  const sunX = width * 0.72, sunY = height * 0.24, unit = Math.min(width, height)

  const sky = x.createLinearGradient(0, 0, 0, height * 0.62)
  sky.addColorStop(0, rgb(high))
  sky.addColorStop(1, rgb(low))
  x.fillStyle = sky
  x.fillRect(0, 0, width, height)
  const shine = (y: number, radius: number, opacity: number) => {
    const glow = x.createRadialGradient(sunX, y, 0, sunX, y, radius)
    glow.addColorStop(0, rgb(sun, opacity))
    glow.addColorStop(0.35, rgb(sun, opacity * 0.34))
    glow.addColorStop(1, rgb(sun, 0))
    x.fillStyle = glow
    x.fillRect(0, 0, width, height)
  }
  shine(sunY, unit * 0.9, 0.8)
  x.fillStyle = rgb(mix(sun, [255, 255, 255], 0.4))
  x.beginPath()
  x.arc(sunX, sunY, unit * 0.035, 0, 7)
  x.fill()

  for (let range = 0; range < 6; range++) {
    const next = numbers(97 + range * 131)
    const phases = Array.from({ length: 6 }, () => next() * 7)
    const base = height * (0.44 + range * 0.085), tall = height * (0.09 - range * 0.008)
    const wide = Math.max(1, width / height) * 0.8, tree = height * (0.006 + Math.max(0, range - 3) * 0.012)
    const ridge = (at: number) => base - tall * 0.62 * phases.reduce((sum, phase, i) => sum + Math.sin((at / width) * wide * (2.6 + range * 0.5) * 1.9 ** i + phase) / 1.75 ** i, 0)
    x.beginPath()
    x.moveTo(0, height)
    x.lineTo(0, ridge(0))
    if (range < 3) for (let at = 0; at <= width; at += 3) x.lineTo(at, ridge(at))
    else for (let at = -tree; at < width + tree;) {
      const up = tree * (1.6 + next() * 2.2), half = tree * (0.42 + next() * 0.2), foot = ridge(at) + tree * 0.4
      for (let i = 0; i < 5; i++) {
        x.lineTo(at - half * (1 - i / 5), foot - (up * i) / 5)
        x.lineTo(at - half * (1 - (i + 1) / 5) * 0.62, foot - (up * (i + 0.75)) / 5)
      }
      x.lineTo(at, foot - up)
      for (let i = 4; i >= 0; i--) {
        x.lineTo(at + half * (1 - (i + 1) / 5) * 0.62, foot - (up * (i + 0.75)) / 5)
        x.lineTo(at + half * (1 - i / 5), foot - (up * i) / 5)
      }
      at += half * (1 + next() * 0.9)
    }
    x.lineTo(width, height)
    x.closePath()
    const color = mix(mix(low, high, 0.4), dark, 0.16 + range * 0.165)
    const mist = x.createLinearGradient(0, base - tall, 0, base + height * 0.16)
    mist.addColorStop(0, rgb(color))
    mist.addColorStop(1, rgb(mix(color, low, 0.3 - range * 0.05)))
    x.fillStyle = mist
    x.fill()
    if (range < 4) shine(base, unit * 0.8, 0.12 - range * 0.02)
  }
}

export function Valley() {
  const canvas = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const root = document.documentElement
    let frame = 0
    const paint = () => {
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(() => canvas.current && draw(canvas.current, !root.classList.contains('dark')))
    }
    paint()
    window.addEventListener('resize', paint)
    const theme = new MutationObserver(paint)
    theme.observe(root, { attributes: true, attributeFilter: ['class'] })
    return () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('resize', paint)
      theme.disconnect()
    }
  }, [])
  return <canvas ref={canvas} className="fixed inset-0 -z-10 h-full w-full" aria-hidden />
}
