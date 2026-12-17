<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { AudioEngine, getMic } from './audio/AudioEngine'
import JoinPage from './components/JoinPage.vue'
import RoomPage from './components/RoomPage.vue'
import type { JoinRequest } from './room'
import { SfuSession } from './session/SfuSession'

// 地址约定：/ 为首页，/r/{code} 为邀请链接；房间页不改变地址栏。
const roomCode = computed(() => location.pathname.match(/^\/r\/([A-Za-z0-9]+)$/)?.[1] ?? '')

interface Active {
  session: SfuSession
  audio: AudioEngine
  micTrack: MediaStreamTrack | null
  room: string
}

// 类实例用 shallowRef：ref 的深层解包会丢掉类的私有字段类型。
const active = shallowRef<Active | null>(null)
const joinError = ref('')

async function join(req: JoinRequest) {
  joinError.value = ''
  if (!navigator.mediaDevices?.getUserMedia) {
    joinError.value = '请用 Chrome、Edge 或 Safari 打开'
    return
  }
  const url = `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws`
  try {
    // AudioContext 与麦克风都在这次点击回调里创建：iOS 只在手势内放行，
    // 先完成采集再入房也避免权限弹窗耗尽入房超时。
    const audio = await AudioEngine.create()
    let micTrack: MediaStreamTrack | null = null
    if (!req.listenOnly) {
      try {
        micTrack = await getMic()
      } catch {
        // 麦克风不可用时以仅收听入房，房间里仍可点「开麦」重试。
      }
    }
    const session = new SfuSession({ url, micTrack })
    await session.join(req.room, req.nick)
    active.value = { session, audio, micTrack, room: req.room }
  } catch (err) {
    joinError.value = err instanceof Error ? err.message : String(err)
  }
}
</script>

<template>
  <main class="page">
    <RoomPage
      v-if="active"
      :session="active.session"
      :debug="active.session"
      :audio="active.audio"
      :mic-track="active.micTrack"
      :room="active.room"
      @leave="active = null"
    />
    <template v-else>
      <p v-if="joinError" class="error" role="alert">{{ joinError }}</p>
      <JoinPage :code="roomCode" @submit="join" />
    </template>
  </main>
</template>
