<script setup lang="ts">
import { computed } from 'vue'

// level、threshold 均为 0–1。
const props = withDefaults(
  defineProps<{
    level: number
    speaking?: boolean
    threshold?: number
    ticks?: number
    muted?: boolean
    compact?: boolean
  }>(),
  { speaking: false, threshold: undefined, ticks: 40, muted: false, compact: false },
)

const clamp = (v: number) => Math.min(1, Math.max(0, v))
const lit = computed(() => (props.muted ? 0 : Math.round(clamp(props.level) * props.ticks)))
const markPct = computed(() =>
  props.threshold === undefined ? null : Math.min(98, Math.max(2, clamp(props.threshold) * 100)),
)

function toneClass(index: number): string {
  if (index > lit.value) return ''
  const ratio = index / props.ticks
  if (ratio > 0.9) return 'lit-clip'
  if (ratio > 0.72) return 'lit-hot'
  return props.speaking ? 'lit-speak' : 'lit-idle'
}
</script>

<template>
  <div
    class="meter"
    :class="compact && 'is-compact'"
    role="meter"
    aria-label="麦克风音量"
    :aria-valuenow="Math.round(clamp(level) * 100)"
    aria-valuemin="0"
    aria-valuemax="100"
  >
    <span v-for="i in ticks" :key="i" class="tick" :class="toneClass(i)" />
    <span v-if="markPct !== null" class="needle" :style="{ left: `${markPct}%` }" aria-hidden="true" />
  </div>
</template>

<style scoped>
.meter {
  position: relative;
  display: flex;
  align-items: center;
  height: 10px;
  gap: 2px;
  padding: 2px;
  border-radius: 4px;
  background-color: var(--color-well);
  border: 1px solid var(--color-line);
}
.meter.is-compact {
  height: 7px;
  gap: 1.5px;
  padding: 1.5px;
}
.tick {
  flex: 1;
  height: 100%;
  border-radius: 1px;
  background-color: rgb(255 255 255 / 7%);
  transition: background-color 0.05s linear;
}
.tick.lit-idle {
  background-color: #9ba5b8;
}
.tick.lit-speak {
  background-color: var(--color-speak-text);
}
.tick.lit-hot {
  background-color: var(--color-warn);
}
.tick.lit-clip {
  background-color: var(--color-danger);
}
.needle {
  position: absolute;
  top: -2px;
  bottom: -2px;
  width: 2px;
  border-radius: 1px;
  background-color: var(--color-warn);
  transform: translateX(-50%);
  pointer-events: none;
}
</style>
