<script setup lang="ts">
import { onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ name: string; count: number }>()
const { t } = useI18n()
const id = useId()
const reaction = ref<'writing' | 'happy'>()
let timer: number
watch([() => props.name, () => props.count], ([name, count], [previous, lastCount]) => {
  if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
  if (name === previous && count <= lastCount) return
  reaction.value = count > lastCount ? 'happy' : 'writing'
  window.clearTimeout(timer)
  timer = window.setTimeout(() => { reaction.value = undefined }, 650)
})
onBeforeUnmount(() => window.clearTimeout(timer))
</script>

<template>
  <div class="project-intro">
    <h2>{{ t('projects.newProject') }}</h2>
    <p>{{ t('projects.creation.intro') }}</p>
    <svg class="illustration" :class="reaction" viewBox="0 0 210 120" fill="none"
      aria-hidden="true" stroke-linejoin="round" stroke-linecap="round">
      <defs>
        <linearGradient :id="id + '-cat'" x2=".25" y2="1">
          <stop stop-color="white" />
          <stop offset=".58" stop-color="#fff" />
          <stop offset="1" stop-color="#e8e3ff" />
        </linearGradient>
        <linearGradient :id="id + '-book'" x2=".2" y2="1">
          <stop stop-color="#af96ff" />
          <stop offset="1" stop-color="#795bfa" />
        </linearGradient>
        <radialGradient :id="id + '-shade'">
          <stop stop-color="#8365f7" stop-opacity=".33" />
          <stop offset="1" stop-color="#927eff" stop-opacity="0" />
        </radialGradient>
        <path :id="id + '-star'" d="M0-9 Q1-1 8 0 Q1 1 0 9 Q-1 1-8 0 Q-1-1 0-9" />
      </defs>
      <g class="stars">
        <path d="M3 85C38 98 58 9 98 25M143 53Q174 8 205 67" stroke="#9881fe" stroke-dasharray="1.5 5" stroke-width="1.5" opacity=".55" />
        <g transform="translate(32 53)"><use :href="'#' + id + '-star'" fill="#a288ff" /></g>
        <g transform="translate(169 35)"><use :href="'#' + id + '-star'" fill="#ffbb46" /></g>
        <circle cx="184" cy="76" r="2.8" fill="#a892ff" />
        <circle cx="87" cy="19" r="2.5" fill="#ffbc61" />
        <circle cx="23" cy="87" r="2" fill="#beaaff" />
      </g>
      <ellipse cx="117" cy="100" rx="89" ry="15" :fill="'url(#' + id + '-shade)'" />
      <g class="tail">
        <path d="M145 93Q178 90 172 64" stroke="#2b2440" stroke-width="9" />
        <path d="M145 93Q178 90 172 64" stroke="white" stroke-width="4.6" />
      </g>
      <g class="cat" stroke="#2b2440" stroke-width="2.6">
        <path d="M90 91Q87 54 96 21Q97 17 101 20L112 32Q124 29 135 34L148 23Q152 19 153 25Q159 58 156 86Q155 96 143 96H98Q90 96 90 91Z"
          :fill="'url(#' + id + '-cat)'" />
        <g class="face">
          <g v-if="reaction !== 'happy'" class="eyes" stroke="none" fill="#29233e">
            <ellipse cx="107" cy="56" rx="4.4" ry="5.9" />
            <ellipse cx="131" cy="58" rx="4.4" ry="5.9" />
            <circle cx="108.5" cy="54" r="1.4" fill="white" />
            <circle cx="132.5" cy="56" r="1.4" fill="white" />
          </g>
          <path v-else d="M101 58q6-10 12 0m12 2q6-10 12 0" />
          <path d="M113 66q2.5 5 5.5.5q2.5 5 5.5.5" />
          <g stroke="none" fill="#ffb2b2">
            <ellipse cx="99" cy="65" rx="4.8" ry="2.9" />
            <ellipse cx="139" cy="68" rx="4.8" ry="2.9" />
          </g>
        </g>
      </g>

      <!-- The page curls up at the spine. Both paws sit in front of the paper. -->
      <path d="M45 97L64 82L105 85L143 82L157 101L110 106L46 102Z" fill="#7654de" stroke="#704ee3" stroke-width="2" />
      <path d="M46 96L65 79L105 83L143 80L156 98L109 103L46 99Z" fill="#ded7ff" stroke="#9a82f7" stroke-width="2" />
      <path d="M46 95L65 78Q94 73 105 82Q117 74 143 78L156 97Q122 94 109 102Q93 93 46 95Z" fill="#fff" stroke="#aa96fb" stroke-width="1.6" />
      <path d="M105 83L109 101M120 86L137 84M122 90L132 89" stroke="#cac0f9" stroke-width="1.7" />
      <path d="M66 88Q71 83 74 87T82 86" stroke="#8064f2" stroke-width="2" />
      <rect x="130" y="75" width="17" height="12" rx="6" fill="white" stroke="#2b2440" stroke-width="2.3" />
      <g class="pencil">
        <g transform="translate(84 86) rotate(-23)">
          <path d="M0 0L-7-15V-62Q-7-66-3-66H3Q7-66 7-62V-15Z" fill="#ffcb55" stroke="#9e562c" stroke-width="1.6" />
          <path d="M-6-56V-62Q-6-65-3-65H3Q6-65 6-62V-56Z" fill="#ff93a9" />
          <path d="M-4-51V-17" stroke="#fff2b7" stroke-width="3" />
          <path d="M4-51V-17" stroke="#f6a12e" stroke-width="3.5" />
          <path d="M-6-15L0-1L6-15Z" fill="#ffedc5" />
          <path d="M-3.6-7L0 1L3.6-7Z" fill="#402c3e" />
          <rect x="-7.5" y="-58" width="15" height="6" rx="1.5" fill="#eee9ff" stroke="#8a78cb" stroke-width="1.4" />
        </g>
        <rect x="72" y="64" width="20" height="12" rx="6" fill="white" stroke="#2b2440" stroke-width="2.4" transform="rotate(-21 82 70)" />
      </g>
    </svg>
  </div>
