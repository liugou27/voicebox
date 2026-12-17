<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { AudioEngine, getMic, type Meter } from '../audio/AudioEngine'
import type { Roster } from '../session/roster'
import type { RoomSession, SessionDebug, SessionState } from '../session/types'
import ParticipantCard from './ParticipantCard.vue'

type Mode = 'free' | 'vad' | 'ptt'

const SELF = 'self'
const PTT_KEY = 'Space'
const STATE_TEXT: Record<SessionState, string> = {
  idle: '',
  connecting: '连接中…',
  connected: '',
  reconnecting: '重连中…',
  disconnected: '连接已断开，请刷新页面重试',
  left: '',
}

const props = defineProps<{
  session: RoomSession
  debug: SessionDebug
  audio: AudioEngine
  micTrack: MediaStreamTrack | null
  room: string
}>()
const emit = defineEmits<{ leave: [] }>()

const roster = ref<Roster | null>(null)
const state = ref<SessionState>('connecting')
const leaveReason = ref<'kicked' | null>(null)
const speaking = ref(new Set<string>())
const mode = ref<Mode>('free')
const sensitivity = ref(0.02)
const pttHeld = ref(false)
const mic = ref<MediaStreamTrack | null>(props.micTrack)
const inputId = ref('')
const selfMuted = ref(false)
const selfDeafened = ref(false)
const copied = ref(false)
const inputs = ref<MediaDeviceInfo[]>([])
const outputs = ref<MediaDeviceInfo[]>([])
const outputsSupported = ref(false)

let probe: Meter | null = null
let probeTrack: MediaStreamTrack | null = null
const offs: (() => void)[] = []

const self = computed(() => roster.value?.self ?? '')
const isHost = computed(() => !!roster.value && roster.value.host === roster.value.self)
const members = computed(() =>
  [...(roster.value?.members.values() ?? [])].sort(
    (a, b) => Number(b.id === self.value) - Number(a.id === self.value),
  ),
)
const micOn = computed(() => !!mic.value && !selfMuted.value)
const micText = computed(() => (!mic.value ? '开麦' : selfMuted.value ? '取消静音' : '静音'))
const stateText = computed(() => STATE_TEXT[state.value])

function setSpeaking(id: string, on: boolean) {
  if (speaking.value.has(id) === on) return
  const next = new Set(speaking.value)
  if (on) next.add(id)
  else next.delete(id)
  speaking.value = next
  if (id === SELF) applyMic()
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
  // clone() 有独立的 enabled 开关：发送轨被门控关掉后，检测仍拿到原始声音。
  probeTrack = track.clone()
  probe = props.audio.meterLocal(new MediaStream([probeTrack]), (s) => setSpeaking(SELF, s))
  props.audio.setThreshold(probe, sensitivity.value)
}

async function enableMic() {
  const track = await getMic()
  await props.session.startMicrophone(track)
  mic.value = track
  inputId.value = track.getSettings().deviceId ?? ''
  startProbe()
  if (selfMuted.value) {
    selfMuted.value = false
    props.session.setMuted(false)
  }
  applyMic()
}

async function toggleMic() {
  if (!mic.value) {
    await enableMic()
    return
  }
  selfMuted.value = !selfMuted.value
  applyMic()
  props.session.setMuted(selfMuted.value)
  props.audio.cue('mute')
}

function toggleDeafen() {
  selfDeafened.value = !selfDeafened.value
  props.audio.setDeafened(selfDeafened.value)
  if (selfDeafened.value) {
    selfMuted.value = true
    applyMic()
  }
  props.session.setDeafened(selfDeafened.value)
  props.audio.cue('deafen')
}

async function switchInput(event: Event) {
  const old = mic.value
  const track = await getMic((event.target as HTMLSelectElement).value)
  if (old) await props.session.replaceMicTrack(track)
  else await props.session.startMicrophone(track)
  mic.value = track
  inputId.value = track.getSettings().deviceId ?? ''
  old?.stop()
  startProbe()
  applyMic()
}

async function switchOutput(event: Event) {
  await props.audio.setOutput((event.target as HTMLSelectElement).value)
}

function isTyping(e: KeyboardEvent) {
  const t = e.target as HTMLElement | null
  return !!t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable)
}

function onKeyDown(e: KeyboardEvent) {
  if (e.code !== PTT_KEY || e.repeat || isTyping(e)) return
  e.preventDefault()
  pttHeld.value = true
  applyMic()
}

