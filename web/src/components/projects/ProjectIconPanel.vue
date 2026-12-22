<script setup lang="ts">
import { ref, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import ProjectIcon, { colors, type Choice } from '@/components/projects/ProjectIcon.vue'
import Icon from '@/components/ui/Icon.vue'

const props = defineProps<{ initial: Choice }>()
const draft = defineModel<Choice>({ required: true })
const busy = defineModel<boolean>('busy', { required: true })
const { t } = useI18n()
const label = (key: string) => t('projects.marks.' + key)
const tabs = ['preset', 'icon', 'image'] as const
const presets = [
  ['petals', 0],
  ['leaf', 1],
  ['bars', 2],
  ['ribbon', 4],
  ['lines', 2],
  ['peaks', 5],
  ['spark', 6],
  ['tiles', 7],
  ['arcs', 3],
] as const
const glyphs = [
  'globe',
  'server',
  'terminal',
  'layers',
  'doc',
  'task',
  'flask',
  'robot',
  'brain',
  'dashboard',
  'mobile',
  'monitor',
  'chat',
  'image',
  'chart',
  'infinity',
  'git',
  'star',
] as const
const paints = ['color0', 'color1', 'color2', 'color3', 'color4', 'color5', 'color6', 'color7'] as const
const tab = ref(draft.value.type)
const fileInput = ref<HTMLInputElement>()
const picture = ref(draft.value.type === 'image' ? draft.value.name : '')
const fileName = ref('')
const error = ref('')
let generation = 0
let customColor = false

function changeTab(t: Choice['type']) {
  generation++
  busy.value = false
  error.value = ''
  tab.value = t
}
function reset() {
  changeTab(props.initial.type)
  customColor = false
  draft.value = { ...props.initial }
  picture.value = fileName.value = ''
}
function paint(color: number) {
  customColor = true
  draft.value = { ...draft.value, color }
}
function selectPicture(src: string) {
  changeTab('image')
  draft.value = { type: 'image', name: src, color: draft.value.color }
}
async function readFile() {
  const input = fileInput.value
  const file = input?.files?.[0]
  if (!input || !file) return
  input.value = ''
  changeTab('image')
  if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type) || file.size > 5 * 1024 * 1024) {
    error.value = label('invalid')
    return
  }
  const ticket = generation
  busy.value = true
  try {
    const src = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(reader.result as string)
      reader.onerror = reader.onabort = () => reject()
      reader.readAsDataURL(file)
    })
    const image = new Image()
    image.src = src
    await image.decode()
    if (ticket !== generation) return
    const canvas = document.createElement('canvas')
    const ratio = Math.min(1, 128 / Math.max(image.naturalWidth, image.naturalHeight))
    canvas.width = Math.max(1, Math.round(image.naturalWidth * ratio))
    canvas.height = Math.max(1, Math.round(image.naturalHeight * ratio))
    const context = canvas.getContext('2d')
    if (!context) throw new Error('Canvas unavailable')
    context.drawImage(image, 0, 0, canvas.width, canvas.height)
    picture.value = canvas.toDataURL('image/png')
    fileName.value = file.name
    selectPicture(picture.value)
  } catch {
    if (ticket === generation) error.value = label('failed')
  } finally {
    if (ticket === generation) busy.value = false
  }
}
onBeforeUnmount(() => {
  generation++
})
</script>
<template>
  <section class="mark-panel" :aria-label="label('heading')">
    <div class="mark-controls">
      <div class="mark-tabs" role="group" :aria-label="label('source')">
        <button v-for="key in tabs" :key="key" type="button" :aria-pressed="tab === key" @click="changeTab(key)">
          {{ label(key) }}
        </button>
      </div>
      <button type="button" class="mark-restore" @click="reset">{{ label('reset') }}</button>
    </div>
    <template v-if="tab !== 'image'">
      <div class="mark-choices" :class="{ line: tab === 'icon' }" role="group" :aria-label="label('shape')">
        <template v-if="tab === 'preset'">
          <button
            type="button"
            v-for="[name, color] in presets"
            :key="name"
            :aria-label="label(name)"
            :title="label(name)"
            :aria-pressed="draft.type === 'preset' && draft.name === name"
            @click="draft = { type: 'preset', name, color: customColor ? draft.color : color }"
          >
            <ProjectIcon
              :size="24"
              :draft="{
                type: 'preset',
                name,
                color: draft.type === 'preset' && draft.name === name ? draft.color : color,
              }"
            />
          </button>
        </template>
        <template v-else>
          <button
            type="button"
            v-for="name in glyphs"
            :key="name"
            :aria-label="label(name)"
            :title="label(name)"
            :aria-pressed="draft.type === 'icon' && draft.name === name"
            @click="draft = { type: 'icon', name, color: draft.color }"
          >
            <Icon :name="name" :size="21" :interactive="false" />
          </button>
        </template>
      </div>
      <div class="mark-paints" role="group" :aria-label="label('pickColor')">
        <button
          type="button"
          v-for="(color, i) in colors"
          :key="color"
          :title="label(paints[i])"
          :aria-label="label(paints[i])"
          :aria-pressed="draft.type !== 'image' && draft.color === i"
          :style="{ color }"
          :disabled="draft.type === 'image'"
          @click="paint(i)"
        >
          <span
            ><Icon v-if="draft.type !== 'image' && draft.color === i" name="check" :size="14" :interactive="false"
          /></span>
        </button>
      </div>
    </template>
    <div v-else class="mark-picture">
      <input
        ref="fileInput"
        type="file"
        accept="image/png,image/jpeg,image/webp"
        hidden
        :aria-label="label('imageLabel')"
        @change="readFile"
      />
      <button type="button" class="picture-choose" @click="fileInput?.click()">
        <Icon name="image" :size="18" /> {{ busy ? label('reading') : label('choose') }}
      </button>
      <p v-if="error" role="alert">{{ error }}</p>
      <p v-else>{{ label('hint') }}</p>
      <div class="mark-examples">
        <button type="button" v-if="picture" :aria-pressed="draft.name === picture" @click="selectPicture(picture)">
          <img :src="picture" alt="" /><span :title="fileName">{{ fileName || label('local') }}</span>
        </button>
      </div>
    </div>
  </section>
