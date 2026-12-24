import { ref, watch } from 'vue'
import type { SessionAvatar } from '@/plugins/api/transport/apiTypes'
import { silhouettes } from './sessionAvatar'

// The paths use different curve types, starting points and winding directions.
// Walk each outline clockwise from the top centre so the face never folds over.
function sampleOutline(d: string) {
  const path = document.createElementNS('http://www.w3.org/2000/svg', 'path')
  path.setAttribute('d', d)
  const count = 96
  const step = path.getTotalLength() / count
  const points = Array.from({ length: count }, (_, i) => path.getPointAtLength(i * step))
  let top = 0
  for (const [i, point] of points.entries()) {
    if (point.y < 16 && (points[top]!.y >= 16 || Math.abs(point.x - 16) < Math.abs(points[top]!.x - 16))) top = i
  }
  const direction = points[(top + 1) % count]!.x > points[(top + count - 1) % count]!.x ? 1 : -1
  return points.map((_, i) => points[(top + i * direction + count) % count]!)
}

export function useAvatarPreview(shape: () => SessionAvatar['shape']) {
  const stage = ref<HTMLElement>()
  const outline = ref(silhouettes[shape()])
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')

  watch(shape, (next, _, onCleanup) => {
    const target = silhouettes[next]
    if (reduced.matches) {
      outline.value = target
      return
    }
    // On a rapid second click, continue from the visible intermediate shape.
    const from = sampleOutline(outline.value)
    const to = sampleOutline(target)
    const start = performance.now()
    function draw(now: number) {
      const t = Math.max(0, now - start) / 290
      if (t >= 1 || reduced.matches) {
        outline.value = target
        return
      }
      const weight = t * t * (3 - 2 * t)
      outline.value =
        'M' +
        from
          .map((p, i) => {
            const q = to[i]!
            return (p.x + (q.x - p.x) * weight).toFixed(2) + ' ' + (p.y + (q.y - p.y) * weight).toFixed(2)
          })
          .join(' ') +
        'Z'
      frame = requestAnimationFrame(draw)
    }
    let frame = requestAnimationFrame(draw)
    onCleanup(() => cancelAnimationFrame(frame))
  })

  function look(event?: PointerEvent) {
    const el = stage.value
    if (!el || reduced.matches) return
    const box = el.getBoundingClientRect()
    const dx = event ? event.clientX - box.left - box.width / 2 : 0
    const dy = event ? event.clientY - box.top - box.height / 2 : 0
    const distance = Math.max(box.height, Math.hypot(dx, dy))
    const x = dx / distance
    const y = dy / distance
    // Keep the eyes inside the narrower tips of the triangle and star.
    el.style.setProperty('--look-x', 3.4 * x + 'px')
    el.style.setProperty('--look-y', 2.35 * y + 'px')
    el.style.setProperty('--turn', -6 * x + 'deg')
    el.style.setProperty('--foreshortening', String(1 - 0.17 * Math.abs(x)))
  }

  return { stage, outline, look }
}
