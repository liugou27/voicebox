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
  modeBadge?: string
  initialVolume: number
  expanded: boolean
}>()

const emit = defineEmits<{ volume: [value: number]; mute: []; kick: []; toggle: [] }>()

const volume = ref(props.initialVolume)
let lastNonZero = props.initialVolume > 0 ? props.initialVolume : 1

const speakingNow = computed(() => props.speaking && !props.participant.muted && !props.participant.deafened)
const statusText = computed(() => {
  if (props.participant.deafened) return '已拒听'
  if (props.participant.muted) return '麦克风已静音'
  if (speakingNow.value) return '正在说话'
  return '安静待机'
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
    class="lounge-card flex flex-col justify-between gap-4 rounded-2xl p-4 transition-[background-color,box-shadow] duration-150"
    :class="
      speakingNow
        ? 'bg-[#1d2821] ring-1 ring-speak/60'
        : expanded
          ? 'bg-raised/85'
          : 'hover:bg-[#24211e]'
    "
    data-testid="card"
    :data-self="isSelf"
    :data-host="isHost"
    :data-id="participant.id"
  >
    <div class="flex items-start gap-3.5">
      <Avatar :name="participant.nick" :size="48" :speaking="speakingNow" />

      <div class="min-w-0 flex-1 pt-0.5">
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0">
            <div class="flex items-center gap-1.5">
              <span
                class="truncate text-[15px] font-semibold leading-snug"
                :class="participant.muted || participant.deafened ? 'text-ink-2' : 'text-ink'"
              >
                {{ participant.nick }}
              </span>
              <Crown v-if="isHost" class="h-3.5 w-3.5 shrink-0 text-warn" aria-label="房主" />
              <span
                v-if="isSelf"
                class="shrink-0 rounded-full bg-accent-soft px-2 py-0.5 text-[11px] font-medium leading-none text-accent-text"
              >
                我
              </span>
            </div>

            <div class="mt-1 flex items-center gap-1.5 text-xs">
              <MicOff v-if="participant.muted" class="h-3.5 w-3.5 shrink-0 text-danger" aria-hidden="true" />
              <HeadphoneOff
                v-else-if="participant.deafened"
                class="h-3.5 w-3.5 shrink-0 text-warn"
                aria-hidden="true"
              />
              <span
                v-else
                class="h-2 w-2 shrink-0 rounded-full transition-colors"
                :class="speakingNow ? 'bg-speak' : 'bg-ink-off'"
                aria-hidden="true"
              />
              <span
                class="truncate"
                :class="speakingNow ? 'text-speak-text' : participant.muted ? 'text-danger' : 'text-ink-3'"
              >
                {{ statusText }}
              </span>
            </div>
          </div>

          <!-- 房主房间管理区：单独位于卡片右上角，与下方个人音量调节视觉隔离 -->
          <div v-if="!isSelf && canModerate" class="flex shrink-0 items-center gap-1">
            <button
              type="button"
              class="icon-btn text-ink-3"
              title="房主静音此成员"
              aria-label="静音"
              @click="emit('mute')"
            >
              <MicOff class="h-4 w-4" />
            </button>
            <button
              type="button"
              class="icon-btn icon-btn-danger text-ink-3"
              title="移出房间"
              aria-label="移出"
              @click="emit('kick')"
            >
              <UserX class="h-4 w-4" />
            </button>
          </div>

          <span
            v-else-if="isSelf && modeBadge"
            class="shrink-0 rounded-full bg-well px-2.5 py-1 text-[11px] font-medium text-ink-2"
          >
            {{ modeBadge }}
          </span>
        </div>
      </div>
    </div>

    <!-- 实时声浪条 + 个人收听音量按钮（明确归属收听通道，不与房主权限混在一起） -->
    <div class="flex items-center gap-3">
      <LevelMeter class="flex-1" :level="level * 4.5" :speaking="speakingNow" :muted="meterMuted" compact />

      <button
        v-if="!isSelf"
        type="button"
        class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full px-2.5 text-xs tabular-nums transition-colors"
        :class="
          volume === 0
            ? 'bg-danger-soft text-danger'
            : expanded
              ? 'bg-accent-soft text-accent-text'
              : 'bg-well text-ink-2 hover:bg-raised hover:text-ink'
        "
        :title="volume === 0 ? '取消本地静音' : '调整我对 TA 的收听音量'"
        :aria-label="volume === 0 ? '取消本地静音' : '本地音量'"
        :aria-expanded="expanded"
        @click="emit('toggle')"
      >
        <VolumeX v-if="volume === 0" class="h-3.5 w-3.5" />
        <Volume2 v-else class="h-3.5 w-3.5" />
        <span>{{ Math.round(volume * 100) }}%</span>
      </button>
    </div>

    <div
      v-if="!isSelf && expanded"
      class="lounge-well flex items-center gap-2.5 rounded-xl px-3 py-2.5"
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
      <span class="w-10 shrink-0 text-right text-xs font-medium tabular-nums text-ink-2">
        {{ Math.round(volume * 100) }}%
      </span>
      <button type="button" class="btn btn-ghost btn-sm h-7 px-2.5 text-xs" @click="toggleLocalMute">
        {{ volume === 0 ? '恢复' : '屏蔽' }}
      </button>
    </div>
  </article>
</template>
