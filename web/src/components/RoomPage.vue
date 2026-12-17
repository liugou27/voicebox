<script setup lang="ts">
import {
  Check,
  Copy,
  Headphones,
  HeadphoneOff,
  LogOut,
  MessageSquare,
  Mic,
  MicOff,
  Settings,
  Signal,
  Users,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { AudioEngine, getMic, type Meter } from '../audio/AudioEngine'
import { formatKeyCode, loadPrefs, savePrefs, type VoiceMode } from '../prefs'
import type { Roster } from '../session/roster'
import { extractStats, type StatsSample } from '../session/stats'
import type { ChatMessage, NetStats, RoomSession, SessionDebug, SessionState } from '../session/types'
import ChatPanel from './ChatPanel.vue'
import ParticipantCard from './ParticipantCard.vue'
import SettingsModal from './SettingsModal.vue'

const SELF = 'self'
const STATE_TEXT: Record<SessionState, string> = {
  idle: '',
  connecting: '正在建立信令与媒体通道…',
  connected: '',
  reconnecting: '网络波动，正在自动重连…',
  disconnected: '连接已断开，请返回大厅或刷新重试',
  left: '',
}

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
const showChat = ref(true)
const showSettings = ref(false)
const unreadChat = ref(0)
const chatMessages = ref<ChatMessage[]>([])
const netStats = ref<NetStats>({ rttMs: null, lossPct: null, kbpsIn: 0, kbpsOut: 0 })
const toasts = ref<{ id: number; text: string }[]>([])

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
const micOn = computed(() => !!mic.value && !selfMuted.value)
const micText = computed(() => (!mic.value ? '开麦' : selfMuted.value ? '取消静音' : '静音'))
const stateText = computed(() => {
  if (state.value === 'disconnected' && leaveReason.value === 'rate-limited') {
    return '入房频率过高，请稍后再试'
  }
  return STATE_TEXT[state.value]
})
const selfLevelPct = computed(() => Math.min(100, Math.round((levels.value.get(SELF) ?? 0) * 450)))
const thresholdPct = computed(() => Math.min(100, Math.round((sensitivity.value / 0.2) * 100)))
const rttColor = computed(() => {
  const rtt = netStats.value.rttMs
  if (rtt === null) return 'text-slate-400'
  if (rtt < 80) return 'text-emerald-400'
  if (rtt < 180) return 'text-amber-400'
  return 'text-rose-400'
})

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
  pushToast('邀请链接已复制到剪贴板')
  window.setTimeout(() => (copied.value = false), 1500)
}

function toggleChat() {
  showChat.value = !showChat.value
  if (showChat.value) unreadChat.value = 0
}

function leave() {
  props.session.leave()
  emit('leave')
}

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
        if (!showChat.value) unreadChat.value++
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
  stopProbe()
  mic.value?.stop()
  void props.audio.ctx.close()
})
</script>

