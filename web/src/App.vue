<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { wsEndpoint } from './api'
import { AudioEngine, getMic } from './audio/AudioEngine'
import JoinPage, { type JoinSubmitPayload } from './components/JoinPage.vue'
import RoomPage from './components/RoomPage.vue'
import { SfuSession } from './session/SfuSession'

// 地址约定：/ 为首页，/r/{code} 为邀请链接；房间页不改变地址栏。
const roomCode = computed(() => location.pathname.match(/^\/r\/([A-Za-z0-9]+)$/)?.[1] ?? '')

interface Active {
  session: SfuSession
  audio: AudioEngine
  micTrack: MediaStreamTrack | null
  room: string
  mode: JoinSubmitPayload['mode']
  sensitivity: number
  cueEnabled: boolean
}

// 类实例用 shallowRef：ref 的深层解包会丢掉类的私有字段类型。
const active = shallowRef<Active | null>(null)
const joinError = ref('')

async function join(req: JoinSubmitPayload) {
  joinError.value = ''
  if (!req.preAudio && !navigator.mediaDevices?.getUserMedia) {
    joinError.value = '请用 Chrome、Edge 或 Safari 打开'
    return
  }
  const url = wsEndpoint()
  try {
    // AudioContext 与麦克风都在这次点击回调里创建或复用试音实例，满足 iOS 手势与 30s 超时要求。
    const audio = req.preAudio ?? (await AudioEngine.create())
    let micTrack: MediaStreamTrack | null = req.preMic ?? null
    if (!req.listenOnly && !micTrack) {
      try {
        micTrack = await getMic(req.inputId || undefined)
      } catch {
        // 麦克风不可用时以仅收听入房，房间里仍可点「开麦」重试。
      }
    }
    const session = new SfuSession({ url, micTrack })
    await session.join(req.room, req.nick)
    history.replaceState(null, '', `/r/${req.room}`)
    active.value = {
      session,
      audio,
      micTrack,
      room: req.room,
      mode: req.mode,
      sensitivity: req.sensitivity,
      cueEnabled: req.cueEnabled,
    }
  } catch (err) {
    joinError.value = err instanceof Error ? err.message : String(err)
  }
}
</script>

<template>
  <main class="min-h-screen bg-[radial-gradient(ellipse_at_top,_rgba(79,70,229,0.14),_transparent_55%)] px-4">
    <RoomPage
      v-if="active"
      :session="active.session"
      :debug="active.session"
      :audio="active.audio"
      :mic-track="active.micTrack"
      :room="active.room"
      :initial-mode="active.mode"
      :initial-sensitivity="active.sensitivity"
      :initial-cue-enabled="active.cueEnabled"
      @leave="active = null"
    />
    <JoinPage v-else :code="roomCode" :external-error="joinError" @submit="join" />
  </main>
</template>
