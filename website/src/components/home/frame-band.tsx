import * as React from "react"

import { useT } from "@/lib/i18n"

// The band under the hero: a window of native UI as MyGo makes it. Flexbox
// lays out its elements, which then paint; the window idles, drawing
// nothing; a click changes the count, and only the text that changed is
// drawn again. On a loop, on a canvas, only while it is on screen; a reader
// who asked for less motion gets the window as it ends, still.

/** The loop, in seconds. */
const loop = 10
/** When the pointer clicks Increment. */
const clicks = [4.6, 5.4, 6.2]
/** The window, in its own pixels, and the room below it for the legend. */
const win = { w: 520, h: 300, bar: 28 }
const legendRoom = 56

interface Box {
  x: number
  y: number
  w: number
  h: number
}

// Where layout puts each element, in the window.
const column: Box = { x: 16, y: 44, w: 488, h: 240 }
const text: Box = { x: 205, y: 90, w: 110, h: 76 }
const button: Box = { x: 196, y: 186, w: 128, h: 36 }

const clamp01 = (x: number) => Math.min(1, Math.max(0, x))
const progress = (t: number, a: number, b: number) => clamp01((t - a) / (b - a))
const easeOut = (x: number) => 1 - (1 - x) ** 3
const easeInOut = (x: number) => (x < 0.5 ? 4 * x ** 3 : 1 - (-2 * x + 2) ** 3 / 2)
const lerp = (a: number, b: number, x: number) => a + (b - a) * x

/** A box grown from the column's center to where layout puts it, by x. */
function grow(to: Box, x: number): Box {
  const cx = column.x + column.w / 2
  const cy = column.y + column.h / 2
  return { x: lerp(cx, to.x, x), y: lerp(cy, to.y, x), w: to.w * x, h: to.h * x }
}

/** Whether MyGo draws at t: while it lays out and paints, and just after each click. */
function drawing(t: number) {
  return t < 2.4 || clicks.some((c) => t >= c && t < c + 0.7) || t >= 9.2
}

function draw(ctx: CanvasRenderingContext2D, width: number, height: number, t: number, color: (name: string) => string) {
  ctx.clearRect(0, 0, width, height)
  const s = Math.min(1.15, (width - 32) / win.w, (height - legendRoom - 24) / win.h)
  const ox = (width - win.w * s) / 2
  const oy = (height - legendRoom - win.h * s) / 2 + 4
  ctx.save()
  ctx.translate(ox, oy)
  ctx.scale(s, s)

  // The window, always there: its frame, title bar and lights.
  ctx.save()
  ctx.shadowColor = "rgb(0 0 0 / 0.22)"
  ctx.shadowBlur = 28
  ctx.shadowOffsetY = 10
  ctx.fillStyle = color("--win-bg")
  ctx.beginPath()
  ctx.roundRect(0, 0, win.w, win.h, 10)
  ctx.fill()
  ctx.restore()
  ctx.save()
  ctx.beginPath()
  ctx.roundRect(0, 0, win.w, win.h, 10)
  ctx.clip()
  ctx.fillStyle = color("--win-bar")
  ctx.fillRect(0, 0, win.w, win.bar)
  ctx.fillStyle = color("--win-border")
  ctx.fillRect(0, win.bar, win.w, 1)
  lights.forEach((light, i) => trafficLight(ctx, 16.5 + i * 22, win.bar / 2, light))
  ctx.fillStyle = color("--win-muted")
  ctx.font = "600 12px 'Geist Variable', ui-sans-serif, system-ui, sans-serif"
  ctx.textAlign = "center"
  ctx.textBaseline = "middle"
  ctx.fillText("Counter", win.w / 2, win.bar / 2 + 0.5)

  // What fades out at the end of the loop, and in again at its start.
  ctx.globalAlpha = 1 - progress(t, 9.3, 9.9)
  const count = clicks.filter((c) => t >= c).length

  // Paint: the button fills from left to right, then the texts appear.
  const fill = easeOut(progress(t, 1.3, 1.8))
  if (fill > 0) {
    const pressed = clicks.some((c) => t >= c && t < c + 0.14)
    ctx.save()
    ctx.beginPath()
    ctx.rect(button.x, button.y, button.w * fill, button.h)
    ctx.clip()
    ctx.fillStyle = color(pressed ? "--win-accent-pressed" : "--win-accent")
    ctx.beginPath()
    ctx.roundRect(button.x, button.y, button.w, button.h, 8)
    ctx.fill()
    ctx.restore()
  }
  const label = "Increment"
  const shown = Math.floor(label.length * progress(t, 1.6, 2.1))
  if (shown > 0) {
    ctx.fillStyle = color("--win-accent-text")
    ctx.font = "500 14px 'Geist Variable', ui-sans-serif, system-ui, sans-serif"
    ctx.textAlign = "left"
    const full = ctx.measureText(label).width
    ctx.fillText(label.slice(0, shown), button.x + (button.w - full) / 2, button.y + button.h / 2 + 0.5)
  }
  const number = progress(t, 1.5, 1.9)
  if (number > 0) {
    ctx.save()
    ctx.globalAlpha *= number
    ctx.fillStyle = color("--win-text")
    ctx.font = "600 56px 'Geist Variable', ui-sans-serif, system-ui, sans-serif"
    ctx.textAlign = "center"
    ctx.fillText(String(count), text.x + text.w / 2, text.y + text.h / 2 + 3)
    ctx.restore()
  }

  // Layout: dashed boxes grow into place, named for their elements, and
  // fade once the window has painted.
  const outlines = Math.min(progress(t, 0, 0.3), 1 - progress(t, 1.9, 2.6))
  if (outlines > 0) {
    ctx.save()
    ctx.globalAlpha *= outlines
    const boxes: [string, Box][] = [
      ["Column", grow(column, easeOut(progress(t, 0, 0.5)))],
      ["Text", grow(text, easeOut(progress(t, 0.3, 1.0)))],
      ["Button", grow(button, easeOut(progress(t, 0.45, 1.15)))],
    ]
    for (const [name, b] of boxes) outline(ctx, b, name, color("--win-layout"))
    ctx.restore()
  }

  // Redraw: each click damages only the count, which flashes as it is
  // drawn again.
  for (const c of clicks) {
    const a = 1 - progress(t, c, c + 0.8)
    if (t < c || a <= 0) continue
    const d = { x: text.x - 6, y: text.y - 6, w: text.w + 12, h: text.h + 12 }
    ctx.save()
    ctx.globalAlpha *= a
    ctx.fillStyle = color("--win-damage-fill")
    ctx.fillRect(d.x, d.y, d.w, d.h)
    outline(ctx, d, "redraw", color("--win-damage"))
    ctx.restore()
  }

  // The pointer: in to the button, a click at each of clicks, then away.
  const enter = easeInOut(progress(t, 3.4, 4.4))
  const leave = easeInOut(progress(t, 6.7, 7.6))
  const target = { x: button.x + button.w * 0.62, y: button.y + button.h * 0.6 }
  let px = lerp(lerp(win.w + 40, target.x, enter), 420, leave)
  let py = lerp(lerp(win.h + 30, target.y, enter), 262, leave)
  if (clicks.some((c) => t >= c && t < c + 0.14)) {
    px += 0.5
    py += 1
  }
  if (t > 3.3 && t < 9.9) pointer(ctx, px, py)
  ctx.restore()
  ctx.restore()
}