function onKeyUp(e: KeyboardEvent) {
  if (e.code !== PTT_KEY || isTyping(e)) return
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
  window.setTimeout(() => (copied.value = false), 1500)
}

function leave() {
  props.session.leave()
  emit('leave')
}

watch(mode, applyMic)
watch(sensitivity, (v) => {
  if (probe) props.audio.setThreshold(probe, v)
})

onMounted(async () => {
  offs.push(
    props.session.on('state', (e) => {
      const prevState = state.value
      state.value = e.state
      if (e.reason === 'kicked') leaveReason.value = 'kicked'
      // 断线自动重连恢复后，将本地保持的静音/拒听状态同步回新会话。
      if (e.state === 'connected' && prevState === 'reconnecting') {
        if (selfDeafened.value) props.session.setDeafened(true)
        else if (selfMuted.value) props.session.setMuted(true)
      }
    }),
    props.session.on('participants', (r) => {
      const prev = roster.value
      roster.value = r
      // 被房主静音时把本地麦克风同步为关闭。
      if (r.members.get(r.self)?.muted && !selfMuted.value) {
        selfMuted.value = true
        applyMic()
      }
      if (!prev) return
      for (const id of r.members.keys()) if (id !== r.self && !prev.members.has(id)) props.audio.cue('join')
      for (const id of prev.members.keys()) if (id !== r.self && !r.members.has(id)) props.audio.cue('leave')
    }),
    props.session.on('track', (e) => {
      if (e.stream) props.audio.attachRemote(e.id, e.stream, (s) => setSpeaking(e.id, s))
      else props.audio.detachRemote(e.id)
    }),
  )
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
})

onBeforeUnmount(() => {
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
  <section class="room" data-testid="room" :data-state="state">
    <div v-if="state === 'left'" class="overlay">
      <p data-testid="left-message">{{ leaveReason === 'kicked' ? '你已被移出房间' : '你已离开房间' }}</p>
      <button class="primary" @click="emit('leave')">返回首页</button>
    </div>
    <template v-else>
      <header class="row">
        <strong>房间 {{ room }}</strong>
        <button @click="copyInvite">{{ copied ? '已复制' : '复制邀请链接' }}</button>
        <button class="danger" @click="leave">退出</button>
      </header>
      <p v-if="stateText" class="banner" data-testid="banner">{{ stateText }}</p>
      <div class="cards">
        <ParticipantCard
          v-for="p in members"
          :key="p.id"
          :participant="p"
          :is-self="p.id === self"
          :is-host="p.id === roster?.host"
          :can-moderate="isHost"
          :speaking="speaking.has(p.id === self ? SELF : p.id)"
          @volume="audio.setVolume(p.id, $event)"
          @mute="session.muteOther(p.id, true)"
          @kick="session.kick(p.id)"
        />
      </div>
      <footer class="row controls">
        <button :class="{ on: micOn }" :disabled="state !== 'connected'" @click="toggleMic">{{ micText }}</button>
        <button :class="{ on: selfDeafened }" :disabled="state !== 'connected'" @click="toggleDeafen">拒听</button>
        <select v-model="mode" aria-label="语音模式" :disabled="!mic">
          <option value="free">自由麦</option>
          <option value="vad">语音激活</option>
          <option value="ptt">按住说话（空格）</option>
        </select>
        <label v-if="mode === 'vad'" class="row">
          灵敏度
          <input v-model.number="sensitivity" type="range" min="0.005" max="0.2" step="0.005" />
        </label>
        <select v-if="inputs.length > 1" aria-label="输入设备" :value="inputId" @change="switchInput">
          <option v-for="d in inputs" :key="d.deviceId" :value="d.deviceId">{{ d.label || d.deviceId }}</option>
        </select>
        <select v-if="outputsSupported && outputs.length > 1" aria-label="输出设备" @change="switchOutput">
          <option v-for="d in outputs" :key="d.deviceId" :value="d.deviceId">{{ d.label || d.deviceId }}</option>
        </select>
      </footer>
    </template>
  </section>
</template>

<style scoped>
.room { display: grid; gap: 16px; }
.cards { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 12px; }
.banner { margin: 0; padding: 8px 12px; border-radius: 8px; background: #2a2410; color: #f5c542; }
.controls { position: sticky; bottom: 0; padding: 12px 0; background: #14161a; }
.overlay { display: grid; gap: 16px; place-items: center; padding: 20vh 0; }
</style>
