<script setup lang="ts">
import { computed } from 'vue'

// level、threshold 均为 0–1。不使用像素方格示波器，采用温润的连续声浪胶囊条。
const props = withDefaults(
  defineProps<{
    level: number
    speaking?: boolean
    threshold?: number
    muted?: boolean
    compact?: boolean
  }>(),
  { speaking: false, threshold: undefined, muted: false, compact: false },
)

const clamp = (v: number) => Math.min(1, Math.max(0, v))
const pct = computed(() => (props.muted ? 0 : Math.round(clamp(props.level) * 100)))
const markPct = computed(() =>
  props.threshold === undefined ? null : Math.min(96, Math.max(4, clamp(props.threshold) * 100)),
)
const fillColor = computed(() => {
  if (pct.value > 88) return 'var(--color-danger)'
  if (props.speaking) return 'var(--color-speak)'
  return 'var(--color-warn)'
})
</script>

<template>
  <div
    class="meter"
    :class="compact && 'is-compact'"
    role="meter"
    aria-label="麦克风音量"
    :aria-valuenow="pct"
    aria-valuemin="0"
    aria-valuemax="100"
  >
    <div
      class="meter-fill"
      :style="{ width: `${pct}%`, backgroundColor: fillColor }"
    />
    <span
      v-if="markPct !== null"
      class="meter-pin"
      :style="{ left: `${markPct}%` }"
      aria-hidden="true"
    />
  </div>
</template>

<style scoped>
.meter {
  position: relative;
  height: 8px;
  width: 100%;
  border-radius: 999px;
  background-color: var(--color-well);
  box-shadow: inset 0 1px 2px rgb(0 0 0 / 28%);
}
.meter.is-compact {
  height: 6px;
}
.meter-fill {
  height: 100%;
  border-radius: 999px;
  transition:
    width 0.08s ease-out,
    background-color 0.14s ease-out;
}
.meter-pin {
  position: absolute;
  top: -3px;
  bottom: -3px;
  width: 4px;
  border-radius: 999px;
  background-color: var(--color-warn);
  transform: translateX(-50%);
  box-shadow: 0 0 0 1.5px var(--color-surface);
  pointer-events: none;
}
</style>
