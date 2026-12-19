<script setup lang="ts">
import {
  Check,
  Headphones,
  HeadphoneOff,
  Link2,
  LogOut,
  Mic,
  MicOff,
  Settings,
  SlidersHorizontal,
  UserPlus,
  Wifi,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch, type CSSProperties } from 'vue'
import { AudioEngine, getMic, type Meter } from '../audio/AudioEngine'
import { formatKeyCode, loadPrefs, savePrefs, type VoiceMode } from '../prefs'
import type { Roster } from '../session/roster'
import { extractStats, type StatsSample } from '../session/stats'
import type { ChatMessage, NetStats, RoomSession, SessionDebug, SessionState } from '../session/types'
import LevelMeter from '../ui/LevelMeter.vue'
import Segmented from '../ui/Segmented.vue'
import ChatPanel from './ChatPanel.vue'
import ParticipantCard from './ParticipantCard.vue'
import SettingsModal from './SettingsModal.vue'

const SELF = 'self'
const WIDE_QUERY = '(min-width: 1024px)'
const STATE_TEXT: Record<SessionState, string> = {
  idle: '',
  connecting: '正在接入语音通道…',
  connected: '',
  reconnecting: '网络波动，正在重新连接…',
  disconnected: '连接已断开，请返回首页或刷新重试',
  left: '',
}
const MODE_OPTIONS: { value: VoiceMode; label: string }[] = [
  { value: 'free', label: '自由麦' },
  { value: 'vad', label: '语音激活' },
  { value: 'ptt', label: '按住说话' },
]

const props = defineProps<{
  session: RoomSession
  debug: SessionDebug
  audio: AudioEngine
  micTrack: MediaStreamTrack | null
  room: string
  initialMode: VoiceMode
  initialSensitivity: number
  initialCueEnabled: boolean
}>()
const emit = defineEmits<{ leave: [] }>()

const prefs = loadPrefs()
const roster = ref<Roster | null>(null)
const state = ref<SessionState>('connecting')
const leaveReason = ref<'kicked' | 'rate-limited' | undefined>(undefined)
const speaking = ref(new Set<string>())
const levels = ref(new Map<string, number>())
const mode = ref<VoiceMode>(props.initialMode)
const sensitivity = ref(props.initialSensitivity)
const pttKey = ref(prefs.pttKey)
const cueEnabled = ref(props.initialCueEnabled)
const cueVolume = ref(prefs.cueVolume)
const pttHeld = ref(false)
const mic = ref<MediaStreamTrack | null>(props.micTrack)
const inputId = ref(props.micTrack?.getSettings().deviceId ?? prefs.inputId)
const outputId = ref(prefs.outputId)
const selfMuted = ref(false)
const selfDeafened = ref(false)
const copied = ref(false)
const inputs = ref<MediaDeviceInfo[]>([])
const outputs = ref<MediaDeviceInfo[]>([])
const outputsSupported = ref(false)
const showSettings = ref(false)
const showVadPopover = ref(false)
const showNetPopover = ref(false)
const unreadChat = ref(0)
const chatMessages = ref<ChatMessage[]>([])
const netStats = ref<NetStats>({ rttMs: null, lossPct: null, kbpsIn: 0, kbpsOut: 0 })
const toasts = ref<{ id: number; text: string }[]>([])

// 宽屏：包厢舞台 + 右侧伴随聊天；窄屏：单栏标签切换成员与聊天，且保持完整控麦底座可见。
const wide = ref(window.matchMedia(WIDE_QUERY).matches)
const tab = ref<'members' | 'chat'>('members')
const expandedId = ref<string | null>(null)

let probe: Meter | null = null
let probeTrack: MediaStreamTrack | null = null
let statsTimer: number | undefined
let prevSample: StatsSample | null = null
let toastSeq = 0
let sysSeq = 0
const offs: (() => void)[] = []

