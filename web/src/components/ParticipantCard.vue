<script setup lang="ts">
import { Crown, HeadphoneOff, MicOff, UserX, Volume2, VolumeX } from 'lucide-vue-next'
import { computed, ref, type CSSProperties } from 'vue'
import type { Participant } from '../session/types'
import Avatar from '../ui/Avatar.vue'
import LevelMeter from '../ui/LevelMeter.vue'

const props = defineProps<{
  participant: Participant
  isSelf: boolean
  isHost: boolean
  canModerate: boolean
  speaking: boolean
  level: number
  initialVolume: number
  expanded: boolean
}>()

const emit = defineEmits<{ volume: [value: number]; mute: []; kick: []; toggle: [] }>()

const volume = ref(props.initialVolume)
let lastNonZero = props.initialVolume > 0 ? props.initialVolume : 1

const speakingNow = computed(() => props.speaking && !props.participant.muted && !props.participant.deafened)
const statusText = computed(() => {
  if (props.participant.deafened) return '已拒听'
  if (props.participant.muted) return '已静音'
  if (speakingNow.value) return '正在说话'
  return '麦待机'
})
const statusDotClass = computed(() => {
  if (props.participant.deafened) return 'bg-warn'
  if (props.participant.muted) return 'bg-danger'
  if (speakingNow.value) return 'bg-speak-text'
  return 'bg-ink-off'
})
const meterMuted = computed(() => props.participant.muted || props.participant.deafened || volume.value === 0)
const volumeStyle = computed(() => ({ '--p': `${(volume.value / 2) * 100}%` }) as CSSProperties)

function onSlider(e: Event) {
  const val = Number((e.target as HTMLInputElement).value)
  volume.value = val
  if (val > 0) lastNonZero = val
  emit('volume', val)
}

function toggleLocalMute() {
  if (volume.value > 0) {
    lastNonZero = volume.value
    volume.value = 0
  } else {
    volume.value = lastNonZero
  }
  emit('volume', volume.value)
}
</script>

<template>
  <article
    class="hw-panel flex flex-col justify-between gap-3 rounded-[10px] p-3.5 transition-[border-color,background-color] duration-150"
    :class="
      speakingNow
        ? 'border-speak/70 bg-speak-soft/65'
        : expanded
          ? 'border-line-strong bg-raised/70'
          : 'hover:border-white/20'
    "
    data-testid="card"
    :data-self="isSelf"
    :data-host="isHost"
    :data-id="participant.id"
  >
    <div class="flex items-start gap-3">
      <Avatar :name="participant.nick" :size="40" :speaking="speakingNow" />

      <div class="min-w-0 flex-1">
        <div class="flex items-center justify-between gap-2">
          <div class="flex min-w-0 items-center gap-1.5">
            <span
              class="truncate text-[14px] font-semibold leading-tight"
              :class="participant.muted || participant.deafened ? 'text-ink-2' : 'text-ink'"
            >
              {{ participant.nick }}
            </span>
            <Crown v-if="isHost" class="h-3.5 w-3.5 shrink-0 text-warn" aria-label="房主" />
            <span
              v-if="isSelf"
              class="shrink-0 rounded border border-line-strong bg-well px-1 py-px font-mono text-[10px] leading-tight text-ink-2"
            >
              我
            </span>
          </div>

          <div v-if="!isSelf" class="flex shrink-0 items-center gap-0.5">
            <button
              type="button"
              class="icon-btn icon-btn-sm"
              :class="volume === 0 ? 'text-danger' : expanded ? 'bg-white/10 text-ink' : 'text-ink-3'"
              :title="volume === 0 ? '取消本地静音' : '本地音量'"
              :aria-label="volume === 0 ? '取消本地静音' : '本地音量'"
              :aria-expanded="expanded"
              @click="emit('toggle')"
            >
              <VolumeX v-if="volume === 0" class="h-3.5 w-3.5" />
              <Volume2 v-else class="h-3.5 w-3.5" />
            </button>
            <template v-if="canModerate">
              <button
                type="button"
                class="icon-btn icon-btn-sm text-ink-3"
                title="静音"
                aria-label="静音"
                @click="emit('mute')"
              >
                <MicOff class="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                class="icon-btn icon-btn-sm icon-btn-danger text-ink-3"
                title="移出"
                aria-label="移出"
                @click="emit('kick')"
              >
                <UserX class="h-3.5 w-3.5" />
              </button>
            </template>
          </div>
        </div>

        <div class="mt-1 flex items-center justify-between gap-2 text-xs">
          <span
            class="flex min-w-0 items-center gap-1.5"
            :class="speakingNow ? 'text-speak-text' : participant.muted ? 'text-danger' : 'text-ink-3'"
          >
            <MicOff v-if="participant.muted" class="h-3 w-3 shrink-0" aria-hidden="true" />
            <HeadphoneOff v-else-if="participant.deafened" class="h-3 w-3 shrink-0 text-warn" aria-hidden="true" />
            <span v-else class="h-1.5 w-1.5 shrink-0 rounded-full" :class="statusDotClass" aria-hidden="true" />
            <span class="truncate">{{ statusText }}</span>
          </span>

          <span
            v-if="!isSelf && volume !== 1"
            class="shrink-0 font-mono text-[11px] tabular-nums"
            :class="volume === 0 ? 'text-danger' : 'text-ink-3'"
          >
            {{ Math.round(volume * 100) }}%
          </span>
        </div>
      </div>
    </div>

    <!-- 通道实时电平条：每个成员都能直接看清麦克风波形与静音锁死状态 -->
    <LevelMeter :level="level * 4.5" :speaking="speakingNow" :muted="meterMuted" :ticks="24" compact />

    <div
      v-if="!isSelf && expanded"
      class="hw-well flex items-center gap-2.5 rounded-md px-2.5 py-2"
    >
      <Volume2 class="h-3.5 w-3.5 shrink-0 text-ink-3" aria-hidden="true" />
      <input
        type="range"
        min="0"
        max="2"
        step="0.05"
        :value="volume"
        aria-label="音量"
        class="range"
        :style="volumeStyle"
        @input="onSlider"
      />
      <span class="w-9 shrink-0 text-right font-mono text-[11px] tabular-nums text-ink-2">
        {{ Math.round(volume * 100) }}%
      </span>
      <button type="button" class="btn btn-ghost btn-sm h-6 px-2 text-[11px]" @click="toggleLocalMute">
        {{ volume === 0 ? '恢复' : '静音' }}
      </button>
    </div>
  </article>
</template>
