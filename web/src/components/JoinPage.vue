<script setup lang="ts">
import { Check, Dices, Headphones, Link2, Mic, MicOff, Sparkles, Volume2 } from 'lucide-vue-next'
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
  { value: 'free', label: '自由麦', hint: '全程开麦，适合戴耳机或安静环境。' },
  { value: 'vad', label: '语音激活', hint: '声音越过琥珀刻度线自动开麦，回落 300 ms 闭麦。' },
  { value: 'ptt', label: '按住说话', hint: '按住键盘快捷键才发声，默认 Space。' },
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
const groupedRoom = computed(() =>
  roomValid.value ? `${normalizedRoom.value.slice(0, 5)} ${normalizedRoom.value.slice(5)}` : '',
)
const modeHint = computed(() => MODES.find((m) => m.value === mode.value)?.hint ?? '')
const summaryText = computed(() => {
  if (!roomValid.value) return '点下面随机创建房间，或直接粘贴群里的邀请链接'
  if (summaryLoading.value) return '正在确认房间席位…'
  if (summaryError.value) return '暂时无法预览人数，可直接尝试加入'
  if (summary.value?.full) {
    return `房间已满（${summary.value.participantCount}/${summary.value.maxRoomSize} 人）`
  }
  if (summary.value?.exists) {
    return `当前在线 ${summary.value.participantCount} / ${summary.value.maxRoomSize} 人`
  }
  return '空房可用 · 你将成为房主'
})
const summaryTone = computed(() => {
  if (!roomValid.value || summaryError.value) return 'text-ink-2'
  if (summaryLoading.value) return 'text-ink-2'
  if (summary.value?.full) return 'text-danger'
  if (summary.value?.exists) return 'text-speak-text'
  return 'text-amber-200/90'
})
const sensitivityStyle = computed(
  () => ({ '--p': `${((sensitivity.value - 0.005) / 0.195) * 100}%` }) as CSSProperties,
)