/** macOS 26's lights, as the docs' previews show them (.ui-preview-lights): their top, bottom, rim and glow. */
const lights = [
  ["#f87669", "#ee8e87", "#c1342b", "rgb(238 142 135 / 0.45)"],
  ["#f5bc40", "#f8d455", "#c48a1c", "rgb(248 212 85 / 0.45)"],
  ["#5fcc36", "#97d77e", "#1f6a20", "rgb(151 215 126 / 0.45)"],
] as const

/** A light 13 pixels across, centered at x, y: lighter toward its bottom, in a rim darker at the sides, with a faint glow below. */
function trafficLight(ctx: CanvasRenderingContext2D, x: number, y: number, [top, bottom, rim, glow]: (typeof lights)[number]) {
  const r = 6.5
  ctx.save()
  const gradient = ctx.createLinearGradient(0, y - r, 0, y + r)
  gradient.addColorStop(0, top)
  gradient.addColorStop(1, bottom)
  ctx.shadowColor = glow
  ctx.shadowBlur = 1.5
  ctx.shadowOffsetY = 0.5
  ctx.fillStyle = gradient
  ctx.beginPath()
  ctx.arc(x, y, r, 0, Math.PI * 2)
  ctx.fill()
  ctx.shadowColor = "transparent"
  const sides = ctx.createLinearGradient(x - r, 0, x + r, 0)
  sides.addColorStop(0, rim)
  sides.addColorStop(0.5, `${rim}33`) // 20%
  sides.addColorStop(1, rim)
  ctx.strokeStyle = sides
  ctx.lineWidth = 0.5
  ctx.beginPath()
  ctx.arc(x, y, r - 0.25, 0, Math.PI * 2)
  ctx.stroke()
  ctx.restore()
}

/** A dashed box with its name above its top left corner. */
function outline(ctx: CanvasRenderingContext2D, b: Box, name: string, color: string) {
  if (b.w < 1 || b.h < 1) return
  ctx.strokeStyle = color
  ctx.lineWidth = 1
  ctx.setLineDash([4, 3])
  ctx.strokeRect(Math.round(b.x) + 0.5, Math.round(b.y) + 0.5, Math.round(b.w), Math.round(b.h))
  ctx.setLineDash([])
  ctx.fillStyle = color
  ctx.font = "500 10px 'Geist Mono Variable', ui-monospace, monospace"
  ctx.textAlign = "left"
  ctx.textBaseline = "bottom"
  ctx.fillText(name, Math.round(b.x), Math.round(b.y) - 3)
  ctx.textBaseline = "middle"
}

