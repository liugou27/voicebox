<script lang="ts">
// 收敛为硬件通路标记色：用于头像通道徽标和聊天气泡人名，高可读低刺眼。
const COLORS = ['#6ad1a6', '#e0a458', '#6fb2e8', '#e57b88', '#a896e8', '#c6c963', '#5ec2cc', '#d98f6c']

/** 昵称 -> 固定通道色 */
export function nameColor(name: string): string {
  let h = 0
  for (const c of name || '?') h = (h * 31 + c.charCodeAt(0)) >>> 0
  return COLORS[h % COLORS.length]
}
</script>

<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(defineProps<{ name: string; size?: number; speaking?: boolean }>(), {
  size: 38,
  speaking: false,
})

const initial = computed(() => (props.name.trim()[0] ?? '?').toUpperCase())
const tone = computed(() => nameColor(props.name))
const style = computed(() => ({
  width: `${props.size}px`,
  height: `${props.size}px`,
  fontSize: `${Math.round(props.size * 0.42)}px`,
  color: tone.value,
  backgroundColor: `color-mix(in srgb, ${tone.value} 14%, #111317)`,
  borderColor: props.speaking ? 'var(--color-speak)' : `color-mix(in srgb, ${tone.value} 34%, transparent)`,
}))
</script>

<template>
  <span
    class="relative inline-grid shrink-0 select-none place-items-center rounded-[9px] border font-semibold transition-[border-color,box-shadow] duration-150"
    :class="speaking && 'shadow-[0_0_0_2px_rgba(40,209,112,0.22)]'"
    :style="style"
    aria-hidden="true"
  >
    <span>{{ initial }}</span>
  </span>
</template>