const self = computed(() => roster.value?.self ?? '')
const isHost = computed(() => !!roster.value && roster.value.host === roster.value.self)
const maxParticipants = computed(() => roster.value?.maxParticipants ?? 8)
const members = computed(() =>
  [...(roster.value?.members.values() ?? [])].sort(
    (a, b) => Number(b.id === self.value) - Number(a.id === self.value),
  ),
)
const groupedRoom = computed(() => `${props.room.slice(0, 5)} ${props.room.slice(5)}`)
const micOn = computed(() => !!mic.value && !selfMuted.value)
const micText = computed(() => (!mic.value ? '开麦' : selfMuted.value ? '已静音' : '开麦中'))
const stateText = computed(() => {
  if (state.value === 'disconnected' && leaveReason.value === 'rate-limited') {
    return '入房频率过高，请稍后再试'
  }
  return STATE_TEXT[state.value]
})
const thresholdPct = computed(() => (mode.value === 'vad' ? sensitivity.value / 0.2 : undefined))
const meterMuted = computed(() => !mic.value || selfMuted.value || selfDeafened.value)
const selfModeBadge = computed(() => {
  if (!mic.value) return '仅收听'
  if (mode.value === 'ptt') return pttHeld.value ? '按键发声中' : `按住 ${formatKeyCode(pttKey.value)}`
  if (mode.value === 'vad') return `门限 ${Math.round(sensitivity.value * 1000)}`
  return '自由麦'
})
const sensitivityStyle = computed(
  () => ({ '--p': `${((sensitivity.value - 0.005) / 0.195) * 100}%` }) as CSSProperties,
)
const tabOptions = computed(() => [
  { value: 'members' as const, label: `席位 ${members.value.length}` },
  { value: 'chat' as const, label: unreadChat.value > 0 ? `聊天 · ${unreadChat.value}` : '聊天' },
])
const rttColor = computed(() => {
  const rtt = netStats.value.rttMs
  if (rtt === null) return 'text-ink-3'
  if (rtt < 80) return 'text-speak-text'
  if (rtt < 180) return 'text-warn'
  return 'text-danger'
})
const stageContainerClass = computed(() => {
  const count = members.value.length
  return count <= 4 ? 'max-w-[780px]' : 'max-w-[1060px]'
})
const stageGridClass = computed(() => {
  const count = members.value.length
  if (count <= 4) return 'grid-cols-1 sm:grid-cols-2'
  return 'grid-cols-1 sm:grid-cols-2 xl:grid-cols-3'
})

function memberLevel(id: string): number {
  if (id === self.value) return meterMuted.value ? 0 : (levels.value.get(SELF) ?? 0)
  return levels.value.get(id) ?? 0
}

function pushToast(text: string) {
  const id = ++toastSeq
  toasts.value = [...toasts.value.slice(-3), { id, text }]
  window.setTimeout(() => {
    toasts.value = toasts.value.filter((t) => t.id !== id)
  }, 2600)
}

function pushSystemMsg(text: string) {
  chatMessages.value = [
    ...chatMessages.value.slice(-99),
    { id: `sys-${++sysSeq}`, senderId: '', senderNick: '', text, ts: Date.now(), system: true },
  ]
}

function setSpeaking(id: string, on: boolean) {
  if (speaking.value.has(id) === on) return
  const next = new Set(speaking.value)
  if (on) next.add(id)
  else next.delete(id)
  speaking.value = next
  if (id === SELF) applyMic()
}

function setLevel(id: string, level: number) {
  const next = new Map(levels.value)
  next.set(id, level)
  levels.value = next
}

/** 自由麦常开；语音激活与按住说话只改 track.enabled，不上报 mute。 */
function applyMic() {
  const track = mic.value
  if (!track) return
  const open = mode.value === 'free' || (mode.value === 'vad' ? speaking.value.has(SELF) : pttHeld.value)
  track.enabled = !selfMuted.value && open
}

function stopProbe() {
  probe?.stop()
  probeTrack?.stop()
  probe = null
  probeTrack = null
}