</template>

<style scoped>
.project-intro {
  position: relative;
  isolation: isolate;
  width: 100%;
  overflow: hidden;
  padding: 31px var(--gutter) 23px;
  background: radial-gradient(ellipse at 73% 15%, light-dark(#e8e4ff, #322952), transparent 68%),
    linear-gradient(light-dark(#f5f4ff, #242237), transparent);
}
.project-intro::before {
  content: '';
  position: absolute;
  z-index: -1;
  inset: 0;
  background: radial-gradient(circle, rgb(137 111 251 / .22) 1px, transparent 1.2px) center / 15px 15px;
  mask-image: linear-gradient(95deg, transparent 15%, black 78%);
}
h2 {
  font-weight: 700;
  font-size: 23px;
  line-height: 1.35;
  color: rgb(var(--c-txt));
  letter-spacing: -.025em;
}
p {
  max-width: 55%;
  margin-top: 6px;
  color: light-dark(rgb(var(--c-txt3)), rgb(var(--c-txt2)));
  font-size: 13px;
  line-height: 1.5;
  font-weight: 400;
  letter-spacing: 0;
  text-wrap: balance;
}
.illustration {
  position: absolute;
  right: 42px;
  bottom: 0;
  width: min(41%, 198px);
}
@media (max-width: 430px) {
  .project-intro { padding-block: 21px 14px; }
  .illustration { right: 24px; width: 43%; bottom: 3px; }
  h2 { font-size: 21px; }
  p { font-size: 12px; max-width: 51%; }
}
@media (max-height: 570px) {
  .project-intro { padding-block: 16px 6px; }
  .illustration { width: min(36%, 126px); }
  p { margin-top: 3px; }
}
@media (max-height: 435px) {
  .project-intro { padding-block: 14px; }
  .illustration, p { display: none; }
}
@media (prefers-reduced-motion: no-preference) {
  .illustration { animation: arrive .5s var(--ease-out-expo) both; }
  .cat { transform-origin: 123px 93px; animation: breathe 3.6s ease-in-out infinite; }
  .tail { transform-origin: 146px 93px; animation: wag 3s ease-in-out infinite; }
  .eyes { transform-origin: 120px 57px; animation: blink 4.5s infinite; }
  .stars use { animation: sparkle 2.6s ease-in-out infinite alternate; }
  .stars g + g use { animation-delay: -2.4s; }
  .pencil { transform-origin: 84px 86px; animation: tilt 3.6s ease-in-out infinite; }
  .face { transition: transform .18s; }
  .writing .face { transform: translate(-2px, 3px); }
  .writing .pencil { animation: write .32s ease-in-out infinite alternate; }
  .happy .cat { animation: nod .46s ease-out; }
}
@keyframes arrive { from { opacity: 0; transform: translateY(12px) rotate(4deg); } }
@keyframes breathe { 50% { transform: scaleY(.97); } }
@keyframes wag { 50% { transform: rotate(-18deg); } }
@keyframes blink {
  0%, 47%, 51%, 100% { transform: scaleY(1); }
  49% { transform: scaleY(.08); }
}
@keyframes sparkle { to { transform: scale(.55) rotate(30deg); opacity: .6; } }
@keyframes tilt { 50% { transform: rotate(4deg); } }
@keyframes write {
  0% { transform: translate(-3px, 2px) rotate(-3deg); }
  45% { transform: translate(2px, -2px) rotate(3deg); }
  100% { transform: translate(6px, 1px) rotate(8deg); }
}
@keyframes nod {
  32% { transform: translateY(-5px) rotate(-4deg); }
  64% { transform: translateY(2px) scaleY(.97); }
}
</style>
