<script setup lang="ts">
import { Check, Dices, Headphones, Link2, Mic, MicOff, Volume2 } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch, type CSSProperties } from 'vue'
import { fetchRoomSummary, type RoomSummary } from '../api'
import { AudioEngine, getMic, type Meter } from '../audio/AudioEngine'
import { loadPrefs, savePrefs, type VoiceMode } from '../prefs'
import { NICK_MAX, ROOM_RE, createRoomCode, normalizeNick, normalizeRoom, type JoinRequest } from '../room'
import LevelMeter from '../ui/LevelMeter.vue'
import Segmented from '../ui/Segmented.vue'

export interface JoinSubmitPayload extends JoinRequest {
  mode: VoiceMode
  sensitivity: number
  inputId: string
  cueEnabled: boolean
  preAudio?: AudioEngine
  preMic?: MediaStreamTrack | null
}

const MODES: { value: VoiceMode; label: string; hint: string }[] = [
  { value: 'free', label: '自由麦', hint: '全程拾音发送，适合安静室内。' },
  { value: 'vad', label: '语音激活', hint: '电平越过琥珀门限自动开麦，回落 300 ms 后闭麦。' },
  { value: 'ptt', label: '按住说话', hint: '按住指定按键才拾音（默认 Space）。' },
]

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
const nickInput = ref<HTMLInputElement | null>(null)
const roomInput = ref<HTMLInputElement | null>(null)

const roomValid = computed(() => ROOM_RE.test(normalizedRoom.value))
const modeHint = computed(() => MODES.find((m) => m.value === mode.value)?.hint ?? '')
const summaryText = computed(() => {
  if (!roomValid.value) return '填入 10 位房间码，或随机创建'
  if (summaryLoading.value) return '查询房间状态中…'
  if (summaryError.value) return '暂无预览，可直接连入'
  if (summary.value?.full) {
    return `房间已满（${summary.value.participantCount}/${summary.value.maxRoomSize} 人）`
  }
  if (summary.value?.exists) {
    return `当前在线 ${summary.value.participantCount} / ${summary.value.maxRoomSize} 人`
  }
  return '空房可用 · 加入后成为房主'
})
const summaryTone = computed(() => {
  if (!roomValid.value || summaryError.value) return 'text-ink-3'
  if (summaryLoading.value) return 'text-ink-2'
  if (summary.value?.full) return 'text-danger'
  if (summary.value?.exists) return 'text-speak-text'
  return 'text-ink-2'
})
const sensitivityStyle = computed(
  () => ({ '--p': `${((sensitivity.value - 0.005) / 0.195) * 100}%` }) as CSSProperties,
)

function create() {
  room.value = createRoomCode()
  history.replaceState(null, '', `/r/${room.value}`)
}