function startProbe() {
  stopProbe()
  const track = mic.value
  if (!track) return
  probeTrack = track.clone()
  probe = props.audio.meterLocal(
    new MediaStream([probeTrack]),
    (s) => setSpeaking(SELF, s),
    (lv) => setLevel(SELF, lv),
  )
  props.audio.setThreshold(probe, sensitivity.value)
}

async function enableMic() {
  try {
    const track = await getMic(inputId.value || undefined)
    await props.session.startMicrophone(track)
    mic.value = track
    inputId.value = track.getSettings().deviceId ?? ''
    startProbe()
    if (selfMuted.value) {
      selfMuted.value = false
      props.session.setMuted(false)
    }
    applyMic()
    pushToast('已开启麦克风')
  } catch (err) {
    pushToast(err instanceof Error ? err.message : '麦克风打开失败')
  }
}

async function toggleMic() {
  if (!mic.value) {
    await enableMic()
    return
  }
  selfMuted.value = !selfMuted.value
  applyMic()
  props.session.setMuted(selfMuted.value)
  props.audio.cue(selfMuted.value ? 'mute' : 'unmute')
}

function toggleDeafen() {
  selfDeafened.value = !selfDeafened.value
  props.audio.setDeafened(selfDeafened.value)
  if (selfDeafened.value) {
    selfMuted.value = true
    applyMic()
  }
  props.session.setDeafened(selfDeafened.value)
  props.audio.cue(selfDeafened.value ? 'deafen' : 'undeafen')
}

async function switchInput(id: string) {
  const old = mic.value
  const track = await getMic(id || undefined)
  if (old) await props.session.replaceMicTrack(track)
  else await props.session.startMicrophone(track)
  mic.value = track
  inputId.value = track.getSettings().deviceId ?? id
  savePrefs({ inputId: inputId.value })
  old?.stop()
  startProbe()
  applyMic()
  pushToast('已切换输入麦克风')
}

async function switchOutput(id: string) {
  const ok = await props.audio.setOutput(id)
  if (ok) {
    outputId.value = id
    savePrefs({ outputId: id })
    pushToast('已切换输出设备')
  }
}

function savedVolumeFor(nick: string): number {
  const v = loadPrefs().volumes[nick]
  return typeof v === 'number' ? v : 1
}

function onPeerVolume(id: string, nick: string, val: number) {
  props.audio.setVolume(id, val)
  const vols = { ...loadPrefs().volumes, [nick]: val }
  savePrefs({ volumes: vols })
}

function toggleMember(id: string) {
  expandedId.value = expandedId.value === id ? null : id
}

function isTyping(e: KeyboardEvent) {
  const t = e.target as HTMLElement | null
  return !!t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable)
}

function onKeyDown(e: KeyboardEvent) {
  if (mode.value !== 'ptt' || showSettings.value || e.code !== pttKey.value || e.repeat || isTyping(e)) return
  e.preventDefault()
  pttHeld.value = true
  applyMic()
}

function onKeyUp(e: KeyboardEvent) {
  if (mode.value !== 'ptt' || e.code !== pttKey.value || isTyping(e)) return
  e.preventDefault()
  pttHeld.value = false
  applyMic()
}

function releasePtt() {
  if (!pttHeld.value) return
  pttHeld.value = false
  applyMic()
}

async function copyInvite() {
  await navigator.clipboard.writeText(`${location.origin}/r/${props.room}`)
  copied.value = true
  pushToast('邀请链接已复制，直接甩进群里就行')
  window.setTimeout(() => (copied.value = false), 1500)
}

function leave() {
  props.session.leave()
  emit('leave')
}

function onWideChange(e: MediaQueryListEvent) {
  wide.value = e.matches
}

function onEsc(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    showSettings.value = false
    showVadPopover.value = false
    showNetPopover.value = false
  }
}