/** The system's arrow, its tip at x, y. */
function pointer(ctx: CanvasRenderingContext2D, x: number, y: number) {
  ctx.save()
  ctx.translate(x, y)
  ctx.beginPath()
  ctx.moveTo(0, 0)
  ctx.lineTo(0, 17)
  ctx.lineTo(4.2, 13)
  ctx.lineTo(7.2, 19.5)
  ctx.lineTo(10, 18.2)
  ctx.lineTo(7.1, 11.9)
  ctx.lineTo(12.6, 11.9)
  ctx.closePath()
  ctx.fillStyle = "#000"
  ctx.strokeStyle = "#fff"
  ctx.lineWidth = 1.4
  ctx.lineJoin = "round"
  ctx.stroke()
  ctx.fill()
  ctx.restore()
}

function mount(canvas: HTMLCanvasElement, onStatus: (drawing: boolean) => void) {
  const ctx = canvas.getContext("2d")
  if (!ctx) return () => {}
  const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches
  let width = 0
  let height = 0
  let t = reduced ? 8 : 0 // still: the window as it ends, idle
  let last = 0
  let frame = 0
  let visible = false
  let status: boolean | undefined

  function render() {
    const style = getComputedStyle(canvas)
    draw(ctx!, width, height, t, (name) => style.getPropertyValue(name).trim())
    const now = drawing(t) && !reduced
    if (now !== status) onStatus((status = now))
  }

  function resize() {
    const dpr = Math.min(devicePixelRatio, 2)
    width = canvas.clientWidth
    height = canvas.clientHeight
    canvas.width = Math.round(width * dpr)
    canvas.height = Math.round(height * dpr)
    ctx!.setTransform(dpr, 0, 0, dpr, 0, 0)
    render()
  }

  function tick(time: number) {
    frame = 0
    if (last) t = (t + Math.min(time - last, 100) / 1000) % loop
    last = time
    render()
    if (visible) frame = requestAnimationFrame(tick)
  }

  const resizeObserver = new ResizeObserver(resize)
  resizeObserver.observe(canvas)
  const visibility = new IntersectionObserver(([entry]) => {
    visible = !!entry?.isIntersecting && !reduced
    if (visible && !frame) {
      last = 0
      frame = requestAnimationFrame(tick)
    }
  })
  visibility.observe(canvas)
  // Redraw in the colors of the other theme, and once the fonts load.
  const theme = new MutationObserver(render)
  theme.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] })
  void document.fonts?.ready.then(render)

  return () => {
    cancelAnimationFrame(frame)
    resizeObserver.disconnect()
    visibility.disconnect()
    theme.disconnect()
  }
}

const legend = [
  { label: "layout", swatch: <span className="h-2.5 w-4 border border-dashed border-(--band-text)" /> },
  { label: "paint", swatch: <span className="h-2.5 w-4 bg-(--band-paint)" /> },
  { label: "redraw", swatch: <span className="h-2.5 w-4 border border-dashed border-(--win-damage) bg-(--win-damage-fill)" /> },
]

export function FrameBand() {
  const t = useT()
  const canvas = React.useRef<HTMLCanvasElement>(null)
  const [busy, setBusy] = React.useState(false)
  // An id fit for url(#…).
  const noise = `noise-${React.useId().replace(/[^\w-]/g, "")}`

  React.useEffect(() => (canvas.current ? mount(canvas.current, setBusy) : undefined), [])

  return (
    <div aria-hidden className="frame-band relative isolate aspect-[4/3] w-full overflow-hidden border-t select-none sm:aspect-[2/1] lg:aspect-[1152/480]">
      {/* Grain, as on paper. */}
      <svg className="pointer-events-none absolute inset-0 size-full opacity-30 mix-blend-overlay" preserveAspectRatio="none">
        <filter id={noise}>
          <feTurbulence type="turbulence" baseFrequency="1" numOctaves={1} stitchTiles="stitch" />
          <feColorMatrix type="matrix" values="0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0.8 0" />
        </filter>
        <rect width="100%" height="100%" filter={`url(#${noise})`} />
      </svg>
      <canvas ref={canvas} className="absolute inset-0 size-full" />
      <div className="absolute inset-x-0 bottom-0 flex items-center justify-between gap-5 px-4 pb-5 text-xs leading-4 font-medium text-(--band-text) sm:px-10">
        <ul className="flex items-center gap-5">
          {legend.map((item) => (
            <li key={item.label} className="flex items-center gap-2">
              {item.swatch}
              {t(item.label)}
            </li>
          ))}
        </ul>
        <p className="flex items-center gap-2 font-mono text-[11px] max-sm:hidden">
          <span className={busy ? "size-1.5 rounded-full bg-(--win-damage)" : "size-1.5 rounded-full border border-(--band-text)"} />
          {busy ? t("drawing") : t("idle, no frames drawn")}
        </p>
      </div>
    </div>
  )
}
