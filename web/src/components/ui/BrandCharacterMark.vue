<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'

const props = withDefaults(
  defineProps<{
    /** Rendered edge length in px. Sidebar uses 28, login uses 48. */
    size?: number
  }>(),
  { size: 28 },
)

type IdleAction = 'look' | 'wag' | 'tilt' | 'surprised' | 'blink' | 'sleepy'

/** Small-size cut of expression sheet A, played in this order. */
const IDLE_MS: Record<IdleAction, number> = {
  look: 1400,
  wag: 1600,
  tilt: 1200,
  surprised: 1400,
  blink: 1200,
  sleepy: 2000,
}
const IDLE_ORDER = Object.keys(IDLE_MS) as IdleAction[]
const IDLE_MIN_MS = 8000
const IDLE_SPREAD_MS = 6000
const TAP_WINDOW_MS = 800
const HOP_MS = 800

const jumping = ref(false)
const flipping = ref(false)
const hovering = ref(false)
const gaze = ref<Record<string, string>>({})
const idleAction = ref<IdleAction | null>(null)
const reduced = ref(false)

let mounted = false
let motionMql: MediaQueryList | null = null
let responseTimer: ReturnType<typeof setTimeout> | null = null
let idleTimer: ReturnType<typeof setTimeout> | null = null
let idleEndTimer: ReturnType<typeof setTimeout> | null = null
let taps = 0
let lastTapAt = -Infinity
let lastIdle: IdleAction | null = null

function stopResponse() {
  if (responseTimer != null) clearTimeout(responseTimer)
  responseTimer = null
  jumping.value = false
  flipping.value = false
  taps = 0
  lastTapAt = -Infinity
}

function clearIdleAction() {
  if (idleEndTimer != null) clearTimeout(idleEndTimer)
  idleEndTimer = null
  idleAction.value = null
}

function stopIdle() {
  if (idleTimer != null) clearTimeout(idleTimer)
  idleTimer = null
  clearIdleAction()
}

function scheduleIdle() {
  if (!mounted || reduced.value) return
  if (idleTimer != null) clearTimeout(idleTimer)
  idleTimer = setTimeout(runIdle, IDLE_MIN_MS + Math.random() * IDLE_SPREAD_MS)
}

function runIdle() {
  idleTimer = null
  const busy = hovering.value || jumping.value || flipping.value || idleAction.value != null
  const hidden = typeof document !== 'undefined' && document.hidden
  if (!busy && !hidden) {
    const action = lastIdle ? IDLE_ORDER[(IDLE_ORDER.indexOf(lastIdle) + 1) % IDLE_ORDER.length] : IDLE_ORDER[0]
    lastIdle = action
    idleAction.value = action
    idleEndTimer = setTimeout(() => {
      idleEndTimer = null
      idleAction.value = null
    }, IDLE_MS[action])
  }
  scheduleIdle()
}

function syncReduced() {
  reduced.value = !!motionMql?.matches
  if (reduced.value) {
    gaze.value = {}
    stopResponse()
    stopIdle()
  } else {
    scheduleIdle()
  }
}

function respond(kind: 'jump' | 'flip') {
  jumping.value = kind === 'jump'
  flipping.value = kind === 'flip'
  if (responseTimer != null) clearTimeout(responseTimer)
  responseTimer = setTimeout(() => {
    jumping.value = false
    flipping.value = false
    responseTimer = null
  }, HOP_MS)
}

function followPointer(event: PointerEvent) {
  if (reduced.value || event.pointerType === 'touch') return
  // Measure the fixed hit area, never the moving SVG. The face sits left of center.
  const { left, top, width, height } = (event.currentTarget as HTMLElement).getBoundingClientRect()
  if (!width || !height) return
  const x = Math.max(-1, Math.min(1, ((event.clientX - left) / width - 50 / 120) * 2.4))
  const y = Math.max(-1, Math.min(1, ((event.clientY - top) / height - .5) * 2))
  gaze.value = {
    '--gaze-x': `${x * 6}px`,
    '--gaze-y': `${y * 5}px`,
    '--lean': `${x * 3.5}deg`,
  }
}

