<script setup lang="ts">
import { Crown, HeadphoneOff, Mic, MicOff, UserX, Volume2, VolumeX } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import type { Participant } from '../session/types'

const AVATAR_GRADIENTS = [
  'from-indigo-500 to-blue-600',
  'from-emerald-500 to-teal-600',
  'from-amber-500 to-orange-600',
  'from-rose-500 to-pink-600',
  'from-violet-500 to-purple-600',
  'from-cyan-500 to-sky-600',
]

const props = defineProps<{
  participant: Participant
  isSelf: boolean
  isHost: boolean
  canModerate: boolean
  speaking: boolean
  level: number
  initialVolume: number
}>()

const emit = defineEmits<{ volume: [value: number]; mute: []; kick: [] }>()

const volume = ref(props.initialVolume)
let lastNonZero = props.initialVolume > 0 ? props.initialVolume : 1

const avatarClass = computed(() => {
  let hash = 0
  const seed = props.participant.nick || props.participant.id
  for (let i = 0; i < seed.length; i++) hash = (hash * 31 + seed.charCodeAt(i)) >>> 0
  return AVATAR_GRADIENTS[hash % AVATAR_GRADIENTS.length]
})

const initialChar = computed(() => (props.participant.nick.trim()[0] ?? '?').toUpperCase())
const levelPct = computed(() => Math.min(100, Math.round(props.level * 450)))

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
    class="relative flex flex-col justify-between gap-3 rounded-2xl border bg-[#141822] p-4 transition duration-150"
    :class="
      speaking && !participant.muted
        ? 'speaking-ring border-emerald-400/70 bg-[#161e26]'
        : 'border-white/8 hover:border-white/15'
    "
    data-testid="card"
    :data-self="isSelf"
    :data-host="isHost"
    :data-id="participant.id"
  >
    <div class="flex items-start justify-between gap-3">
      <div class="flex min-w-0 items-center gap-3">
        <div
          class="relative flex h-12 w-12 shrink-0 items-center justify-center rounded-2xl bg-gradient-to-br text-lg font-bold text-white shadow-inner"
          :class="avatarClass"
        >
          {{ initialChar }}
          <span
            v-if="speaking && !participant.muted"
            class="absolute -right-1 -bottom-1 flex h-4 w-4 items-center justify-center rounded-full bg-emerald-400 text-[#0b0d12] shadow"
          >
            <Mic class="h-2.5 w-2.5" />
          </span>
        </div>

        <div class="min-w-0">
          <div class="flex items-center gap-1.5">
            <strong class="truncate text-sm font-semibold text-white">{{ participant.nick }}</strong>
            <span
              v-if="isHost"
              class="inline-flex shrink-0 items-center gap-1 rounded-md border border-amber-400/30 bg-amber-400/10 px-1.5 py-0.5 text-[11px] font-medium text-amber-300"
            >
              <Crown class="h-3 w-3" />
              房主
            </span>
            <span
              v-if="isSelf"
              class="shrink-0 rounded-md border border-indigo-400/30 bg-indigo-500/15 px-1.5 py-0.5 text-[11px] font-medium text-indigo-300"
            >
              我
            </span>
          </div>
          <p class="mt-0.5 text-xs text-slate-400">
            <template v-if="participant.deafened">已拒听</template>
            <template v-else-if="participant.muted">已静音</template>
            <template v-else-if="speaking">正在说话</template>
            <template v-else>在线语音中</template>
          </p>
        </div>
      </div>

      <div class="flex shrink-0 items-center gap-1.5">
        <span
          v-if="participant.deafened"
          title="拒听"
          class="flex h-7 w-7 items-center justify-center rounded-lg bg-amber-500/15 text-amber-300"
        >
          <HeadphoneOff class="h-3.5 w-3.5" />
        </span>
        <span
          v-if="participant.muted"
          title="静音"
          class="flex h-7 w-7 items-center justify-center rounded-lg bg-rose-500/15 text-rose-300"
        >
          <MicOff class="h-3.5 w-3.5" />
        </span>
      </div>
    </div>

    <!-- 声浪指示条 -->
    <div class="h-1.5 w-full overflow-hidden rounded-full bg-slate-800/90">
      <div
        class="h-full rounded-full transition-[width] duration-75"
        :class="
          participant.muted
            ? 'bg-slate-600/40'
            : speaking
              ? 'bg-gradient-to-r from-emerald-500 to-lime-400'
              : 'bg-indigo-400/50'
        "
        :style="{ width: participant.muted ? '0%' : `${Math.max(speaking ? 18 : 0, levelPct)}%` }"
      />
    </div>

    <!-- 远端控制栏 -->
    <div v-if="!isSelf" class="flex items-center justify-between gap-2 pt-0.5">
      <div class="flex min-w-0 flex-1 items-center gap-2">
        <button
          type="button"
          :title="volume === 0 ? '取消本地静音' : '本地静音 TA'"
          class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg border border-white/8 bg-[#0c0f16] text-slate-300 transition hover:bg-[#1a2030]"
          @click="toggleLocalMute"
        >
          <VolumeX v-if="volume === 0" class="h-3.5 w-3.5 text-rose-400" />
          <Volume2 v-else class="h-3.5 w-3.5 text-slate-300" />
        </button>
        <input
          type="range"
          min="0"
          max="2"
          step="0.05"
          :value="volume"
          aria-label="音量"
          class="h-1.5 min-w-0 flex-1 cursor-pointer accent-indigo-500"
          @input="onSlider"
        />
        <span class="w-9 shrink-0 text-right font-mono text-[11px] text-slate-400">{{ Math.round(volume * 100) }}%</span>
      </div>

      <div v-if="canModerate" class="flex shrink-0 items-center gap-1">
        <button
          type="button"
          title="静音 TA"
          class="inline-flex items-center gap-1 rounded-lg border border-white/10 bg-[#1b202d] px-2 py-1 text-xs text-slate-200 transition hover:bg-[#252c3d]"
          @click="emit('mute')"
        >
          <MicOff class="h-3 w-3" />
          静音
        </button>
        <button
          type="button"
          title="移出房间"
          class="inline-flex items-center gap-1 rounded-lg border border-rose-500/25 bg-rose-500/10 px-2 py-1 text-xs text-rose-300 transition hover:bg-rose-500/20"
          @click="emit('kick')"
        >
          <UserX class="h-3 w-3" />
          移出
        </button>
      </div>
    </div>
  </article>
</template>