function onRoomInput(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  // 若粘贴整段链接或带口述空格/中文的邀请消息，自动清洗提取出 10 位房间码，避免被截断。
  const cleaned = normalizeRoom(raw)
  if (ROOM_RE.test(cleaned) && cleaned !== raw) {
    room.value = cleaned
    history.replaceState(null, '', `/r/${cleaned}`)
  } else {
    room.value = raw
  }
}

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
    error.value = '请填写 10 位有效房间码，或粘贴房间链接'
    roomInput.value?.focus()
    return
  }
  room.value = code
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
  <div class="flex min-h-dvh items-center justify-center bg-bg px-4 py-6 sm:px-6">
    <div class="animate-rise grid w-full max-w-[840px] gap-6 lg:grid-cols-[0.88fr_1.12fr] lg:items-center lg:gap-9">
      <!-- 左侧：客厅包厢邀约台（无生硬框线，强调氛围与即时房间状态） -->
      <div class="flex flex-col justify-between gap-5 px-1">
        <div>
          <div class="flex items-center gap-2.5">
            <span class="h-2.5 w-2.5 rounded-full bg-accent" aria-hidden="true" />
            <span class="text-[18px] font-bold tracking-tight text-ink">voicebox</span>
          </div>
          <h1 class="mt-3 text-[26px] font-bold leading-snug tracking-tight text-ink sm:text-[30px]">
            甩一条链接，<br class="hidden lg:inline" />拉队友进房就聊
          </h1>
          <p class="mt-2.5 max-w-[34ch] text-[14px] leading-relaxed text-ink-2">
            免注册、不装客户端，浏览器点开直接语音。打游戏开黑时挂在副屏，余光就能看清谁在说话。
          </p>
        </div>

        <!-- 房间入场票根预览 -->
        <div class="lounge-well rounded-2xl p-4 sm:p-5">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-medium text-ink-3">当前房间</span>
            <button
              v-if="roomValid"
              type="button"
              class="btn btn-ghost btn-sm -mr-2 text-ink-2"
              @click="copyCodeLink"
            >
              <Check v-if="copied" class="h-3.5 w-3.5 text-speak-text" />
              <Link2 v-else class="h-3.5 w-3.5" />
              <span>{{ copied ? '链接已复制' : '复制邀请链接' }}</span>
            </button>
          </div>

          <div v-if="roomValid" class="mt-2 font-mono text-[26px] font-bold tracking-[0.1em] text-ink">
            {{ groupedRoom }}
          </div>
          <div v-else class="mt-2 flex items-center justify-between gap-3">
            <span class="text-[15px] font-medium text-ink-2">还没有房间码？</span>
            <button type="button" class="btn btn-secondary btn-sm shrink-0" @click="create">
              <Sparkles class="h-3.5 w-3.5 text-warn" />
              <span>一键生成</span>
            </button>
          </div>

          <div class="mt-3 flex items-center gap-2.5 text-[13px]" :class="summaryTone" data-testid="room-summary">
            <div
              v-if="roomValid && summary?.exists"
              class="flex items-center gap-1"
              aria-hidden="true"
            >
              <span
                v-for="slot in summary.maxRoomSize"
                :key="slot"
                class="h-2 w-2 rounded-full transition-colors"
                :class="
                  slot <= summary.participantCount
                    ? summary.full
                      ? 'bg-danger'
                      : 'bg-speak'
                    : 'bg-raised'
                "
              />
            </div>
            <span v-else class="h-2 w-2 shrink-0 rounded-full bg-current opacity-80" aria-hidden="true" />
            <span>{{ summaryText }}</span>
          </div>
        </div>
      </div>

      <!-- 右侧：快捷进房面板（先写昵称秒进，下方备好暖色试音台） -->
      <section class="lounge-card rounded-2xl p-5 sm:p-6">
        <form class="space-y-4" @submit.prevent="submit">
          <div class="space-y-1.5">
            <label for="nick-input" class="block text-[13px] font-medium text-ink-2">昵称</label>
            <input
              id="nick-input"
              ref="nickInput"
              v-model="nick"
              data-testid="nick"
              :maxlength="NICK_MAX"
              autocomplete="nickname"
              placeholder="队友怎么叫你（如 老王）"
              class="field"
              aria-describedby="join-error"
            />
          </div>

          <div class="space-y-1.5">
            <label for="room-input" class="block text-[13px] font-medium text-ink-2">房间码或邀请链接</label>
            <div class="flex gap-2">
              <input
                id="room-input"
                ref="roomInput"
                :value="room"
                data-testid="room"
                autocomplete="off"
                spellcheck="false"
                placeholder="粘贴链接或 10 位房间码"
                class="field flex-1 font-mono text-[14px] font-semibold uppercase tracking-[0.08em] placeholder:font-sans placeholder:text-[13px] placeholder:font-normal placeholder:normal-case placeholder:tracking-normal"
                aria-describedby="join-error"
                @input="onRoomInput"
              />
              <button type="button" class="btn btn-secondary h-[42px] shrink-0" @click="create">
                <Dices class="h-4 w-4 text-ink-2" />
                <span>创建房间</span>
              </button>
            </div>
          </div>

          <p
            v-if="error || externalError"
            id="join-error"
            class="animate-rise rounded-xl bg-danger-soft px-3.5 py-2.5 text-[13px] text-danger"
            role="alert"
          >
            {{ error || externalError }}
          </p>

          <button class="btn btn-primary btn-lg w-full" type="submit" :disabled="summary?.full">
            加入房间
          </button>

          <!-- 内凹试音区：温和色阶区分，无堆叠横线 -->
          <div class="lounge-well space-y-3 rounded-xl p-4">
            <div class="space-y-1.5">
              <div class="flex items-center justify-between gap-2">
                <span class="text-xs font-medium text-ink-2">开麦方式</span>
                <span class="text-[11px] text-ink-3">偏好自动记住</span>
              </div>
              <Segmented v-model="mode" :options="MODES" aria-label="语音模式" />
              <p class="text-[11px] text-ink-3">{{ modeHint }}</p>
            </div>

            <div class="space-y-2.5 pt-0.5">
              <div class="flex items-center justify-between gap-2">
                <span
                  class="flex items-center gap-1.5 text-xs font-medium"
                  :class="testSpeaking ? 'text-speak-text' : testing ? 'text-ink' : 'text-ink-3'"
                >
                  <Mic v-if="testing" class="h-3.5 w-3.5" />
                  <MicOff v-else class="h-3.5 w-3.5" />
                  {{ testing ? (testSpeaking ? '听到声音了' : '麦克风已就绪') : '进房前试个麦' }}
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
                    <span>{{ loopbackOn ? '耳返中' : '耳返试听' }}</span>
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
                class="field h-9 text-xs"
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
              />

              <div v-if="mode === 'vad'" class="flex items-center gap-3 pt-0.5">
                <span class="shrink-0 text-xs text-ink-3">触发门限</span>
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
                <span class="w-8 shrink-0 text-right text-xs tabular-nums text-ink-2">
                  {{ Math.round(sensitivity * 1000) }}
                </span>
              </div>

              <p v-if="testError" class="text-xs text-danger" role="alert">{{ testError }}</p>
            </div>
          </div>

          <div class="grid grid-cols-2 gap-2.5">
            <label
              class="lounge-well flex cursor-pointer items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 transition-colors hover:bg-raised/60"
            >
              <span class="min-w-0">
                <span class="flex items-center gap-1.5 text-xs font-medium text-ink">
                  <Headphones class="h-3.5 w-3.5 text-ink-2" aria-hidden="true" />
                  仅收听进房
                </span>
                <span class="mt-0.5 block truncate text-[11px] text-ink-3">先听后开麦</span>
              </span>
              <input v-model="listenOnly" type="checkbox" class="switch" />
            </label>

            <label
              class="lounge-well flex cursor-pointer items-center justify-between gap-2 rounded-xl px-3.5 py-2.5 transition-colors hover:bg-raised/60"
            >
              <span class="min-w-0">
                <span class="flex items-center gap-1.5 text-xs font-medium text-ink">
                  <Volume2 class="h-3.5 w-3.5 text-ink-2" aria-hidden="true" />
                  进出提示音
                </span>
                <span class="mt-0.5 block truncate text-[11px] text-ink-3">切游戏能听见</span>
              </span>
              <input v-model="cueEnabled" type="checkbox" class="switch" />
            </label>
          </div>
        </form>
      </section>
    </div>
  </div>
</template>