function onPointerEnter(event: PointerEvent) {
  hovering.value = true
  clearIdleAction()
  followPointer(event)
}

function onPointerLeave() {
  hovering.value = false
  gaze.value = {}
}

/** Taps inside TAP_WINDOW_MS escalate: 1 = jump, 2+ = flip. */
function onPointerDown(e: PointerEvent) {
  if (reduced.value) return
  if (e.pointerType === 'mouse' && e.button !== 0) return
  clearIdleAction()
  const now = Date.now()
  taps = now - lastTapAt < TAP_WINDOW_MS ? taps + 1 : 1
  lastTapAt = now
  if (taps === 1) respond('jump')
  else if (!flipping.value) respond('flip')
}

onMounted(() => {
  if (typeof window === 'undefined' || !window.matchMedia) return
  mounted = true
  motionMql = window.matchMedia('(prefers-reduced-motion: reduce)')
  motionMql.addEventListener('change', syncReduced)
  syncReduced()
})

onBeforeUnmount(() => {
  mounted = false
  motionMql?.removeEventListener('change', syncReduced)
  motionMql = null
  stopResponse()
  stopIdle()
})
</script>

<template>
  <div
    class="brand-character"
    :class="[
      { jump: jumping, flip: flipping, 'brand-character--static': reduced },
      idleAction ? `idle-${idleAction}` : '',
    ]"
    data-testid="brand-character-mark"
    :data-size="props.size"
    :style="{ width: `${props.size}px`, height: `${props.size}px`, '--hop-duration': `${HOP_MS}ms`, ...gaze }"
    aria-hidden="true"
    @pointerenter="onPointerEnter"
    @pointermove="followPointer"
    @pointerleave="onPointerLeave"
    @pointercancel="onPointerLeave"
    @pointerdown="onPointerDown"
  >
    <svg class="brand-character__svg" viewBox="50 51 120 119" focusable="false">
      <g class="brand-character__response">
        <g class="brand-character__jump">
          <g class="brand-character__idle">
            <g class="brand-character__motion">
              <g class="brand-character__breath">
                <g class="brand-character__tail">
                  <path d="M139 150 C155 151 165 140 165 123 C165 115 162 109 158 106" fill="none" stroke="#fff" stroke-width="9" stroke-linecap="round" />
                  <path d="M139 150 C155 151 165 140 165 123 C165 115 162 109 158 106" fill="none" stroke="#1a1a1a" stroke-width="5" stroke-linecap="round" />
                </g>
                <path
                  d="M58 160 C55 136 55 108 59 90 C60 80 62 69 64 61 Q66 55 70 59 L84 74 Q100 68 116 74 L130 59 Q134 55 136 61 C138 69 140 80 141 90 C145 108 145 136 142 160 C139.5 165.5 132.5 165.5 130 160 C127.5 155.5 120.5 155.5 118 160 C115.5 165.5 108.5 165.5 106 160 C103.5 155.5 96.5 155.5 94 160 C91.5 165.5 84.5 165.5 82 160 C79.5 155.5 72.5 155.5 70 160 C67.5 165.5 60.5 165.5 58 160Z"
                  fill="#fff"
                  stroke="#1a1a1a"
                  stroke-width="5"
                  stroke-linejoin="round"
                />
                <g class="brand-character__face">
                  <g class="brand-character__eyes">
                    <g class="bc-part bc-dot on">
                      <ellipse class="brand-character__eye" cx="84" cy="110" rx="6" ry="8" fill="#1a1a1a" />
                    </g>
                    <g class="bc-part bc-dot on">
                      <ellipse class="brand-character__eye" cx="116" cy="110" rx="6" ry="8" fill="#1a1a1a" />
                    </g>
                    <path class="bc-part bc-line bc-shut" d="M77 109 Q84 117 91 109 M109 109 Q116 117 123 109" />
                  </g>
                  <path
                    class="bc-part bc-mouth on"
                    d="M92 124 Q96 130 100 124 Q104 130 108 124"
                    fill="none"
                    stroke="#1a1a1a"
                    stroke-width="5"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                  <ellipse class="bc-part bc-o" cx="100" cy="127" rx="5" ry="6.5" fill="#fff" stroke="#1a1a1a" stroke-width="5" />
                  <circle cx="74" cy="126" r="6" fill="#c8c8c8" />
                  <circle cx="126" cy="126" r="6" fill="#c8c8c8" />
                </g>
              </g>
            </g>
          </g>
        </g>
      </g>
    </svg>
  </div>