async function copyCodeLink() {
  if (!roomValid.value) return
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
    testError.value = '当前浏览器不支持麦克风采集，请使用 Chrome、Edge 或 Safari'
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

onMounted(() => {
  if (roomValid.value && !nick.value) {
    nickInput.value?.focus()
  }
})

onBeforeUnmount(() => {
  if (summaryTimer !== undefined) window.clearTimeout(summaryTimer)
  summaryAbort?.abort()
  stopMicTest(false)
})

function submit() {
  error.value = ''
  const code = normalizedRoom.value
  const name = normalizedNick.value
  // 缺什么就提示并聚焦到那个输入框，按钮不禁用。
  if (!name) {
    error.value = '先填一个昵称，队友才知道是谁'
    nickInput.value?.focus()
    return
  }
  if (name.length > NICK_MAX) {
    error.value = '昵称应为 1–24 个字符'
    nickInput.value?.focus()
    return
  }
  if (!ROOM_RE.test(code)) {
    error.value = '房间码应为 10 位有效字母或数字'
    roomInput.value?.focus()
    return
  }
  const payload: JoinSubmitPayload = {
    room: code,
    nick: name,
    listenOnly: listenOnly.value,
    mode: mode.value,
    sensitivity: sensitivity.value,
    inputId: inputId.value,
    cueEnabled: cueEnabled.value,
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
  <div class="flex min-h-dvh flex-col items-center justify-center bg-bg px-4 py-6">
    <section class="hw-panel animate-rise w-full max-w-[468px] overflow-hidden rounded-[11px]">
      <!-- 顶部机架标头栏：无悬浮多余页眉，功能紧收在壳内 -->
      <header class="flex items-center justify-between gap-3 border-b border-line bg-well/65 px-4 py-3">
        <div class="flex items-center gap-2.5">
          <span
            class="h-2 w-2 rounded-full transition-colors"
            :class="roomValid && summary?.exists && !summary?.full ? 'bg-speak' : 'bg-ink-off'"
            aria-hidden="true"
          />
          <span class="text-[14px] font-semibold tracking-tight text-ink">voicebox</span>
          <span class="text-xs text-ink-3">/ 免登录开黑语音</span>
        </div>

        <button
          v-if="roomValid"
          type="button"
          class="btn btn-ghost btn-sm -mr-1.5 text-ink-2"
          @click="copyCodeLink"
        >
          <Check v-if="copied" class="h-3.5 w-3.5 text-speak-text" />
          <Link2 v-else class="h-3.5 w-3.5" />
          <span>{{ copied ? '已复制链接' : '复制邀请' }}</span>
        </button>
      </header>

      <form class="space-y-4 p-4 sm:p-5" @submit.prevent="submit">
        <!-- 1. 房间识别与实时席位预览 -->
        <div class="space-y-2">
          <div class="flex items-center justify-between gap-3">
            <label for="room-input" class="text-[13px] font-medium text-ink-2">房间码</label>
            <div class="flex items-center gap-2 text-xs tabular-nums" :class="summaryTone" data-testid="room-summary">
              <div
                v-if="roomValid && summary?.exists"
                class="flex items-center gap-0.5"
                aria-hidden="true"
              >
                <span
                  v-for="slot in summary.maxRoomSize"
                  :key="slot"
                  class="h-2 w-1 rounded-[1px]"
                  :class="
                    slot <= summary.participantCount
                      ? summary.full
                        ? 'bg-danger'
                        : 'bg-speak-text'
                      : 'bg-white/10'
                  "
                />
              </div>
              <span>{{ summaryText }}</span>
            </div>
          </div>

          <div class="flex gap-2">
            <input
              id="room-input"
              ref="roomInput"
              v-model="room"
              data-testid="room"
              maxlength="10"
              autocomplete="off"
              spellcheck="false"
              placeholder="输入 10 位房间码"
              class="field flex-1 font-mono text-[14px] font-semibold uppercase tracking-[0.14em] placeholder:font-sans placeholder:text-[13px] placeholder:font-normal placeholder:normal-case placeholder:tracking-normal"
              aria-describedby="join-error"
            />
            <button type="button" class="btn btn-secondary shrink-0" @click="create">
              <Dices class="h-3.5 w-3.5 text-ink-2" />
              <span>创建房间</span>
            </button>
          </div>
        </div>

        <!-- 2. 昵称 -->
        <div class="space-y-2">
          <label for="nick-input" class="block text-[13px] font-medium text-ink-2">昵称</label>
          <input
            id="nick-input"
            ref="nickInput"
            v-model="nick"
            data-testid="nick"
            :maxlength="NICK_MAX"
            autocomplete="nickname"
            placeholder="你的游戏 ID 或队友称呼"
            class="field"
            aria-describedby="join-error"
          />
        </div>

        <!-- 3. 内嵌声学准备井：模式选择 + 实时试音 + VAD 刻度线 -->
        <div class="hw-well space-y-3 rounded-lg p-3.5">
          <div class="space-y-1.5">
            <div class="flex items-center justify-between gap-2">
              <span class="text-xs font-medium text-ink-2">拾音模式</span>
              <span class="text-[11px] text-ink-3">设置自动记忆</span>
            </div>
            <Segmented v-model="mode" :options="MODES" aria-label="语音模式" />
            <p class="text-[11px] text-ink-3">{{ modeHint }}</p>
          </div>

          <div class="space-y-2.5 pt-1">
            <div class="flex items-center justify-between gap-2">
              <span
                class="flex items-center gap-1.5 text-xs font-medium"
                :class="testSpeaking ? 'text-speak-text' : testing ? 'text-ink' : 'text-ink-3'"
              >
                <Mic v-if="testing" class="h-3.5 w-3.5" />
                <MicOff v-else class="h-3.5 w-3.5" />
                {{ testing ? (testSpeaking ? '正在拾音' : '麦克风待机') : '进房前试音' }}
              </span>

              <div class="flex items-center gap-1.5">
                <button
                  v-if="testing"
                  type="button"
                  class="btn btn-sm"
                  :class="loopbackOn ? 'btn-signal' : 'btn-ghost'"
                  @click="toggleLoopback"
                >
                  <Volume2 class="h-3.5 w-3.5" />
                  <span>{{ loopbackOn ? '耳返中' : '耳返' }}</span>
                </button>
                <button
                  type="button"
                  class="btn btn-sm"
                  :class="testing ? 'btn-danger' : 'btn-secondary'"
                  :disabled="testStarting || listenOnly"
                  @click="startMicTest"
                >
                  {{ testStarting ? '启动中…' : testing ? '停止试音' : '测试麦克风' }}
                </button>
              </div>
            </div>

            <select
              v-if="inputs.length > 0"
              id="input-select"
              :value="inputId"
              aria-label="麦克风输入设备"
              class="field h-8 text-xs"
              @change="onInputChange"
            >
              <option v-for="d in inputs" :key="d.deviceId" :value="d.deviceId">
                {{ d.label || `麦克风 (${d.deviceId.slice(0, 6)})` }}
              </option>
            </select>

            <LevelMeter
              :level="testLevel * 4.5"
              :speaking="testSpeaking"
              :threshold="mode === 'vad' ? sensitivity / 0.2 : undefined"
              :muted="!testing"
              :ticks="38"
            />

            <div v-if="mode === 'vad'" class="flex items-center gap-3 pt-0.5">
              <span class="shrink-0 text-[11px] text-ink-3">激活门限</span>
              <input
                v-model.number="sensitivity"
                type="range"
                min="0.005"
                max="0.2"
                step="0.005"
                aria-label="语音激活灵敏度"
                class="range"
                :style="sensitivityStyle"
              />
              <span class="w-8 shrink-0 text-right font-mono text-[11px] tabular-nums text-ink-2">
                {{ Math.round(sensitivity * 1000) }}
              </span>
            </div>

            <p v-if="testError" class="text-xs text-danger" role="alert">{{ testError }}</p>
          </div>
        </div>

        <!-- 4. 双联机械开关条：不堆砌长描述与横向分割线 -->
        <div class="grid grid-cols-2 gap-2">
          <label
            class="hw-well flex cursor-pointer items-center justify-between gap-2 rounded-lg px-3 py-2.5 transition-colors hover:border-line-strong"
          >
            <span class="min-w-0">
              <span class="flex items-center gap-1.5 text-xs font-medium text-ink">
                <Headphones class="h-3.5 w-3.5 text-ink-2" aria-hidden="true" />
                仅收听
              </span>
              <span class="mt-0.5 block truncate text-[11px] text-ink-3">不开麦进房</span>
            </span>
            <input v-model="listenOnly" type="checkbox" class="switch" />
          </label>

          <label
            class="hw-well flex cursor-pointer items-center justify-between gap-2 rounded-lg px-3 py-2.5 transition-colors hover:border-line-strong"
          >
            <span class="min-w-0">
              <span class="flex items-center gap-1.5 text-xs font-medium text-ink">
                <Volume2 class="h-3.5 w-3.5 text-ink-2" aria-hidden="true" />
                提示音
              </span>
              <span class="mt-0.5 block truncate text-[11px] text-ink-3">进出/开关麦</span>
            </span>
            <input v-model="cueEnabled" type="checkbox" class="switch" />
          </label>
        </div>

        <p
          v-if="error || externalError"
          id="join-error"
          class="animate-rise rounded-md border border-danger/35 bg-danger-soft px-3 py-2 text-xs text-danger"
          role="alert"
        >
          {{ error || externalError }}
        </p>

        <button class="btn btn-primary btn-lg w-full" type="submit" :disabled="summary?.full">
          加入房间
        </button>
      </form>
    </section>
  </div>
</template>