</template>
<style scoped>
.mark-panel {
  color: rgb(var(--c-txt));
  font-size: 13px;
}
.mark-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}
.mark-tabs {
  display: flex;
  align-items: center;
  background: rgb(var(--c-txt) / 0.048);
  gap: 2px;
  padding: 3px;
  border-radius: 10px;
}
.mark-tabs button {
  min-width: 65px;
  height: 30px;
  padding: 0 11px;
  border-radius: 8px;
  color: rgb(var(--c-txt2));
  font-weight: 500;
}
.mark-tabs button:hover {
  color: rgb(var(--c-txt));
}
.mark-tabs button[aria-pressed='true'] {
  color: rgb(var(--c-txt));
  background: rgb(var(--c-surface));
  box-shadow:
    0 1px 3px rgb(24 24 27/0.12),
    0 0 0 1px rgb(24 24 27/0.03);
}
.mark-restore {
  border-radius: 6px;
  padding: 7px 6px;
  color: rgb(var(--c-txt3));
  font-size: 12px;
  white-space: nowrap;
}
.mark-restore:hover {
  color: rgb(var(--c-txt));
  background: rgb(var(--c-txt) / 0.04);
}
.mark-choices,
.mark-paints {
  display: grid;
  align-items: center;
  justify-items: center;
}
.mark-choices {
  grid-template-columns: repeat(9, minmax(0, 1fr));
  padding: 14px 0 8px;
  row-gap: 3px;
}
.mark-choices button,
.mark-paints button {
  display: grid;
  place-items: center;
  inline-size: 100%;
  max-width: 40px;
  height: 40px;
  border-radius: 10px;
}
.mark-choices button {
  color: rgb(var(--c-txt2));
}
.mark-choices button:hover,
.picture-choose:hover,
.mark-examples button:is(:hover, [aria-pressed='true']) {
  background: rgb(var(--c-txt) / 0.045);
  color: rgb(var(--c-txt));
}
.mark-choices button[aria-pressed='true'] {
  background: rgb(var(--c-txt) / 0.04);
  box-shadow: inset 0 0 0 1.5px rgb(var(--c-txt) / 0.76);
  color: rgb(var(--c-txt));
}
.mark-paints {
  grid-template-columns: repeat(8, minmax(0, 1fr));
}
.mark-paints span {
  display: grid;
  place-items: center;
  height: 22px;
  width: 22px;
  border-radius: 50%;
  background: currentColor;
}
.mark-paints :deep(svg) {
  color: light-dark(white, #22232a);
}
.mark-paints button[aria-pressed='true'] span {
  outline: 1.5px solid currentColor;
  outline-offset: 2px;
}
.mark-paints button:enabled:hover span {
  transform: scale(1.07);
}
.mark-paints:has(:disabled) {
  opacity: 0.4;
}
.mark-panel button:focus-visible {
  outline: 2px solid rgb(var(--c-accent));
  outline-offset: 1px;
}
.mark-picture {
  padding-top: 16px;
  text-align: center;
}
.mark-picture button {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  border-radius: 9px;
  min-height: 36px;
}
.picture-choose {
  border: 1px dashed rgb(var(--c-txt) / 0.28);
  width: 100%;
  font-weight: 500;
  min-height: 48px !important;
}
.mark-picture p {
  font-size: 12px;
  color: rgb(var(--c-txt3));
  margin: 9px auto;
}
.mark-picture [role='alert'] {
  color: rgb(var(--c-err));
}
.mark-examples {
  display: flex;
  justify-content: center;
  gap: 8px;
  flex-wrap: wrap;
}
.mark-examples button {
  min-width: 0;
  max-width: 100%;
  padding: 4px 9px;
  color: rgb(var(--c-txt2));
}
.mark-examples img {
  width: 22px;
  height: 22px;
  object-fit: contain;
  border-radius: 4px;
}
.mark-examples span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
@media (max-width: 472px) {
  .mark-tabs button {
    min-width: 0;
    height: 34px;
    padding-inline: 11px;
  }
  .mark-choices {
    grid-template-columns: repeat(5, minmax(0, 1fr));
    padding-top: 12px;
  }
  .mark-choices.line {
    grid-template-columns: repeat(6, minmax(0, 1fr));
  }
  .mark-paints span {
    width: 20px;
    height: 20px;
  }
  .mark-restore {
    padding-inline: 3px;
  }
  .mark-examples button {
    min-height: 40px;
  }
}
@media (max-width: 355px) {
  .mark-tabs button {
    padding-inline: 7px;
  }
  .mark-choices {
    padding: 7px 0 3px;
  }
  .mark-paints span {
    width: 18px;
    height: 18px;
  }
}
/* Give each tab the same footprint, keeping the name and actions in place. */
@media (min-height: 650px) {
  .mark-panel {
    --options-height: 145px;
  }
  .mark-choices {
    min-height: calc(var(--options-height) - 40px);
    align-content: space-evenly;
  }
  .mark-picture {
    min-height: var(--options-height);
  }
}
@media (max-width: 472px) and (min-height: 650px) {
  .mark-panel {
    --options-height: 186px;
  }
  .mark-picture {
    padding-top: 25px;
  }
  .mark-picture p {
    margin-block: 14px;
  }
}
</style>
