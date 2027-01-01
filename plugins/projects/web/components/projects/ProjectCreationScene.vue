<script setup lang="ts">
import { useId } from 'vue'

defineProps<{ ready: number; complete: boolean }>()
const id = useId()
</script>

<template>
  <div class="scene" :class="{ complete }" aria-hidden="true">
    <svg viewBox="0 0 480 176" fill="none" stroke-linecap="round" stroke-linejoin="round">
      <defs>
        <linearGradient :id="id + '-cover'" x1=".25" x2=".65" y2="1">
          <stop stop-color="#b09aff" />
          <stop offset=".45" stop-color="#8b74fe" />
          <stop offset="1" stop-color="#6951e8" />
        </linearGradient>
        <linearGradient :id="id + '-edge'" x2="0" y2="1">
          <stop stop-color="#eee7ff" />
          <stop offset="1" stop-color="#9073fc" />
        </linearGradient>
        <linearGradient :id="id + '-paper'" x2=".2" y2="1">
          <stop stop-color="white" />
          <stop offset="1" stop-color="#f0edff" />
        </linearGradient>
        <radialGradient :id="id + '-shadow'">
          <stop stop-color="#6650cc" stop-opacity=".35" />
          <stop offset="1" stop-color="#8770ff" stop-opacity="0" />
        </radialGradient>
        <g :id="id + '-file'">
          <path d="M-19-17 Q-19-24-12-24 H5 L19-10 V17 Q19 24 12 24 H-12 Q-19 24-19 17Z"
            :fill="'url(#' + id + '-paper)'" stroke="#d5cffc" />
          <path d="M5-24 V-16 Q5-10 11-10 H19Z" fill="#dcd6ff" />
          <path d="M-11 15 H4" stroke="#cec7f7" stroke-width="2.2" />
        </g>
        <path :id="id + '-star'" d="M0-8Q1-1 7 0Q1 1 0 8Q-1 1-7 0Q-1-1 0-8" />
      </defs>

      <g class="trails" stroke="#9580f8" stroke-width="1.3" stroke-dasharray="2 6">
        <path d="M12 119C62 136 97 34 148 65Q170 75 198 119" />
        <path d="M468 78C408 140 400 32 334 63Q305 78 283 119" />
      </g>
      <g class="stars">
        <g transform="translate(170 39)"><use :href="'#' + id + '-star'" fill="#a68bff" /></g>
        <g transform="translate(313 48)"><use :href="'#' + id + '-star'" fill="#ffbe58" /></g>
        <g transform="translate(91 123)"><use :href="'#' + id + '-star'" fill="#ffbf63" /></g>
        <g transform="translate(363 119)"><use :href="'#' + id + '-star'" fill="#9673fa" /></g>
        <circle cx="69" cy="62" r="3" fill="#a2b1ff" />
        <circle cx="333" cy="130" r="2.5" fill="#ffbc78" />
        <circle cx="417" cy="52" r="2" fill="#aa9aff" />
        <circle cx="139" cy="117" r="2" fill="#ad95ff" />
      </g>
      <ellipse cx="240" cy="151" rx="115" ry="19" :fill="'url(#' + id + '-shadow)'" />

      <g class="parcel">
        <g class="tail">
          <path d="M272 109 Q322 99 307 74" stroke="#29233e" stroke-width="10" />
          <path d="M272 109 Q322 99 307 74" stroke="white" stroke-width="5" />
        </g>
        <path d="M178 142L174 85Q174 76 183 76H212Q217 76 220 80L226 86H295Q306 86 305 96L300 144Q299 154 289 154H190Q179 154 178 142Z"
          fill="#7353df" stroke="#6948de" stroke-width="2" />
        <path d="M175 96L174 85Q174 76 183 76H212Q217 76 220 80L226 86H295Q306 86 305 96"
          stroke="#a78bff" stroke-width="2" />
        <rect x="181" y="90" width="118" height="48" rx="6" fill="#d0c6ff" />
        <rect x="179" y="94" width="122" height="42" rx="6" fill="#f4f2ff" />

        <!-- The papers travel behind the cat, then disappear below the folder rim. -->
        <g class="papers" transform="translate(240 0)">
          <g class="paper left">
            <use :href="'#' + id + '-file'" />
            <path d="M-7-3L-12 2L-7 7M7-3L12 2L7 7M2-5L-2 9" stroke-width="2.5" stroke="#8665ec" />
          </g>
          <g class="paper right">
            <use :href="'#' + id + '-file'" />
            <g stroke="#5688ed" stroke-width="2.3">
              <circle cx="-6" cy="-7" r="2.8" />
              <circle cx="-6" cy="7" r="2.8" />
              <circle cx="7" cy="-3" r="2.8" />
              <path d="M-6-4V4M7 0Q7 7-3 7" />
            </g>
          </g>
        </g>

        <g class="cat" stroke="#29233e" stroke-width="2.8">
          <path d="M204 112Q201 75 210 37Q211 32 215 35L227 47Q240 43 253 47L265 35Q269 32 270 37Q279 75 276 112"
            :fill="'url(#' + id + '-paper)'" />
          <g class="face">
            <g v-if="!complete" class="eyes" fill="#29233e" stroke="none">
              <ellipse cx="227" cy="74" rx="4.8" ry="6.5" />
              <ellipse cx="253" cy="74" rx="4.8" ry="6.5" />
              <circle cx="228.6" cy="71.5" r="1.6" fill="white" />
              <circle cx="254.6" cy="71.5" r="1.6" fill="white" />
            </g>
            <path v-else d="M221 76Q227 66 233 76M247 76Q253 66 259 76" />
            <path d="M234 85Q237 90 240 85Q243 90 246 85" />
            <ellipse v-for="x in [218, 262]" :key="x" :cx="x" cy="85" rx="5.2" ry="3.2" fill="#ffbdbd" stroke="none" />
          </g>
        </g>

        <path d="M171 115Q169 104 181 104H224Q229 104 233 100L236 97Q240 93 246 93H300Q312 93 310 105L302 144Q300 155 288 155H191Q180 155 178 144Z"
          :fill="'url(#' + id + '-cover)'" stroke="#7255e9" stroke-width="1.5" />
        <path d="M173 115Q171 106 181 106H224Q230 106 235 101L238 98Q241 95 246 95H300Q310 95 308 105L300 144"
          :stroke="'url(#' + id + '-edge)'" stroke-width="2.4" />
        <path d="M182 146Q184 152 192 152H288Q296 152 298 146" stroke="#b3a0ff" opacity=".48" />
        <g stroke="white" stroke-width="3.5">
          <path v-if="!complete" d="M231 119L223 126L231 133M249 119L257 126L249 133M243 116L237 136" />
          <path v-else class="check" d="M227 125L236 134L254 116" pathLength="1" stroke-width="5" />
        </g>
        <g fill="white" stroke="#29233e" stroke-width="2.6">
          <rect x="204" y="98" width="19" height="13" rx="6.5" />
          <rect x="256" y="87" width="19" height="13" rx="6.5" />
        </g>
      </g>

      <g v-if="ready || complete" :key="complete ? 'done' : ready" class="burst">
        <g v-for="angle in [-72, -45, -16, 16, 45, 72]" :key="angle" :transform="`rotate(${angle} 240 119)`">
          <use :href="'#' + id + '-star'" x="240" y="50" :fill="angle % 3 ? '#ae97ff' : '#ffc05e'" />
        </g>
      </g>
    </svg>
  </div>
