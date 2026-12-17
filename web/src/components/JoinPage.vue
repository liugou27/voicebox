<script setup lang="ts">
import {
  Check,
  Copy,
  Headphones,
  HeadphoneOff,
  Mic,
  MicOff,
  Radio,
  RefreshCw,
  Shuffle,
  Sparkles,
  Users,
  Volume2,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { fetchRoomSummary, type RoomSummary } from '../api'
import { AudioEngine, getMic, type Meter } from '../audio/AudioEngine'
import { loadPrefs, savePrefs, type VoiceMode } from '../prefs'
import { NICK_MAX, ROOM_RE, createRoomCode, normalizeNick, normalizeRoom, type JoinRequest } from '../room'

export interface JoinSubmitPayload extends JoinRequest {
  mode: VoiceMode
  sensitivity: number
  inputId: string
  cueEnabled: boolean
  preAudio?: AudioEngine
  preMic?: MediaStreamTrack | null
}

const props = defineProps<{ code: string; externalError?: string }>()
const emit = defineEmits<{ submit: [payload: JoinSubmitPayload] }>()

const prefs = loadPrefs()
const room = ref(props.code ? normalizeRoom(props.code) : '')
const nick = ref(prefs.nick)
const listenOnly = ref(false)
const mode = ref<VoiceMode>(prefs.mode)
const sensitivity = ref(prefs.sensitivity)
const inputId = ref(prefs.inputId)
const cueEnabled = ref(prefs.cueEnabled)
const error = ref('')
const copied = ref(false)

// 进房前实时房间人数预览
const summary = ref<RoomSummary | null>(null)
const summaryLoading = ref(false)
const summaryError = ref(false)

// 进房前麦克风试音状态
const testing = ref(false)
const testStarting = ref(false)
const testError = ref('')
const testLevel = ref(0)
const testSpeaking = ref(false)
const loopbackOn = ref(false)
const inputs = ref<MediaDeviceInfo[]>([])

let testAudio: AudioEngine | null = null
let testTrack: MediaStreamTrack | null = null
let testMeter: Meter | null = null
let stopMonitor: (() => void) | null = null
let summaryTimer: number | undefined
let summaryAbort: AbortController | null = null

const normalizedRoom = computed(() => normalizeRoom(room.value))
const normalizedNick = computed(() => normalizeNick(nick.value))
const valid = computed(
  () =>
    ROOM_RE.test(normalizedRoom.value) &&
    normalizedNick.value.length > 0 &&
    normalizedNick.value.length <= NICK_MAX &&
    !summary.value?.full,
)
const levelPct = computed(() => Math.min(100, Math.round(testLevel.value * 450)))
const thresholdPct = computed(() => Math.min(100, Math.round((sensitivity.value / 0.2) * 100)))

function create() {
  room.value = createRoomCode()
  history.replaceState(null, '', `/r/${room.value}`)
}

async function copyCodeLink() {
  if (!ROOM_RE.test(normalizedRoom.value)) return
  await navigator.clipboard.writeText(`${location.origin}/r/${normalizedRoom.value}`)
  copied.value = true
  window.setTimeout(() => (copied.value = false), 1500)
}

function stopMicTest(keepResources = false) {
  stopMonitor?.()
  stopMonitor = null
  loopbackOn.value = false
  testMeter?.stop()
  testMeter = null
  if (!keepResources) {
    testTrack?.stop()
    testTrack = null
    if (testAudio) {
      void testAudio.ctx.close()
      testAudio = null
    }
  }
  testing.value = false
  testLevel.value = 0
  testSpeaking.value = false
}

async function startMicTest() {
  if (testing.value) {
    stopMicTest(false)
    return
  }
  testError.value = ''
  if (!navigator.mediaDevices?.getUserMedia) {
    testError.value = '当前浏览器不支持麦克风采集，请用 Chrome、Edge 或 Safari 打开'
    return
  }
  testStarting.value = true
  try {
    const audio = await AudioEngine.create()
    const track = await getMic(inputId.value || undefined)
    testAudio = audio
    testTrack = track
    const actualId = track.getSettings().deviceId
    if (actualId) inputId.value = actualId

    const devices = await AudioEngine.devices()
    inputs.value = devices.inputs

    testMeter = audio.meterLocal(
      new MediaStream([track]),
      (s) => (testSpeaking.value = s),
      (lv) => (testLevel.value = lv),
    )
    audio.setThreshold(testMeter, sensitivity.value)
    testing.value = true
  } catch (err) {
    stopMicTest(false)
    testError.value = err instanceof Error ? err.message : '无法打开麦克风，请检查系统与浏览器权限'
  } finally {
    testStarting.value = false
  }
}

async function onInputChange(e: Event) {
  inputId.value = (e.target as HTMLSelectElement).value
  if (testing.value) {
    stopMicTest(false)
    await startMicTest()
  }
}

function toggleLoopback() {
  if (!testAudio || !testTrack) return
  if (loopbackOn.value) {
    stopMonitor?.()
    stopMonitor = null
    loopbackOn.value = false
  } else {
    stopMonitor = testAudio.startMonitor(new MediaStream([testTrack]))
    loopbackOn.value = true
  }
}

watch(sensitivity, (v) => {
  if (testAudio && testMeter) testAudio.setThreshold(testMeter, v)
})

watch(
  normalizedRoom,
  (code) => {
    if (summaryTimer !== undefined) window.clearTimeout(summaryTimer)
    summaryAbort?.abort()
    summaryError.value = false
    if (!ROOM_RE.test(code)) {
      summary.value = null
      summaryLoading.value = false
      return
    }
    summaryLoading.value = true
    summaryTimer = window.setTimeout(async () => {
      const ctrl = new AbortController()
      summaryAbort = ctrl
      try {
        summary.value = await fetchRoomSummary(code, ctrl.signal)
        summaryError.value = false
      } catch (err) {
        if ((err as Error).name !== 'AbortError') {
          summary.value = null
          summaryError.value = true
        }
      } finally {
        summaryLoading.value = false
      }
    }, 180)
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  if (summaryTimer !== undefined) window.clearTimeout(summaryTimer)
  summaryAbort?.abort()
  stopMicTest(false)
})

function submit() {
  error.value = ''
  const payload: JoinSubmitPayload = {
    room: normalizedRoom.value,
    nick: normalizedNick.value,
    listenOnly: listenOnly.value,
    mode: mode.value,
    sensitivity: sensitivity.value,
    inputId: inputId.value,
    cueEnabled: cueEnabled.value,
  }
  if (!ROOM_RE.test(payload.room)) {
    error.value = '房间码应为 10 位有效字母或数字'
    return
  }
  if (!payload.nick || payload.nick.length > NICK_MAX) {
    error.value = '昵称应为 1–24 个字符'
    return
  }
  savePrefs({
    nick: payload.nick,
    mode: payload.mode,
    sensitivity: payload.sensitivity,
    inputId: payload.inputId,
    cueEnabled: payload.cueEnabled,
  })
  // 若试音已经开启且非仅收听，直接复用已有 AudioEngine 和麦克风轨进房，避免二次弹窗。
  if (testing.value && testAudio) {
    const audio = testAudio
    const track = testTrack
    stopMicTest(true)
    testAudio = null
    testTrack = null
    if (payload.listenOnly) {
      track?.stop()
      payload.preAudio = audio
      payload.preMic = null
    } else {
      payload.preAudio = audio
      payload.preMic = track
    }
  }
  emit('submit', payload)
}
</script>

<template>
  <section class="mx-auto flex min-h-[calc(100vh-3rem)] max-w-4xl flex-col justify-center py-6">
    <div class="mb-8 flex items-center justify-between gap-4">
      <div class="flex items-center gap-3.5">
        <div
          class="flex h-12 w-12 items-center justify-center rounded-2xl bg-gradient-to-br from-indigo-500 to-emerald-500 text-white shadow-lg shadow-indigo-500/25"
        >
          <Headphones class="h-6 w-6" />
        </div>
        <div>
          <div class="flex items-center gap-2">
            <h1 class="text-2xl font-bold tracking-tight text-white">voicebox</h1>
            <span class="rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-0.5 text-xs font-medium text-emerald-300">
              WebRTC SFU
            </span>
          </div>
          <p class="mt-0.5 text-sm text-slate-400">免登录开黑语音房 · 低延迟原声转发 · 文字同步</p>
        </div>
      </div>
    </div>

    <div class="grid gap-6 lg:grid-cols-[1.15fr_1fr]">
      <!-- 左侧：入房表单与房间实时预览 -->
      <form
        class="flex flex-col justify-between gap-5 rounded-2xl border border-white/10 bg-[#121620] p-6 shadow-2xl"
        @submit.prevent="submit"
      >
        <div class="space-y-5">
          <div>
            <label for="nick-input" class="mb-2 block text-sm font-medium text-slate-200">昵称</label>
            <input
              id="nick-input"
              v-model="nick"
              data-testid="nick"
              :maxlength="NICK_MAX"
              autocomplete="nickname"
              placeholder="输入你的游戏 ID 或昵称"
              class="w-full rounded-xl border border-white/10 bg-[#0b0e14] px-3.5 py-2.5 text-sm text-white placeholder-slate-500 outline-none transition focus:border-indigo-500 focus:ring-2 focus:ring-indigo-500/25"
            />
          </div>

          <div>
            <label for="room-input" class="mb-2 block text-sm font-medium text-slate-200">房间码</label>
            <div class="flex gap-2">
              <input
                id="room-input"
                v-model="room"
                data-testid="room"
                maxlength="10"
                autocomplete="off"
                spellcheck="false"
                placeholder="10 位房间码，或点右侧生成"
                class="min-w-0 flex-1 rounded-xl border border-white/10 bg-[#0b0e14] px-3.5 py-2.5 font-mono text-sm uppercase tracking-wider text-white placeholder-slate-500 outline-none transition focus:border-indigo-500 focus:ring-2 focus:ring-indigo-500/25"
              />
              <button
                type="button"
                class="inline-flex items-center gap-1.5 rounded-xl border border-white/10 bg-[#1b2130] px-3.5 py-2.5 text-sm font-medium text-slate-200 transition hover:bg-[#232b3e]"
                @click="create"
              >
                <Shuffle class="h-4 w-4 text-indigo-400" />
                创建房间
              </button>
              <button
                v-if="ROOM_RE.test(normalizedRoom)"
                type="button"
                title="复制邀请链接"
                class="inline-flex items-center justify-center rounded-xl border border-white/10 bg-[#1b2130] px-3 py-2.5 text-slate-300 transition hover:bg-[#232b3e]"
                @click="copyCodeLink"
              >
                <Check v-if="copied" class="h-4 w-4 text-emerald-400" />
                <Copy v-else class="h-4 w-4" />
              </button>
            </div>

            <!-- 房间实时预览条 -->
            <div
              v-if="ROOM_RE.test(normalizedRoom)"
              class="mt-2.5 flex items-center justify-between rounded-xl border px-3 py-2 text-xs"
              :class="
                summary?.full
                  ? 'border-rose-500/30 bg-rose-500/10 text-rose-300'
                  : summary?.exists
                    ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-300'
                    : 'border-indigo-500/25 bg-indigo-500/10 text-indigo-200'
              "
            >
              <span class="flex items-center gap-2 font-medium">
                <RefreshCw v-if="summaryLoading" class="h-3.5 w-3.5 animate-spin" />
                <Users v-else class="h-3.5 w-3.5" />
                <template v-if="summaryLoading">正在查询房间人数…</template>
                <template v-else-if="summaryError">暂无房间预览，可直接尝试连入</template>
                <template v-else-if="summary?.full">房间已满（{{ summary.participantCount }}/{{ summary.maxRoomSize }} 人）</template>
                <template v-else-if="summary?.exists">
                  当前在线 {{ summary.participantCount }} / {{ summary.maxRoomSize }} 人
                </template>
                <template v-else>新房间 · 加入后将成为房主</template>
              </span>
              <span class="font-mono opacity-75">{{ normalizedRoom }}</span>
            </div>
          </div>

          <label
            class="flex cursor-pointer items-center justify-between rounded-xl border border-white/8 bg-[#0b0d13] px-3.5 py-2.5 text-sm transition hover:border-white/15"
          >
            <span class="flex items-center gap-2.5 text-slate-300">
              <HeadphoneOff v-if="listenOnly" class="h-4 w-4 text-amber-400" />
              <Headphones v-else class="h-4 w-4 text-slate-400" />
              <span>仅收听模式 <span class="text-xs text-slate-500">（不开麦，进房后仍可随时开麦）</span></span>
            </span>
            <input v-model="listenOnly" type="checkbox" class="h-4 w-4 accent-indigo-500" />
          </label>
        </div>

        <div class="space-y-3">
          <p
            v-if="error || externalError"
            class="rounded-xl border border-rose-500/30 bg-rose-500/10 px-3.5 py-2 text-sm text-rose-300"
            role="alert"
          >
            {{ error || externalError }}
          </p>
          <button
            class="flex w-full items-center justify-center gap-2 rounded-xl bg-indigo-600 px-4 py-3 text-sm font-semibold text-white shadow-lg shadow-indigo-600/25 transition hover:bg-indigo-500 disabled:cursor-not-allowed disabled:opacity-45"
            type="submit"
            :disabled="!valid"
          >
            <Sparkles class="h-4 w-4" />
            加入房间
          </button>
        </div>
      </form>

      <!-- 右侧：进房前音频调试面板 -->
      <aside class="flex flex-col justify-between gap-5 rounded-2xl border border-white/10 bg-[#121620] p-6 shadow-2xl">
        <div class="space-y-4">
          <div class="flex items-center justify-between">
            <h2 class="flex items-center gap-2 text-sm font-semibold text-white">
              <Radio class="h-4 w-4 text-emerald-400" />
              语音模式与进房前试音
            </h2>
            <span class="text-xs text-slate-400">偏好会自动记住</span>
          </div>

          <div class="grid grid-cols-3 gap-2">
            <button
              v-for="item in [
                { id: 'free', label: '自由麦', desc: '全时开启' },
                { id: 'vad', label: '语音激活', desc: '自动降噪门限' },
                { id: 'ptt', label: '按住说话', desc: '空格键触发' },
              ] as const"
              :key="item.id"
              type="button"
              class="rounded-xl border p-2.5 text-left transition"
              :class="
                mode === item.id
                  ? 'border-indigo-500 bg-indigo-500/15 text-white'
                  : 'border-white/8 bg-[#0b0e14] text-slate-300 hover:border-white/15'
              "
              @click="mode = item.id"
            >
              <div class="text-xs font-semibold">{{ item.label }}</div>
              <div class="mt-0.5 text-[11px] text-slate-400">{{ item.desc }}</div>
            </button>
          </div>

          <div v-if="inputs.length > 0">
            <label class="mb-1.5 block text-xs font-medium text-slate-400">输入麦克风</label>
            <select
              :value="inputId"
              class="w-full rounded-xl border border-white/10 bg-[#0b0e14] px-3 py-2 text-xs text-slate-200 outline-none focus:border-indigo-500"
              @change="onInputChange"
            >
              <option v-for="d in inputs" :key="d.deviceId" :value="d.deviceId">
                {{ d.label || `麦克风 (${d.deviceId.slice(0, 6)})` }}
              </option>
            </select>
          </div>

          <!-- 试音声浪条与门限指示 -->
          <div class="rounded-xl border border-white/8 bg-[#0b0e14] p-3.5">
            <div class="mb-2 flex items-center justify-between gap-2">
              <span class="flex items-center gap-1.5 text-xs font-medium text-slate-300">
                <Mic v-if="testing" class="h-3.5 w-3.5" :class="testSpeaking ? 'text-emerald-400' : 'text-slate-400'" />
                <MicOff v-else class="h-3.5 w-3.5 text-slate-500" />
                {{ testing ? (testSpeaking ? '检测到语音输入' : '麦克风待机中') : '未开启本地试音' }}
              </span>
              <div class="flex items-center gap-2">
                <button
                  v-if="testing"
                  type="button"
                  class="inline-flex items-center gap-1 rounded-lg border px-2 py-1 text-[11px] font-medium transition"
                  :class="
                    loopbackOn
                      ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300'
                      : 'border-white/10 bg-[#171c28] text-slate-300 hover:bg-[#1f2636]'
                  "
                  @click="toggleLoopback"
                >
                  <Volume2 class="h-3 w-3" />
                  {{ loopbackOn ? '耳返中' : '耳返试听' }}
                </button>
                <button
                  type="button"
                  :disabled="testStarting || listenOnly"
                  class="rounded-lg border px-2.5 py-1 text-xs font-medium transition disabled:opacity-45"
                  :class="
                    testing
                      ? 'border-rose-500/40 bg-rose-500/15 text-rose-300 hover:bg-rose-500/25'
                      : 'border-indigo-500/40 bg-indigo-500/15 text-indigo-300 hover:bg-indigo-500/25'
                  "
                  @click="startMicTest"
                >
                  {{ testStarting ? '启动中…' : testing ? '停止试音' : '测试麦克风' }}
                </button>
              </div>
            </div>

            <div class="relative h-3 w-full overflow-hidden rounded-full bg-slate-800/90">
              <div
                class="h-full rounded-full transition-[width] duration-75"
                :class="testSpeaking ? 'bg-gradient-to-r from-emerald-500 to-lime-400' : 'bg-indigo-400/70'"
                :style="{ width: `${levelPct}%` }"
              />
              <div
                v-if="mode === 'vad'"
                class="absolute top-0 bottom-0 w-0.5 bg-amber-400 shadow-[0_0_6px_rgba(251,191,36,0.9)]"
                :style="{ left: `${thresholdPct}%` }"
                title="语音激活门限"
              />
            </div>

            <div v-if="mode === 'vad'" class="mt-3 flex items-center gap-3 text-xs text-slate-400">
              <span class="shrink-0">灵敏度门限</span>
              <input
                v-model.number="sensitivity"
                type="range"
                min="0.005"
                max="0.2"
                step="0.005"
                class="h-1.5 flex-1 cursor-pointer accent-amber-400"
              />
              <span class="w-10 text-right font-mono text-[11px] text-amber-300">{{ Math.round(sensitivity * 1000) }}</span>
            </div>

            <p v-if="testError" class="mt-2 text-xs text-rose-400">{{ testError }}</p>
          </div>
        </div>

        <label class="flex cursor-pointer items-center justify-between border-t border-white/8 pt-3 text-xs text-slate-400">
          <span>开启成员进出与静音提示音</span>
          <input v-model="cueEnabled" type="checkbox" class="h-4 w-4 accent-indigo-500" />
        </label>
      </aside>
    </div>
  </section>
</template>