watch(tab, (t) => {
  if (t === 'chat') unreadChat.value = 0
})
watch(mode, (m) => {
  savePrefs({ mode: m })
  if (m !== 'vad') showVadPopover.value = false
  applyMic()
})
watch(sensitivity, (v) => {
  savePrefs({ sensitivity: v })
  if (probe) props.audio.setThreshold(probe, v)
})
watch(pttKey, (k) => savePrefs({ pttKey: k }))
watch(cueEnabled, (on) => {
  props.audio.cueEnabled = on
  savePrefs({ cueEnabled: on })
})
watch(cueVolume, (v) => {
  props.audio.cueVolume = v
  savePrefs({ cueVolume: v })
})

onMounted(async () => {
  props.audio.cueEnabled = cueEnabled.value
  props.audio.cueVolume = cueVolume.value

  offs.push(
    props.session.on('state', (e) => {
      const prevState = state.value
      state.value = e.state
      if (e.reason) leaveReason.value = e.reason
      if (e.state === 'connected' && prevState === 'reconnecting') {
        pushToast('已重新连回房间')
        if (selfDeafened.value) props.session.setDeafened(true)
        else if (selfMuted.value) props.session.setMuted(true)
      }
    }),
    props.session.on('participants', (r) => {
      const prev = roster.value
      roster.value = r
      const selfMember = r.members.get(r.self)
      if (selfMember?.muted && !selfMuted.value) {
        selfMuted.value = true
        applyMic()
        props.audio.cue('mute')
        pushToast('房主已将你静音')
      }
      if (!prev) {
        props.audio.cue('join')
        return
      }
      for (const [id, m] of r.members.entries()) {
        if (id !== r.self && !prev.members.has(id)) {
          props.audio.cue('join')
          pushSystemMsg(`${m.nick} 加入了房间`)
        }
      }
      for (const [id, m] of prev.members.entries()) {
        if (id !== r.self && !r.members.has(id)) {
          props.audio.cue('leave')
          pushSystemMsg(`${m.nick} 离开了房间`)
        }
      }
      if (r.host && prev.host && r.host !== prev.host) {
        const nextHost = r.members.get(r.host)
        if (nextHost) pushSystemMsg(`${nextHost.nick} 成为新房主`)
      }
    }),
    props.session.on('track', (e) => {
      if (e.stream) {
        props.audio.attachRemote(
          e.id,
          e.stream,
          (s) => setSpeaking(e.id, s),
          (lv) => setLevel(e.id, lv),
        )
        const p = roster.value?.members.get(e.id)
        if (p) props.audio.setVolume(e.id, savedVolumeFor(p.nick))
      } else {
        props.audio.detachRemote(e.id)
        const next = new Map(levels.value)
        next.delete(e.id)
        levels.value = next
      }
    }),
    props.session.on('chat-history', (msgs) => {
      chatMessages.value = msgs
    }),
    props.session.on('chat', (msg) => {
      chatMessages.value = [...chatMessages.value.slice(-99), msg]
      if (msg.senderId !== self.value) {
        props.audio.cue('chat')
        if (!(wide.value || tab.value === 'chat')) unreadChat.value++
      }
    }),
    props.session.on('error', (err) => {
      pushToast(err.message || err.code)
    }),
  )

  statsTimer = window.setInterval(async () => {
    const rep = await props.debug.getStats()
    if (!rep) return
    const res = extractStats(rep, prevSample)
    prevSample = res.sample
    netStats.value = res.stats
  }, 2000)

  window.__voicebox = props.debug
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('keyup', onKeyUp)
  window.addEventListener('blur', releasePtt)
  window.addEventListener('keydown', onEsc)
  window.matchMedia(WIDE_QUERY).addEventListener('change', onWideChange)
  startProbe()
  applyMic()

  const devices = await AudioEngine.devices()
  inputs.value = devices.inputs
  outputs.value = devices.outputs
  outputsSupported.value = devices.outputs.length > 0 && 'setSinkId' in AudioContext.prototype
  if (outputId.value && outputsSupported.value) {
    await props.audio.setOutput(outputId.value).catch(() => {})
  }
})