<template>
  <section class="mx-auto flex min-h-[calc(100vh-3rem)] max-w-6xl flex-col gap-4" data-testid="room" :data-state="state">
    <!-- Toast 通知浮层 -->
    <div class="pointer-events-none fixed top-4 right-4 z-50 flex flex-col gap-2">
      <div
        v-for="t in toasts"
        :key="t.id"
        class="rounded-xl border border-white/10 bg-[#171c28]/95 px-3.5 py-2 text-xs font-medium text-white shadow-xl backdrop-blur"
      >
        {{ t.text }}
      </div>
    </div>

    <div v-if="state === 'left'" class="flex flex-1 flex-col items-center justify-center gap-5 py-20">
      <div class="rounded-2xl border border-white/10 bg-[#121620] px-8 py-8 text-center shadow-2xl">
        <p class="text-lg font-semibold text-white" data-testid="left-message">
          {{ leaveReason === 'kicked' ? '你已被移出房间' : '你已离开房间' }}
        </p>
        <p class="mt-1.5 text-xs text-slate-400">如需再次开黑，可返回加入页面重新进入</p>
        <button
          type="button"
          class="mt-5 rounded-xl bg-indigo-600 px-5 py-2.5 text-sm font-semibold text-white transition hover:bg-indigo-500"
          @click="emit('leave')"
        >
          返回首页
        </button>
      </div>
    </div>

    <template v-else>
      <!-- 顶部状态与遥测栏 -->
      <header class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-white/10 bg-[#121620] px-4 py-3 shadow-lg">
        <div class="flex flex-wrap items-center gap-3">
          <div class="flex items-center gap-2">
            <span
              class="h-2.5 w-2.5 rounded-full"
              :class="state === 'connected' ? 'bg-emerald-400 shadow-[0_0_8px_rgba(52,211,153,0.9)]' : 'bg-amber-400 animate-pulse'"
            />
            <strong class="font-mono text-sm tracking-wider text-white">房间 {{ room }}</strong>
          </div>
          <span class="inline-flex items-center gap-1 rounded-lg border border-white/8 bg-[#0b0e14] px-2.5 py-1 text-xs text-slate-300">
            <Users class="h-3.5 w-3.5 text-indigo-400" />
            {{ members.length }} / {{ maxParticipants }}
          </span>
          <div
            class="hidden items-center gap-2 rounded-lg border border-white/8 bg-[#0b0e14] px-2.5 py-1 text-xs sm:inline-flex"
            data-testid="net-stats"
          >
            <Signal class="h-3.5 w-3.5" :class="rttColor" />
            <span :class="rttColor" class="font-mono">
              {{ netStats.rttMs !== null ? `${netStats.rttMs} ms` : '-- ms' }}
            </span>
            <span class="text-slate-600">·</span>
            <span class="font-mono text-slate-400">
              丢包 {{ netStats.lossPct !== null ? `${netStats.lossPct}%` : '--' }}
            </span>
            <span class="text-slate-600">·</span>
            <span class="font-mono text-slate-400">↓{{ netStats.kbpsIn }} ↑{{ netStats.kbpsOut }} kbps</span>
          </div>
        </div>

        <div class="flex items-center gap-2">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border border-white/10 bg-[#1a202d] px-3 py-1.5 text-xs font-medium text-slate-200 transition hover:bg-[#242c3e]"
            @click="copyInvite"
          >
            <Check v-if="copied" class="h-3.5 w-3.5 text-emerald-400" />
            <Copy v-else class="h-3.5 w-3.5 text-indigo-400" />
            {{ copied ? '已复制' : '复制邀请链接' }}
          </button>

          <button
            type="button"
            class="relative inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-medium transition"
            :class="
              showChat
                ? 'border-indigo-500/40 bg-indigo-500/15 text-indigo-200'
                : 'border-white/10 bg-[#1a202d] text-slate-300 hover:bg-[#242c3e]'
            "
            @click="toggleChat"
          >
            <MessageSquare class="h-3.5 w-3.5" />
            聊天
            <span
              v-if="unreadChat > 0"
              class="rounded-full bg-rose-500 px-1.5 text-[10px] font-bold text-white"
            >
              {{ unreadChat }}
            </span>
          </button>

          <button
            type="button"
            title="音频与热键设置"
            class="inline-flex items-center justify-center rounded-xl border border-white/10 bg-[#1a202d] p-2 text-slate-300 transition hover:bg-[#242c3e] hover:text-white"
            @click="showSettings = true"
          >
            <Settings class="h-4 w-4" />
          </button>

          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border border-rose-500/30 bg-rose-500/10 px-3 py-1.5 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20"
            @click="leave"
          >
            <LogOut class="h-3.5 w-3.5" />
            退出
          </button>
        </div>
      </header>

      <p
        v-if="stateText"
        class="rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs font-medium text-amber-200"
        data-testid="banner"
      >
        {{ stateText }}
      </p>

      <!-- 主内容区：成员网格 + 可选聊天栏 -->
      <div class="flex flex-1 flex-col gap-4 lg:flex-row">
        <div class="flex-1">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
            <ParticipantCard
              v-for="p in members"
              :key="p.id"
              :participant="p"
              :is-self="p.id === self"
              :is-host="p.id === roster?.host"
              :can-moderate="isHost"
              :speaking="speaking.has(p.id === self ? SELF : p.id)"
              :level="levels.get(p.id === self ? SELF : p.id) ?? 0"
              :initial-volume="savedVolumeFor(p.nick)"
              @volume="onPeerVolume(p.id, p.nick, $event)"
              @mute="session.muteOther(p.id, true)"
              @kick="session.kick(p.id)"
            />
          </div>

          <div
            v-if="members.length === 1 && state === 'connected'"
            class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-dashed border-white/10 bg-[#121620]/60 px-5 py-4 text-xs text-slate-400"
          >
            <span>房间里目前只有你一个人，点击右上角「复制邀请链接」发给队友即可开黑。</span>
            <button
              type="button"
              class="rounded-lg border border-indigo-500/35 bg-indigo-500/15 px-3 py-1.5 font-medium text-indigo-300 hover:bg-indigo-500/25"
              @click="copyInvite"
            >
              复制链接
            </button>
          </div>
        </div>

        <ChatPanel
          v-if="showChat"
          :messages="chatMessages"
          :self-id="self"
          :disabled="state !== 'connected'"
          @send="session.sendChat($event)"
          @close="showChat = false"
        />
      </div>

      <!-- 底部悬浮语音控制坞 -->
      <footer
        class="sticky bottom-3 z-20 flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-white/10 bg-[#121620]/95 px-4 py-3 shadow-2xl backdrop-blur"
      >
        <div class="flex flex-wrap items-center gap-2.5">
          <button
            type="button"
            :disabled="state !== 'connected'"
            class="inline-flex items-center gap-2 rounded-xl border px-4 py-2 text-xs font-semibold transition disabled:opacity-45"
            :class="
              micOn
                ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-300 hover:bg-emerald-500/25'
                : 'border-rose-500/40 bg-rose-500/15 text-rose-300 hover:bg-rose-500/25'
            "
            @click="toggleMic"
          >
            <Mic v-if="micOn" class="h-4 w-4" />
            <MicOff v-else class="h-4 w-4" />
            {{ micText }}
          </button>

          <button
            type="button"
            :disabled="state !== 'connected'"
            class="inline-flex items-center gap-2 rounded-xl border px-3.5 py-2 text-xs font-semibold transition disabled:opacity-45"
            :class="
              selfDeafened
                ? 'border-amber-500/40 bg-amber-500/15 text-amber-300 hover:bg-amber-500/25'
                : 'border-white/10 bg-[#1a202d] text-slate-200 hover:bg-[#242c3e]'
            "
            @click="toggleDeafen"
          >
            <HeadphoneOff v-if="selfDeafened" class="h-4 w-4" />
            <Headphones v-else class="h-4 w-4" />
            拒听
          </button>

          <select
            v-model="mode"
            aria-label="语音模式"
            :disabled="!mic"
            class="rounded-xl border border-white/10 bg-[#0b0e14] px-3 py-2 text-xs text-slate-200 outline-none focus:border-indigo-500 disabled:opacity-45"
          >
            <option value="free">自由麦</option>
            <option value="vad">语音激活</option>
            <option value="ptt">按住说话（{{ formatKeyCode(pttKey) }}）</option>
          </select>
        </div>

        <!-- 本地实时声浪条 + 门限/按键状态 -->
        <div class="flex min-w-[200px] flex-1 items-center justify-end gap-3">
          <div v-if="mic" class="flex w-full max-w-xs items-center gap-2.5">
            <span class="shrink-0 text-[11px] text-slate-400">
              <template v-if="mode === 'ptt'">{{ pttHeld ? '发射中' : `按住 ${formatKeyCode(pttKey)}` }}</template>
              <template v-else-if="mode === 'vad'">语音门限</template>
              <template v-else>麦电平</template>
            </span>
            <div class="relative h-2 flex-1 overflow-hidden rounded-full bg-slate-800">
              <div
                class="h-full rounded-full transition-[width] duration-75"
                :class="selfMuted ? 'bg-slate-600' : speaking.has(SELF) ? 'bg-emerald-400' : 'bg-indigo-400/75'"
                :style="{ width: selfMuted ? '0%' : `${selfLevelPct}%` }"
              />
              <div
                v-if="mode === 'vad'"
                class="absolute top-0 bottom-0 w-0.5 bg-amber-400"
                :style="{ left: `${thresholdPct}%` }"
              />
            </div>
            <input
              v-if="mode === 'vad'"
              v-model.number="sensitivity"
              type="range"
              min="0.005"
              max="0.2"
              step="0.005"
              aria-label="语音激活灵敏度"
              class="h-1.5 w-20 cursor-pointer accent-amber-400"
            />
          </div>
          <span v-else class="text-xs text-slate-500">当前为仅收听模式，点左侧「开麦」随时发言</span>
        </div>
      </footer>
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
      @update-sensitivity="sensitivity = $event"
      @update-ptt-key="pttKey = $event"
      @update-cue-enabled="cueEnabled = $event"
      @update-cue-volume="cueVolume = $event"
      @test-cue="audio.cue('join')"
    />
  </section>
</template>
