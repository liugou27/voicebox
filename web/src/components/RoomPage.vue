<script setup lang="ts">
import { Check, Headphones, HeadphoneOff, Link2, LogOut, Mic, MicOff, Settings, UserPlus } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { AudioEngine, getMic, type Meter } from '../audio/AudioEngine'
import { formatKeyCode, loadPrefs, savePrefs, type VoiceMode } from '../prefs'
import type { Roster } from '../session/roster'
import { extractStats, type StatsSample } from '../session/stats'
import type { ChatMessage, NetStats, RoomSession, SessionDebug, SessionState } from '../session/types'
import Avatar from '../ui/Avatar.vue'
import LevelMeter from '../ui/LevelMeter.vue'
import Segmented from '../ui/Segmented.vue'
import ChatPanel from './ChatPanel.vue'
import ParticipantCard from './ParticipantCard.vue'
import SettingsModal from './SettingsModal.vue'

const SELF = 'self'
const WIDE_QUERY = '(min-width: 1024px)'
const STATE_TEXT: Record<SessionState, string> = {
  idle: '',
  connecting: '正在建立信令与媒体通道…',
  connected: '',
  reconnecting: '网络波动，正在自动重连…',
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
const unreadChat = ref(0)
const chatMessages = ref<ChatMessage[]>([])
const netStats = ref<NetStats>({ rttMs: null, lossPct: null, kbpsIn: 0, kbpsOut: 0 })
const toasts = ref<{ id: number; text: string }[]>([])

// 宽屏：左侧语音主舞台 + 右侧伴随聊天栏；窄屏：单栏标签切换成员与聊天。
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
const selfNick = computed(() => roster.value?.members.get(self.value)?.nick ?? '我')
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
const micHint = computed(() => {
  if (!mic.value) return '仅收听中 · 点击右方按钮可随时开麦'
  if (selfMuted.value) return '麦克风已静音'
  if (selfDeafened.value) return '已拒听（联动闭麦）'
  if (mode.value === 'ptt') return pttHeld.value ? '正在说话' : `按住 ${formatKeyCode(pttKey.value)} 说话`
  if (mode.value === 'vad') return speaking.value.has(SELF) ? '正在说话' : '超过琥珀门限自动开麦'
  return speaking.value.has(SELF) ? '正在说话' : '自由麦监听中'
})
const meterMuted = computed(() => !mic.value || selfMuted.value || selfDeafened.value)
const tabOptions = computed(() => [
  { value: 'members' as const, label: `成员 ${members.value.length}` },
  { value: 'chat' as const, label: unreadChat.value > 0 ? `聊天 ${unreadChat.value}` : '聊天' },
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
  return count <= 4 ? 'max-w-[920px]' : 'max-w-[1160px]'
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
  pushToast('邀请链接已复制')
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
  if (e.key === 'Escape') showSettings.value = false
}

watch(tab, (t) => {
  if (t === 'chat') unreadChat.value = 0
})
watch(mode, (m) => {
  savePrefs({ mode: m })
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
        pushToast('已恢复连接')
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
        pushToast('你已被房主静音')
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
      <div class="modal-panel w-full max-w-[380px] p-7 text-center">
        <div
          class="mx-auto grid h-11 w-11 place-items-center rounded-lg border"
          :class="
            leaveReason === 'kicked'
              ? 'border-danger/35 bg-danger-soft text-danger'
              : 'border-line-strong bg-well text-ink-2'
          "
        >
          <LogOut class="h-5 w-5" />
        </div>
        <h1 class="mt-4 text-base font-semibold" data-testid="left-message">
          {{ leaveReason === 'kicked' ? '你已被移出房间' : '你已离开房间' }}
        </h1>
        <p class="mt-1.5 text-xs text-ink-3">如需继续开黑，可返回首页重新连入</p>
        <button type="button" class="btn btn-primary mt-5 w-full" @click="emit('leave')">返回首页</button>
      </div>
    </div>

    <template v-else>
      <!-- 顶部单条控制台：去胶囊、去重复按钮、状态与遥测一行清点 -->
      <header class="flex h-12 shrink-0 items-center justify-between gap-3 border-b border-line bg-surface px-3.5 sm:px-5">
        <div class="flex min-w-0 items-center gap-2.5">
          <span
            class="h-2 w-2 shrink-0 rounded-full"
            :class="
              state === 'connected'
                ? 'bg-speak'
                : state === 'disconnected'
                  ? 'bg-danger'
                  : 'animate-pulse bg-warn'
            "
            aria-hidden="true"
          />
          <span class="hidden text-[13px] font-semibold tracking-tight text-ink-2 sm:inline">voicebox</span>
          <span class="hidden text-ink-off sm:inline">/</span>
          <span class="truncate font-mono text-[13px] font-semibold tracking-[0.12em] text-ink">
            {{ groupedRoom }}
          </span>
          <button
            type="button"
            class="btn btn-ghost btn-sm -ml-0.5 text-ink-2"
            :title="copied ? '已复制' : '复制邀请链接'"
            aria-label="复制邀请链接"
            @click="copyInvite"
          >
            <Check v-if="copied" class="h-3.5 w-3.5 text-speak-text" />
            <Link2 v-else class="h-3.5 w-3.5" />
            <span class="hidden sm:inline">{{ copied ? '已复制' : '复制邀请' }}</span>
          </button>
        </div>

        <div class="flex shrink-0 items-center gap-3">
          <div
            class="hidden items-center gap-2.5 font-mono text-[12px] tabular-nums text-ink-3 md:flex"
            data-testid="net-stats"
          >
            <span class="text-ink-2">{{ members.length }}/{{ maxParticipants }} 人</span>
            <span class="text-ink-off" aria-hidden="true">|</span>
            <span :class="rttColor">{{ netStats.rttMs !== null ? `${netStats.rttMs} ms` : '-- ms' }}</span>
            <span class="hidden text-ink-off lg:inline" aria-hidden="true">|</span>
            <span class="hidden lg:inline">
              丢包 {{ netStats.lossPct !== null ? `${netStats.lossPct}%` : '--' }}
            </span>
            <span class="hidden text-ink-off xl:inline" aria-hidden="true">|</span>
            <span class="hidden xl:inline">↓{{ netStats.kbpsIn }} ↑{{ netStats.kbpsOut }} kbps</span>
          </div>

          <button
            type="button"
            class="btn btn-ghost btn-sm text-ink-2 hover:bg-danger-soft hover:text-danger"
            title="退出房间"
            @click="leave"
          >
            <LogOut class="h-3.5 w-3.5" />
            <span class="hidden sm:inline">退出</span>
          </button>
        </div>
      </header>

      <!-- 窄屏视图切换条 -->
      <div
        v-if="!wide"
        class="flex shrink-0 items-center justify-between gap-2 border-b border-line bg-well/80 px-3.5 py-2"
      >
        <Segmented v-model="tab" :options="tabOptions" class="w-[196px]" aria-label="切换成员与聊天" />
        <span class="font-mono text-[11px] tabular-nums" :class="rttColor">
          {{ netStats.rttMs !== null ? `${netStats.rttMs} ms` : '-- ms' }}
        </span>
      </div>

      <!-- 主工作区：左侧语音主舞台 + 右侧伴随文字聊天栏 -->
      <div class="relative flex min-h-0 flex-1 flex-col lg:grid lg:grid-cols-[minmax(0,1fr)_340px] xl:grid-cols-[minmax(0,1fr)_364px]">
        <!-- 左侧语音主舞台与底部调音台 -->
        <div
          v-show="wide || tab === 'members'"
          class="flex min-h-0 flex-1 flex-col bg-bg"
        >
          <p
            v-if="stateText"
            class="animate-rise mx-4 mt-3.5 flex shrink-0 items-center gap-2 rounded-lg border px-3 py-2 text-xs font-medium sm:mx-5"
            :class="
              state === 'disconnected'
                ? 'border-danger/35 bg-danger-soft text-danger'
                : 'border-warn/35 bg-warn-soft text-warn'
            "
            data-testid="banner"
            role="status"
          >
            <span
              class="h-1.5 w-1.5 shrink-0 rounded-full bg-current"
              :class="state !== 'disconnected' && 'animate-pulse'"
              aria-hidden="true"
            />
            {{ stateText }}
          </p>

          <!-- 2–8 人队友语音通道网格 -->
          <section class="min-h-0 flex-1 overflow-y-auto p-4 sm:p-5" aria-label="语音频道成员">
            <div :class="stageContainerClass">
              <div class="mb-3.5 flex items-center justify-between gap-2 text-xs text-ink-3">
                <span>语音席位 · {{ members.length }} / {{ maxParticipants }}</span>
                <span v-if="wide" class="font-mono text-[11px] text-ink-off">点击成员音量图标可单独调音</span>
              </div>

              <div class="grid items-start gap-3" :class="stageGridClass">
                <ParticipantCard
                  v-for="p in members"
                  :key="p.id"
                  :participant="p"
                  :is-self="p.id === self"
                  :is-host="p.id === roster?.host"
                  :can-moderate="isHost"
                  :speaking="speaking.has(p.id === self ? SELF : p.id)"
                  :level="memberLevel(p.id)"
                  :initial-volume="savedVolumeFor(p.nick)"
                  :expanded="expandedId === p.id"
                  @toggle="toggleMember(p.id)"
                  @volume="onPeerVolume(p.id, p.nick, $event)"
                  @mute="session.muteOther(p.id, true)"
                  @kick="session.kick(p.id)"
                />

                <!-- 仅自己一人时，在席位网格旁给出等高虚线邀请空位，代替蓝色顶部通知条 -->
                <div
                  v-if="members.length === 1 && state === 'connected'"
                  class="flex min-h-[106px] flex-col justify-between rounded-[10px] border border-dashed border-line-strong bg-well/40 p-3.5"
                >
                  <div class="flex items-start gap-3">
                    <div
                      class="grid h-10 w-10 shrink-0 place-items-center rounded-[9px] border border-line bg-surface text-ink-3"
                    >
                      <UserPlus class="h-4 w-4" aria-hidden="true" />
                    </div>
                    <div class="min-w-0 flex-1">
                      <div class="text-[13px] font-medium text-ink">等待队友连入</div>
                      <p class="mt-0.5 text-xs text-ink-3">把邀请链接发到群里，队友点开即进房</p>
                    </div>
                  </div>
                  <div class="flex items-center justify-between gap-2 pt-2">
                    <span class="font-mono text-[11px] text-ink-off">{{ groupedRoom }}</span>
                    <button type="button" class="btn btn-secondary btn-sm" @click="copyInvite">
                      <Check v-if="copied" class="h-3.5 w-3.5 text-speak-text" />
                      <Link2 v-else class="h-3.5 w-3.5" />
                      <span>{{ copied ? '已复制' : '复制邀请链接' }}</span>
                    </button>
                  </div>
                </div>
              </div>
            </div>
          </section>

          <!-- 底部硬件控制底座：1024px 以上单行紧凑排列不折行 -->
          <footer
            class="flex shrink-0 items-center justify-between gap-2.5 border-t border-line bg-surface px-3.5 py-2.5 sm:px-4"
          >
            <div class="flex min-w-0 flex-1 items-center gap-2.5">
              <Avatar :name="selfNick" :size="34" :speaking="speaking.has(SELF) && !meterMuted" />
              <div class="min-w-0">
                <div class="truncate text-[13px] font-semibold leading-tight text-ink">{{ selfNick }}</div>
                <div
                  class="truncate text-[11px] leading-tight"
                  :class="
                    !mic
                      ? 'text-ink-3'
                      : selfMuted
                        ? 'text-danger'
                        : selfDeafened
                          ? 'text-warn'
                          : speaking.has(SELF)
                            ? 'text-speak-text'
                            : 'text-ink-3'
                  "
                >
                  {{ micHint }}
                </div>
              </div>
            </div>

            <div v-if="wide" class="flex shrink-0 items-center gap-2.5">
              <Segmented v-model="mode" :options="MODE_OPTIONS" aria-label="语音模式" />
              <div class="w-[104px] xl:w-[184px]">
                <LevelMeter
                  :level="(levels.get(SELF) ?? 0) * 4.5"
                  :speaking="speaking.has(SELF)"
                  :threshold="thresholdPct"
                  :muted="meterMuted"
                  :ticks="26"
                />
              </div>
            </div>

            <div class="flex shrink-0 items-center gap-1.5">
              <button
                type="button"
                class="deck-key"
                :class="!micOn && 'deck-key-muted'"
                :title="micText"
                :aria-label="micText"
                :disabled="state !== 'connected'"
                @click="toggleMic"
              >
                <Mic v-if="micOn" class="h-3.5 w-3.5" />
                <MicOff v-else class="h-3.5 w-3.5" />
                <span class="hidden sm:inline">{{ micText }}</span>
              </button>

              <button
                type="button"
                class="deck-key"
                :class="selfDeafened && 'deck-key-warn'"
                :title="selfDeafened ? '取消拒听' : '拒听'"
                :aria-label="selfDeafened ? '取消拒听' : '拒听'"
                :disabled="state !== 'connected'"
                @click="toggleDeafen"
              >
                <HeadphoneOff v-if="selfDeafened" class="h-3.5 w-3.5" />
                <Headphones v-else class="h-3.5 w-3.5" />
                <span class="hidden sm:inline">{{ selfDeafened ? '已拒听' : '拒听' }}</span>
              </button>

              <button
                type="button"
                class="deck-key deck-key-icon"
                title="音频与按键设置"
                aria-label="音频与按键设置"
                @click="showSettings = true"
              >
                <Settings class="h-4 w-4 text-ink-2" />
              </button>
            </div>
          </footer>
        </div>

        <!-- 右侧伴随文字聊天栏 -->
        <ChatPanel
          v-show="wide || tab === 'chat'"
          class="min-h-0 flex-1 lg:flex-initial"
          :messages="chatMessages"
          :self-id="self"
          :disabled="state !== 'connected'"
          @send="session.sendChat($event)"
        />

        <!-- 窄屏聊天页保持底部快捷控麦条可见 -->
        <footer
          v-if="!wide && tab === 'chat'"
          class="flex shrink-0 items-center justify-between gap-2 border-t border-line bg-surface px-3.5 py-2"
        >
          <div class="flex min-w-0 items-center gap-2">
            <Avatar :name="selfNick" :size="28" :speaking="speaking.has(SELF) && !meterMuted" />
            <span class="truncate text-xs font-medium text-ink-2">{{ micHint }}</span>
          </div>
          <div class="flex shrink-0 items-center gap-1.5">
            <button
              type="button"
              class="deck-key deck-key-icon"
              :class="!micOn && 'deck-key-muted'"
              :title="micText"
              :aria-label="micText"
              :disabled="state !== 'connected'"
              @click="toggleMic"
            >
              <Mic v-if="micOn" class="h-3.5 w-3.5" />
              <MicOff v-else class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              class="deck-key deck-key-icon"
              :class="selfDeafened && 'deck-key-warn'"
              :title="selfDeafened ? '取消拒听' : '拒听'"
              :aria-label="selfDeafened ? '取消拒听' : '拒听'"
              :disabled="state !== 'connected'"
              @click="toggleDeafen"
            >
              <HeadphoneOff v-if="selfDeafened" class="h-3.5 w-3.5" />
              <Headphones v-else class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              class="deck-key deck-key-icon"
              title="音频与按键设置"
              aria-label="音频与按键设置"
              @click="showSettings = true"
            >
              <Settings class="h-3.5 w-3.5 text-ink-2" />
            </button>
          </div>
        </footer>

        <div
          class="pointer-events-none absolute inset-x-0 top-3 z-30 flex flex-col items-center gap-2 px-4"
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