onBeforeUnmount(() => {
  if (statsTimer !== undefined) window.clearInterval(statsTimer)
  offs.forEach((off) => off())
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('keyup', onKeyUp)
  window.removeEventListener('blur', releasePtt)
  window.removeEventListener('keydown', onEsc)
  window.matchMedia(WIDE_QUERY).removeEventListener('change', onWideChange)
  stopProbe()
  mic.value?.stop()
  void props.audio.ctx.close()
})
</script>

<template>
  <div
    class="relative flex h-dvh flex-col bg-bg text-ink"
    data-testid="room"
    :data-state="state"
  >
    <!-- 离房/被移出落地页 -->
    <div v-if="state === 'left'" class="grid flex-1 place-items-center p-6">
      <div class="modal-panel w-full max-w-[380px] p-8 text-center">
        <div
          class="mx-auto grid h-12 w-12 place-items-center rounded-2xl"
          :class="leaveReason === 'kicked' ? 'bg-danger-soft text-danger' : 'bg-well text-ink-2'"
        >
          <LogOut class="h-5 w-5" />
        </div>
        <h1 class="mt-4 text-lg font-semibold" data-testid="left-message">
          {{ leaveReason === 'kicked' ? '你已被移出房间' : '你已离开房间' }}
        </h1>
        <p class="mt-1.5 text-sm text-ink-3">想继续语音的话，返回首页随时重新进房</p>
        <button type="button" class="btn btn-primary mt-6 w-full" @click="emit('leave')">返回首页</button>
      </div>
    </div>

    <template v-else>
      <!-- 顶部包厢条：去工程仪表感，仅保留房号、复制邀请、可展开信号球与退出 -->
      <header class="relative z-20 flex h-14 shrink-0 items-center justify-between gap-3 px-4 sm:px-6">
        <div class="flex min-w-0 items-center gap-3">
          <span
            class="h-2.5 w-2.5 shrink-0 rounded-full"
            :class="
              state === 'connected'
                ? 'bg-speak'
                : state === 'disconnected'
                  ? 'bg-danger'
                  : 'animate-pulse bg-warn'
            "
            aria-hidden="true"
          />
          <span class="truncate font-mono text-[15px] font-bold tracking-[0.1em] text-ink">
            {{ groupedRoom }}
          </span>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            :title="copied ? '已复制' : '复制邀请链接'"
            aria-label="复制邀请链接"
            @click="copyInvite"
          >
            <Check v-if="copied" class="h-3.5 w-3.5 text-speak-text" />
            <Link2 v-else class="h-3.5 w-3.5 text-ink-2" />
            <span class="hidden sm:inline">{{ copied ? '已复制' : '邀请队友' }}</span>
          </button>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <!-- 收敛后的信号指示按钮：默认只看延迟，点击看丢包/码率，保持 E2E net-stats 可读 -->
          <div class="relative">
            <button
              type="button"
              class="inline-flex h-8 items-center gap-1.5 rounded-full bg-well px-3 text-xs tabular-nums transition-colors hover:bg-raised"
              data-testid="net-stats"
              :aria-expanded="showNetPopover"
              title="查看网络详情"
              @click="showNetPopover = !showNetPopover"
            >
              <Wifi class="h-3.5 w-3.5" :class="rttColor" />
              <span :class="rttColor">{{ netStats.rttMs !== null ? `${netStats.rttMs} ms` : '-- ms' }}</span>
              <span class="text-ink-off">·</span>
              <span class="text-ink-2">{{ members.length }}/{{ maxParticipants }}</span>
            </button>

            <div
              v-if="showNetPopover"
              class="modal-panel animate-rise absolute right-0 top-10 w-52 p-3.5 text-xs"
            >
              <div class="font-medium text-ink">实时连接状态</div>
              <div class="mt-2 space-y-1.5 tabular-nums text-ink-2">
                <div class="flex justify-between">
                  <span class="text-ink-3">延迟</span>
                  <span :class="rttColor">{{ netStats.rttMs !== null ? `${netStats.rttMs} ms` : '--' }}</span>
                </div>
                <div class="flex justify-between">
                  <span class="text-ink-3">丢包率</span>
                  <span>{{ netStats.lossPct !== null ? `${netStats.lossPct}%` : '--' }}</span>
                </div>
                <div class="flex justify-between">
                  <span class="text-ink-3">语音码率</span>
                  <span>↓{{ netStats.kbpsIn }} / ↑{{ netStats.kbpsOut }} kbps</span>
                </div>
              </div>
            </div>
          </div>

          <button
            type="button"
            class="btn btn-ghost btn-sm text-ink-2 hover:bg-danger-soft hover:text-danger"
            title="退出房间"
            @click="leave"
          >
            <LogOut class="h-3.5 w-3.5" />
            <span class="hidden sm:inline">离开</span>
          </button>
        </div>
      </header>

      <!-- 窄屏视图切换条 -->
      <div v-if="!wide" class="shrink-0 px-4 pb-2.5">
        <Segmented v-model="tab" :options="tabOptions" aria-label="切换成员与聊天" />
      </div>

      <!-- 主工作区：左侧客厅语音舞台 + 右侧伴随聊天 -->
      <div class="relative flex min-h-0 flex-1 flex-col lg:grid lg:grid-cols-[minmax(0,1fr)_348px] xl:grid-cols-[minmax(0,1fr)_372px]">
        <!-- 左侧语音包厢主舞台 -->
        <div class="flex min-h-0 flex-1 flex-col">
          <div
            v-show="wide || tab === 'members'"
            class="flex min-h-0 flex-1 flex-col overflow-y-auto px-4 pb-3 pt-2 sm:px-6"
          >
            <p
              v-if="stateText"
              class="animate-rise mx-auto mb-3 flex w-full items-center gap-2 rounded-xl px-4 py-2.5 text-[13px] font-medium"
              :class="[
                stageContainerClass,
                state === 'disconnected' ? 'bg-danger-soft text-danger' : 'bg-warn-soft text-warn',
              ]"
              data-testid="banner"
              role="status"
            >
              <span
                class="h-2 w-2 shrink-0 rounded-full bg-current"
                :class="state !== 'disconnected' && 'animate-pulse'"
                aria-hidden="true"
              />
              {{ stateText }}
            </p>

            <!-- 垂直居中的包厢舞台：2–4 人时舒展居中，不再把大片黑底留在下半屏 -->
            <section class="my-auto mx-auto w-full py-2" :class="stageContainerClass" aria-label="语音频道成员">
              <div class="mb-4 flex items-baseline justify-between gap-2 px-0.5">
                <h1 class="text-[18px] font-semibold tracking-tight text-ink">
                  语音频道
                  <span class="ml-1.5 text-sm font-normal text-ink-3">{{ members.length }} / {{ maxParticipants }}</span>
                </h1>
                <span class="text-xs text-ink-3">音量为本地单独调节，不影响队友</span>
              </div>

              <div class="grid items-start gap-3.5" :class="stageGridClass">
                <ParticipantCard
                  v-for="p in members"
                  :key="p.id"
                  :participant="p"
                  :is-self="p.id === self"
                  :is-host="p.id === roster?.host"
                  :can-moderate="isHost"
                  :speaking="speaking.has(p.id === self ? SELF : p.id)"
                  :level="memberLevel(p.id)"
                  :mode-badge="p.id === self ? selfModeBadge : undefined"
                  :initial-volume="savedVolumeFor(p.nick)"
                  :expanded="expandedId === p.id"
                  @toggle="toggleMember(p.id)"
                  @volume="onPeerVolume(p.id, p.nick, $event)"
                  @mute="session.muteOther(p.id, true)"
                  @kick="session.kick(p.id)"
                />

                <!-- 仅自己一人时，在旁边放一个温暖的虚线邀约卡 -->
                <div
                  v-if="members.length === 1 && state === 'connected'"
                  class="flex min-h-[124px] flex-col justify-between rounded-2xl border border-dashed border-line-strong bg-well/55 p-4"
                >
                  <div class="flex items-start gap-3.5">
                    <div
                      class="grid h-12 w-12 shrink-0 place-items-center rounded-full bg-surface text-ink-2"
                    >
                      <UserPlus class="h-5 w-5" aria-hidden="true" />
                    </div>
                    <div>
                      <div class="text-[15px] font-semibold text-ink">房间刚建好</div>
                      <p class="mt-0.5 text-xs leading-relaxed text-ink-3">把链接丢到群里，朋友们点开就能进房开聊</p>
                    </div>
                  </div>
                  <div class="flex justify-end pt-2">
                    <button type="button" class="btn btn-primary btn-sm" @click="copyInvite">
                      <Check v-if="copied" class="h-3.5 w-3.5" />
                      <Link2 v-else class="h-3.5 w-3.5" />
                      <span>{{ copied ? '已复制链接' : '复制邀请链接' }}</span>
                    </button>
                  </div>
                </div>
              </div>
            </section>
          </div>

          <!-- 窄屏聊天页时，直接由 ChatPanel 占满主内容区；底层保留统一控制岛 -->
          <ChatPanel
            v-if="!wide && tab === 'chat'"
            class="min-h-0 flex-1"
            :messages="chatMessages"
            :self-id="self"
            :disabled="state !== 'connected'"
            @send="session.sendChat($event)"
          />

          <!-- 底部浮动控麦控制岛：不重复渲染自我卡片，桌面/手机均保留完整模式切换 + 原地门限弹窗 + 实时麦电平 -->
          <div class="relative shrink-0 px-3 pb-3 pt-1 sm:px-6 sm:pb-5">
            <!-- 原地 VAD 灵敏度小弹层：切到语音激活时直接微调，无需打开全屏设置窗 -->
            <div
              v-if="showVadPopover && mode === 'vad'"
              class="modal-panel animate-rise mx-auto mb-2.5 w-full max-w-[420px] p-4"
            >
              <div class="flex items-center justify-between gap-2 text-xs">
                <span class="font-medium text-ink">调整触发门限</span>
                <span class="tabular-nums text-ink-2">{{ Math.round(sensitivity * 1000) }}</span>
              </div>
              <LevelMeter
                class="mt-2.5"
                :level="(levels.get(SELF) ?? 0) * 4.5"
                :speaking="speaking.has(SELF)"
                :threshold="thresholdPct"
                :muted="meterMuted"
              />
              <input
                v-model.number="sensitivity"
                type="range"
                min="0.005"
                max="0.2"
                step="0.005"
                aria-label="语音激活灵敏度"
                class="range mt-3"
                :style="sensitivityStyle"
              />
              <div class="mt-2 flex items-center justify-between text-[11px] text-ink-3">
                <span>往左更敏感，往右防键盘底噪</span>
                <button type="button" class="text-accent-text hover:underline" @click="showVadPopover = false">完成</button>
              </div>
            </div>

            <footer
              class="lounge-dock mx-auto flex w-full max-w-[780px] flex-col gap-2.5 rounded-2xl p-2.5 sm:flex-row sm:items-center sm:justify-between sm:px-3.5 sm:py-2.5"
            >
              <!-- 控麦模式与即时声浪（移动端与桌面端均完整可用） -->
              <div class="flex min-w-0 flex-1 items-center gap-2.5">
                <Segmented v-model="mode" :options="MODE_OPTIONS" class="flex-1 sm:flex-initial" aria-label="语音模式" />

                <button
                  v-if="mode === 'vad'"
                  type="button"
                  class="btn btn-sm shrink-0"
                  :class="showVadPopover ? 'btn-primary' : 'btn-secondary'"
                  title="原地调整语音激活门限"
                  @click="showVadPopover = !showVadPopover"
                >
                  <SlidersHorizontal class="h-3.5 w-3.5" />
                  <span class="tabular-nums">门限 {{ Math.round(sensitivity * 1000) }}</span>
                </button>

                <span
                  v-else-if="mode === 'ptt'"
                  class="kbd-cap hidden shrink-0 sm:inline-flex"
                  :title="`按住 ${formatKeyCode(pttKey)} 说话`"
                >
                  {{ formatKeyCode(pttKey) }}
                </span>

                <div class="hidden min-w-[72px] flex-1 sm:block sm:max-w-[140px]">
                  <LevelMeter
                    :level="(levels.get(SELF) ?? 0) * 4.5"
                    :speaking="speaking.has(SELF)"
                    :threshold="thresholdPct"
                    :muted="meterMuted"
                    compact
                  />
                </div>
              </div>

              <!-- 主物理操作键：开麦/静音 + 拒听 + 设置 -->
              <div class="flex items-center justify-between gap-2 sm:justify-end">
                <div class="flex-1 sm:hidden">
                  <LevelMeter
                    :level="(levels.get(SELF) ?? 0) * 4.5"
                    :speaking="speaking.has(SELF)"
                    :threshold="thresholdPct"
                    :muted="meterMuted"
                    compact
                  />
                </div>

                <div class="flex shrink-0 items-center gap-1.5">
                  <button
                    type="button"
                    class="deck-key"
                    :class="!micOn ? 'deck-key-muted' : speaking.has(SELF) && 'deck-key-live'"
                    :title="micText"
                    :aria-label="micText"
                    :disabled="state !== 'connected'"
                    @click="toggleMic"
                  >
                    <Mic v-if="micOn" class="h-4 w-4" />
                    <MicOff v-else class="h-4 w-4" />
                    <span>{{ micText }}</span>
                  </button>

                  <button
                    type="button"
                    class="deck-key"
                    :class="selfDeafened ? 'deck-key-warn' : ''"
                    :title="selfDeafened ? '取消拒听' : '拒听'"
                    :aria-label="selfDeafened ? '取消拒听' : '拒听'"
                    :disabled="state !== 'connected'"
                    @click="toggleDeafen"
                  >
                    <HeadphoneOff v-if="selfDeafened" class="h-4 w-4" />
                    <Headphones v-else class="h-4 w-4" />
                    <span class="hidden sm:inline">{{ selfDeafened ? '已拒听' : '拒听' }}</span>
                  </button>

                  <button
                    type="button"
                    class="deck-key deck-key-icon"
                    title="设备与提示音设置"
                    aria-label="设备与提示音设置"
                    @click="showSettings = true"
                  >
                    <Settings class="h-4 w-4 text-ink-2" />
                  </button>
                </div>
              </div>
            </footer>
          </div>
        </div>

        <!-- 宽屏右侧伴随聊天栏 -->
        <ChatPanel
          v-if="wide"
          class="min-h-0"
          :messages="chatMessages"
          :self-id="self"
          :disabled="state !== 'connected'"
          @send="session.sendChat($event)"
        />

        <div
          class="pointer-events-none absolute inset-x-0 top-2 z-30 flex flex-col items-center gap-2 px-4"
          aria-live="polite"
        >
          <div v-for="t in toasts" :key="t.id" class="toast animate-rise">{{ t.text }}</div>
        </div>
      </div>
    </template>

    <SettingsModal
      v-if="showSettings"
      :inputs="inputs"
      :outputs="outputs"
      :outputs-supported="outputsSupported"
      :input-id="inputId"
      :output-id="outputId"
      :mode="mode"
      :sensitivity="sensitivity"
      :ptt-key="pttKey"
      :cue-enabled="cueEnabled"
      :cue-volume="cueVolume"
      :mic-level="levels.get(SELF) ?? 0"
      :mic-speaking="speaking.has(SELF)"
      @close="showSettings = false"
      @switch-input="switchInput"
      @switch-output="switchOutput"
      @update-mode="mode = $event"
      @update-sensitivity="sensitivity = $event"
      @update-ptt-key="pttKey = $event"
      @update-cue-enabled="cueEnabled = $event"
      @update-cue-volume="cueVolume = $event"
      @test-cue="audio.cue('join')"
    />
  </div>
</template>
