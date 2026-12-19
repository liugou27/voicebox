<script lang="ts">
// 温暖有亲和力的个人开黑色彩体系，摆脱发乌工具风。
const COLORS = ['#eb6e4b', '#e6ac3f', '#4ed48a', '#5ec2b6', '#e2819b', '#a892e6', '#d89b52', '#73a8e5']

/** 昵称 -> 固定个人色 */
export function nameColor(name: string): string {
  let h = 0
  for (const c of name || '?') h = (h * 31 + c.charCodeAt(0)) >>> 0
  return COLORS[h % COLORS.length]
}
</script>

<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(defineProps<{ name: string; size?: number; speaking?: boolean }>(), {
  size: 44,
  speaking: false,
})

const initial = computed(() => (props.name.trim()[0] ?? '?').toUpperCase())
const tone = computed(() => nameColor(props.name))
const style = computed(() => ({
  width: `${props.size}px`,
  height: `${props.size}px`,
  fontSize: `${Math.round(props.size * 0.42)}px`,
  color: '#fffaf5',
  backgroundColor: `color-mix(in srgb, ${tone.value} 72%, #241f1c)`,
}))
</script>

<template>
  <span
    class="relative inline-grid shrink-0 select-none place-items-center rounded-full font-semibold transition-[box-shadow,transform] duration-150"
    :class="speaking ? 'ring-2 ring-speak ring-offset-2 ring-offset-surface' : 'ring-1 ring-white/10'"
    :style="style"
    aria-hidden="true"
  >
    <span>{{ initial }}</span>
  </span>
</template>