</template>

<style scoped>
.brand-character {
  position: relative;
  display: block;
  flex: none;
  padding: 0;
  border: 0;
  background: transparent;
  line-height: 0;
  filter: none;
  user-select: none;
  -webkit-user-select: none;
}

.brand-character__svg {
  display: block;
  width: 100%;
  height: 100%;
  overflow: visible;
  pointer-events: none;
}

.brand-character__response,
.brand-character__jump,
.brand-character__idle,
.brand-character__motion,
.brand-character__breath {
  transform-box: fill-box;
  transform-origin: 50% 100%;
}

.brand-character__response { transition: transform 320ms cubic-bezier(.22, 1.36, .36, 1); }
.brand-character__face { transition: transform 180ms ease-out; }
.brand-character__tail {
  transform-box: view-box;
  transform-origin: 139px 150px;
}
.brand-character__eyes { transition: transform 85ms ease-out; }
.brand-character__eye {
  transform-box: fill-box;
  transform-origin: center;
}

.bc-line {
  fill: none;
  stroke: #1a1a1a;
  stroke-width: 5;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.bc-part {
  opacity: 0;
  transform: scale(1, .1);
  transform-box: fill-box;
  transform-origin: center;
  transition: opacity 80ms ease-in 30ms, transform 110ms ease-in;
}
.bc-part.on {
  opacity: 1;
  transform: none;
  transition: opacity 80ms ease-out 100ms, transform 260ms cubic-bezier(.34, 1.56, .5, 1) 100ms;
}

/* Greetings keep the resting face and use the tail wag and lift below. */
.brand-character.idle-surprised .bc-mouth,
.brand-character.idle-sleepy :is(.bc-dot, .bc-mouth) {
  opacity: 0;
  transform: scale(1, .1);
  transition: opacity 80ms ease-in 30ms, transform 110ms ease-in;
}
.brand-character.idle-surprised .bc-o,
.brand-character.idle-sleepy :is(.bc-shut, .bc-o) {
  opacity: 1;
  transform: none;
  transition: opacity 80ms ease-out 100ms, transform 260ms cubic-bezier(.34, 1.56, .5, 1) 100ms;
}
.brand-character.idle-surprised .bc-dot { transform: scale(.85); }
.brand-character.idle-sleepy .bc-o { transform: scale(.55); }
.brand-character.idle-surprised .brand-character__idle { animation: brand-character-pop 1.4s ease-in-out; }
.brand-character.idle-sleepy .brand-character__idle { animation: brand-character-doze 2s ease-in-out; }

/* Animated SVG children repaint every frame (~60% of a core while the sidebar is
   on screen), so loops run only while hovered; at rest the mark is still between
   the timed idle actions. */
.brand-character:hover .brand-character__motion,
[data-testid="sidebar-brand-lockup"]:hover .brand-character__motion { animation: brand-character-sway 5.6s ease-in-out infinite; }
.brand-character:hover .brand-character__breath,
[data-testid="sidebar-brand-lockup"]:hover .brand-character__breath { animation: brand-character-breathe 3.8s ease-in-out infinite; }
.brand-character:hover .brand-character__eye,
[data-testid="sidebar-brand-lockup"]:hover .brand-character__eye { animation: brand-character-blink 6.8s ease-in-out infinite; }
.brand-character:is(.idle-look, .idle-tilt) .brand-character__eye { animation: brand-character-peek 1.2s ease-in-out; }
.brand-character.idle-blink .brand-character__eye { animation: brand-character-slow-blink 1.2s ease-in-out; }
.brand-character:hover .brand-character__tail,
[data-testid="sidebar-brand-lockup"]:hover .brand-character__tail { animation: brand-character-wag 1.4s ease-in-out infinite; }
.brand-character:is(.idle-wag, .idle-blink) .brand-character__tail { animation: brand-character-wag 600ms ease-in-out 2; }
.brand-character:is(.idle-wag, .idle-blink) .brand-character__idle { animation: brand-character-nod 1.2s ease-in-out; }

.brand-character:hover .brand-character__response,
[data-testid="sidebar-brand-lockup"]:hover .brand-character__response,
[data-testid="sidebar-brand-lockup"]:focus-within .brand-character__response {
  transform: translateY(-3.5%) rotate(var(--lean, -3deg)) scale(1.065, .99);
}

.brand-character:hover .brand-character__face,
[data-testid="sidebar-brand-lockup"]:hover .brand-character__face,
[data-testid="sidebar-brand-lockup"]:focus-within .brand-character__face {
  transform: translate(var(--gaze-x, 0px), var(--gaze-y, -1px));
}

.brand-character:hover .brand-character__eyes {
  transform: translate(calc(var(--gaze-x, 0px) * .4), calc(var(--gaze-y, 0px) * .3));
}

.brand-character.idle-look .brand-character__idle { animation: brand-character-lean 1.4s ease-in-out; }
.brand-character.idle-look .brand-character__eyes {
  animation: brand-character-look 1.4s ease-in-out;
}

.brand-character.idle-tilt .brand-character__idle {
  animation: brand-character-tilt 1.2s ease-in-out;
}

/* Keep the same flight on the outer group when the second tap adds a spin. */
.brand-character:is(.jump, .flip) .brand-character__jump {
  animation: brand-character-jump var(--hop-duration) ease-in-out;
}
.brand-character:is(.jump, .flip) .brand-character__tail {
  animation: brand-character-flick var(--hop-duration) ease-in-out;
}
.brand-character:is(.jump, .flip) .brand-character__eye {
  animation: brand-character-land-blink var(--hop-duration) ease-in-out;
}
.brand-character:is(.jump, .flip)::before {
  content: '';
  position: absolute;
  left: 7%;
  top: 91%;
  width: 70%;
  height: 10%;
  pointer-events: none;
  background: radial-gradient(ellipse closest-side, currentColor, transparent);
  opacity: 0;
  animation: brand-character-shadow var(--hop-duration) ease-in-out;
}
.brand-character.flip .brand-character__idle {
  transform-box: view-box;
  transform-origin: 100px 112px;
  animation: brand-character-flip 400ms cubic-bezier(.4, 0, .65, .5);
}

@keyframes brand-character-sway {
  0%, 100% { transform: translateY(0) rotate(-.8deg); }
  50% { transform: translateY(-1.5%) rotate(.8deg); }
}

@keyframes brand-character-breathe {
  0%, 100% { transform: scale(1); }
  45% { transform: scale(1.012, 1.023); }
}

@keyframes brand-character-blink {
  0%, 64%, 70%, 76%, 100% { transform: scaleY(1); }
  66%, 68% { transform: scaleY(.1); }
  72%, 74% { transform: scaleY(.16); }
}

@keyframes brand-character-slow-blink {
  0%, 22%, 78%, 100% { transform: scaleY(1); }
  42%, 53% { transform: scaleY(.2); }
}

@keyframes brand-character-peek {
  0%, 74%, 100% { transform: scaleY(1); }
  81%, 84% { transform: scaleY(.16); }
}

@keyframes brand-character-wag {
  0%, 100% { transform: rotate(0); }
  28% { transform: rotate(16deg); }
  67% { transform: rotate(-10deg); }
  87% { transform: rotate(3deg); }
}

@keyframes brand-character-nod {
  0%, 100% { transform: none; }
  18% { transform: scale(.98, 1.035); }
  47% { transform: scale(1.055, .91); }
  72% { transform: scale(.985, 1.025); }
}

@keyframes brand-character-look {
  12%, 34% { transform: translate(-6px, -1px); }
  47%, 72% { transform: translate(6px, -2px); }
  86% { transform: none; }
}

@keyframes brand-character-lean {
  0%, 100% { transform: none; }
  24%, 36% { transform: rotate(-4deg); }
  59%, 73% { transform: rotate(4deg); }
  90% { transform: rotate(-1deg); }
}

@keyframes brand-character-tilt {
  0%, 100% { transform: none; }
  12% { transform: rotate(2deg) scale(1.03, .95); }
  32% { transform: rotate(-12deg); }
  48%, 71% { transform: rotate(-9deg); }
  90% { transform: rotate(1.5deg); }
}

@keyframes brand-character-pop {
  0%, 100% { transform: none; }
  10% { transform: scale(1.05, .91); }
  24% { transform: translateY(-8%) scale(.94, 1.09); }
  40%, 65% { transform: translateY(-4%) scale(.98, 1.03); }
  81% { transform: scale(1.04, .94); }
}

@keyframes brand-character-doze {
  0%, 100% { transform: none; }
  33% { transform: rotate(4deg) scale(1.04, .93); }
  54% { transform: rotate(3deg) scale(1.025, .96); }
  76% { transform: rotate(6deg) scale(1.075, .87); }
  91% { transform: rotate(-1deg) scale(.98, 1.035); }
}

@keyframes brand-character-jump {
  0%, 100% { transform: translateY(0) scale(1); }
  14% { transform: translateY(0) scale(1.12, .82); animation-timing-function: ease-in; }
  23% { transform: translateY(-5px) scale(.93, 1.095); animation-timing-function: ease-out; }
  43% { transform: translateY(-25px) scale(1.035, .97); }
  49% { transform: translateY(-25px) scale(1.04, .96); animation-timing-function: ease-in; }
  67% { transform: translateY(0) scale(.95, 1.06); animation-timing-function: ease-out; }
  73% { transform: translateY(0) scale(1.12, .83); }
  85% { transform: translateY(-2px) scale(.97, 1.035); }
  94% { transform: translateY(0) scale(1.015, .98); }
}

@keyframes brand-character-flick {
  0%, 100% { transform: rotate(0); }
  17% { transform: rotate(-9deg); }
  36% { transform: rotate(27deg); }
  63% { transform: rotate(-13deg); }
  79% { transform: rotate(14deg); }
  92% { transform: rotate(-4deg); }
}

@keyframes brand-character-land-blink {
  0%, 76%, 100% { transform: scaleY(1); }
  84%, 88% { transform: scaleY(.16); }
}

@keyframes brand-character-shadow {
  0%, 100% { opacity: 0; transform: scale(1); }
  14%, 73% { opacity: .18; transform: scale(1.12, 1); }
  43%, 49% { opacity: .08; transform: scale(.64, .7); }
}

@keyframes brand-character-flip {
  0% { transform: rotate(0) scale(1); }
  50% { transform: rotate(-180deg) scale(.89); animation-timing-function: cubic-bezier(.35, .5, .6, 1); }
  100% { transform: rotate(-360deg) scale(1); }
}

.brand-character--static :is(.brand-character__response, .brand-character__jump, .brand-character__idle, .brand-character__motion, .brand-character__breath, .brand-character__tail, .brand-character__face, .brand-character__eyes, .brand-character__eye) {
  animation: none !important;
  transition: none !important;
  transform: none !important;
}
.brand-character--static .bc-part { transition: none !important; }

@media (prefers-reduced-motion: reduce) {
  .bc-part { transition: none !important; }
  .brand-character__response,
  .brand-character__jump,
  .brand-character__idle,
  .brand-character__motion,
  .brand-character__breath,
  .brand-character__tail,
  .brand-character__face,
  .brand-character__eyes,
  .brand-character__eye {
    animation: none !important;
    transition: none !important;
    transform: none !important;
  }
}
</style>