</template>

<style scoped>
.scene {
  position: relative;
  isolation: isolate;
  overflow: hidden;
  height: clamp(112px, min(24vh, 38vw), 176px);
  margin: -16px calc(-1 * var(--gutter)) 0;
  background: linear-gradient(180deg, light-dark(#eeeaff, #302951), transparent),
              radial-gradient(ellipse at 50% 30%, light-dark(#f1f4ff, #242948), transparent 75%);
}
.scene::before {
  content: '';
  position: absolute;
  z-index: -1;
  inset: 0;
  background: radial-gradient(circle, rgb(141 120 241 / .22) 1px, transparent 1.2px) center top / 16px 16px;
  mask-image: linear-gradient(0deg, transparent 3%, black 85%);
}
svg {
  display: block;
  width: auto;
  height: 100%;
  position: absolute;
  left: 50%;
  translate: -50% 0;
}
.trails { opacity: .48; }
.left { --side: -1; }
.right { --side: 1; }
.paper {
  transform: translate(calc(var(--side) * 124px), 72px) rotate(calc(var(--side) * 15deg));
  filter: drop-shadow(0 5px 5px rgb(78 64 170 / .13));
}
.burst { opacity: 0; }
.complete .papers, .complete .trails { opacity: 0; }

@media (prefers-reduced-motion: no-preference) {
  svg { animation: arrive .52s var(--ease-out-expo) both; }
  .scene { --cycle: 4.8s; }
  .trails { animation: drift 2s linear infinite; }
  .stars use { animation: sparkle 2.4s ease-in-out infinite; }
  .stars g:nth-child(even) use { animation-delay: -1.2s; }
  .cat { transform-origin: 240px 105px; animation: peek 2.4s ease-in-out infinite; }
  .tail { transform-origin: 278px 104px; animation: wag 2.4s ease-in-out infinite; }
  .eyes { transform-origin: 240px 74px; animation: blink var(--cycle) infinite; }
  .face { animation: look var(--cycle) ease-in-out infinite; }
  .parcel { transform-origin: 240px 154px; animation: catch 2.4s ease-in-out infinite; }
  .paper { animation: collect var(--cycle) ease-in-out infinite; }
  .right { animation-delay: -2.4s; }
  .trails, .papers { transition: opacity .22s; }
  .burst { transform-origin: 240px 119px; animation: burst .55s ease-out both; }
  .complete .burst { animation-duration: .8s; }
  .complete .parcel { animation: jump .68s ease-in-out both; }
  .complete .face { animation: none; }
  .complete .check { stroke-dasharray: 1; animation: draw .32s .1s ease-out both; }
}

@keyframes arrive {
  from { opacity: 0; transform: translateY(16px) scale(.92); }
}
@keyframes drift { to { stroke-dashoffset: -32; } }
@keyframes sparkle {
  50% { transform: scale(.55) rotate(30deg); opacity: .45; }
}
@keyframes peek {
  0%, 100% { transform: translateY(1px); }
  45% { transform: translateY(-4px); }
  72% { transform: translateY(3px); }
}
@keyframes wag { 50% { transform: rotate(-16deg); } }
@keyframes blink {
  0%, 37%, 41%, 87%, 91%, 100% { transform: scaleY(1); }
  39%, 89% { transform: scaleY(.07); }
}
@keyframes look {
  0%, 100% { transform: translate(-2px, 0); }
  12%, 23% { transform: translate(-6px, -4px); }
  34% { transform: translate(-3px, 2px); }
  50% { transform: translate(2px, 0); }
  62%, 73% { transform: translate(6px, -4px); }
  84% { transform: translate(3px, 2px); }
}
/* Each paper arrives at 34% of its cycle. The second runs half a cycle ahead. */
@keyframes collect {
  0%, 100% { transform: translate(calc(var(--side) * 124px), 72px) rotate(calc(var(--side) * 15deg)); }
  14% { transform: translate(calc(var(--side) * 132px), 81px) rotate(calc(var(--side) * 19deg)); }
  23% { transform: translate(calc(var(--side) * 102px), 47px) rotate(calc(var(--side) * 8deg)); animation-timing-function: ease-in; }
  34%, 35% { transform: translate(calc(var(--side) * 43px), 124px) rotate(calc(var(--side) * -16deg)) scale(.53); opacity: 1; }
  36% { opacity: 0; transform: translate(calc(var(--side) * 40px), 128px) scale(.45); }
  37%, 40% { opacity: 0; transform: translate(calc(var(--side) * 186px), 94px) rotate(calc(var(--side) * 35deg)) scale(.4); }
  53% { opacity: 1; transform: translate(calc(var(--side) * 122px), 72px) rotate(calc(var(--side) * 14deg)); }
  76% { transform: translate(calc(var(--side) * 126px), 83px) rotate(calc(var(--side) * 18deg)); }
}
@keyframes catch {
  57%, 90% { transform: none; }
  69% { transform: scale(1.035, .945); }
  79% { transform: scale(.99, 1.025); }
}
@keyframes draw { from { stroke-dashoffset: 1; } }
@keyframes jump {
  14% { transform: scale(1.04, .94); }
  42% { transform: translateY(-13px) scale(.98, 1.04); }
  70% { transform: scale(1.025, .965); }
  88% { transform: scale(.99, 1.01); }
}
@keyframes burst {
  0% { opacity: 0; transform: scale(.8); }
  32% { opacity: 1; }
  100% { opacity: 0; transform: scale(1.95); }
}
</style>
