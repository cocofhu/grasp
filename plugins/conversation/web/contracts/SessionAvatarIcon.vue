<script setup lang="ts">
import type { SessionAvatar } from '@/plugins/api/transport/apiTypes'
import { palette, silhouettes } from '../lib/conversation/sessionAvatar'

const { avatar, size = 18, previewPath } = defineProps<{ avatar: SessionAvatar; size?: number; previewPath?: string }>()
</script>

<template>
  <svg
    class="session-avatar shrink-0"
    :class="{ 'is-preview': previewPath }"
    :data-avatar="avatar.shape + '-' + avatar.color"
    :width="size"
    :height="size"
    viewBox="0 0 32 32"
    aria-hidden="true"
  >
    <g class="pose">
      <path
        :d="previewPath ?? silhouettes[avatar.shape]"
        :fill="palette[avatar.color]"
        stroke="currentColor"
        stroke-opacity=".12"
        stroke-width=".65"
      />
      <g class="gaze">
        <g class="eyes" fill="white">
          <rect x="9.8" y="12" width="3.8" height="8.5" rx="1.9" />
          <rect x="18.7" y="12" width="3.8" height="8.5" rx="1.9" />
        </g>
      </g>
    </g>
  </svg>
</template>

<style scoped>
.session-avatar {
  overflow: visible;
}
.session-avatar g {
  transform-origin: 16px 16px;
}

@media (prefers-reduced-motion: no-preference) {
  .pose {
    transform: rotate(-22deg) scale(0.97);
    transition: transform 280ms cubic-bezier(0.22, 0.9, 0.28, 1.15);
  }
  .gaze {
    transform: translate(3.4px, -1px) rotate(-4deg) scale(0.88, 0.94);
    transition: transform 220ms ease-out;
  }
  path {
    transition: fill 180ms ease-out;
  }

  /* The whole conversation row is the target. Idle lists have no animation loop. */
  :is(a, button, .chat-row):is(:hover, :focus-visible, :active) .session-avatar .pose {
    transform: rotate(0deg) scale(1.02);
  }
  :is(a, button, .chat-row):is(:hover, :focus-visible, :active) .session-avatar .gaze {
    transform: none;
  }
  :is(a, button):is(:hover, :focus-visible) .session-avatar .eyes {
    animation: blink 160ms 950ms;
  }

  .is-preview .pose {
    transform: rotate(var(--turn, 0deg));
    transition: transform 320ms ease-out;
  }
  .is-preview .gaze {
    transform: translate(var(--look-x, 0px), var(--look-y, 0px)) scaleX(var(--foreshortening, 1));
    transition: transform 180ms ease-out;
  }
  .is-preview {
    animation: breathe 4.2s ease-in-out infinite;
  }
  .is-preview .eyes {
    animation: glance 7.6s linear infinite;
  }
}
@keyframes breathe {
  0%,
  100% {
    transform: rotate(-1.5deg) scale(0.98);
  }
  50% {
    transform: rotate(1.5deg) scale(1.035);
  }
}
@keyframes blink {
  0%,
  100% {
    transform: scaleY(1);
  }
  45%,
  60% {
    transform: scaleY(0.18);
  }
}
@keyframes glance {
  0%,
  5%,
  7%,
  54%,
  56%,
  80%,
  82%,
  100% {
    transform: scaleY(1);
  }
  6%,
  55%,
  81% {
    transform: scaleY(0.16);
  }
}
</style>
