<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { mapKey } from '../nav/keys'

const props = withDefaults(
  defineProps<{
    modelValue: number
    max: number
    step: number
    label: string
    buffered?: number
    focusId?: string
    /** true: as setas só ajustam depois de apertar OK (para não prender o foco no D-pad). */
    lockArrows?: boolean
  }>(),
  { buffered: 0, focusId: undefined, lockArrows: false },
)

const emit = defineEmits<{
  (e: 'change', v: number): void
  (e: 'scrub', v: number): void
}>()

const track = ref<HTMLElement | null>(null)
const dragging = ref<number | null>(null)
const editing = ref(false)

function toPct(v: number): number {
  if (props.max <= 0 || !isFinite(v)) return 0
  const f = v / props.max
  return Math.round(Math.min(1, Math.max(0, f)) * 1000) / 10
}

const pct = computed(() => toPct(dragging.value !== null ? dragging.value : props.modelValue))
const bufPct = computed(() => toPct(props.buffered))

function valueAt(clientX: number): number {
  const el = track.value
  if (!el) return 0
  const r = el.getBoundingClientRect()
  if (r.width <= 0) return 0
  const f = (clientX - r.left) / r.width
  return Math.min(1, Math.max(0, f)) * props.max
}

function onKey(e: KeyboardEvent): void {
  const k = mapKey(e)
  if (k !== 'left' && k !== 'right') return
  if (props.lockArrows && !editing.value) return
  e.preventDefault()
  e.stopPropagation()
  const dir = k === 'left' ? -1 : 1
  const next = Math.min(props.max, Math.max(0, props.modelValue + dir * props.step))
  emit('change', next)
}

function onClick(): void {
  // OK (ou clique) em um slider travado liga/desliga o modo de ajuste.
  if (props.lockArrows) editing.value = !editing.value
}

function startDrag(x: number): void {
  const v = valueAt(x)
  dragging.value = v
  emit('scrub', v)
}
function moveDrag(x: number): void {
  if (dragging.value === null) return
  const v = valueAt(x)
  dragging.value = v
  emit('scrub', v)
}
function endDrag(): void {
  if (dragging.value === null) return
  const v = dragging.value
  dragging.value = null
  emit('change', v)
}

function onMouseMove(e: MouseEvent): void {
  moveDrag(e.clientX)
}
function onMouseUp(): void {
  window.removeEventListener('mousemove', onMouseMove)
  window.removeEventListener('mouseup', onMouseUp)
  endDrag()
}
function onMouseDown(e: MouseEvent): void {
  e.preventDefault()
  ;(e.currentTarget as HTMLElement).focus()
  startDrag(e.clientX)
  window.addEventListener('mousemove', onMouseMove)
  window.addEventListener('mouseup', onMouseUp)
}
function onTouchStart(e: TouchEvent): void {
  if (e.touches.length > 0) startDrag(e.touches[0].clientX)
}
function onTouchMove(e: TouchEvent): void {
  if (e.touches.length > 0) {
    e.preventDefault()
    moveDrag(e.touches[0].clientX)
  }
}
function onTouchEnd(): void {
  endDrag()
}

onBeforeUnmount(() => {
  window.removeEventListener('mousemove', onMouseMove)
  window.removeEventListener('mouseup', onMouseUp)
})
</script>

<template>
  <div
    class="slider focusable"
    :class="{ 'is-editing': editing }"
    data-focusable
    tabindex="0"
    role="slider"
    :aria-label="label"
    aria-valuemin="0"
    :aria-valuemax="Math.round(max)"
    :aria-valuenow="Math.round(modelValue)"
    :data-focus-id="focusId"
    @keydown="onKey"
    @click="onClick"
    @blur="editing = false"
    @mousedown="onMouseDown"
    @touchstart="onTouchStart"
    @touchmove="onTouchMove"
    @touchend="onTouchEnd"
  >
    <div ref="track" class="slider-track">
      <div class="slider-buffer" :style="{ width: bufPct + '%' }"></div>
      <div class="slider-fill" :style="{ width: pct + '%' }"></div>
      <div class="slider-thumb" :style="{ left: pct + '%' }"></div>
    </div>
  </div>
</template>
