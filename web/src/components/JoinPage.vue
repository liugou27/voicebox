<script setup lang="ts">
import { computed, ref } from 'vue'
import { NICK_MAX, ROOM_RE, createRoomCode, normalizeNick, normalizeRoom, type JoinRequest } from '../room'

const props = defineProps<{ code: string }>()
const emit = defineEmits<{ submit: [payload: JoinRequest] }>()

const room = ref(props.code ? normalizeRoom(props.code) : '')
const nick = ref(localStorage.getItem('nick') ?? '')
const listenOnly = ref(false)
const error = ref('')

const valid = computed(
  () => ROOM_RE.test(normalizeRoom(room.value)) && normalizeNick(nick.value).length > 0 && normalizeNick(nick.value).length <= NICK_MAX,
)

function create() {
  room.value = createRoomCode()
  history.replaceState(null, '', `/r/${room.value}`)
}

function submit() {
  const payload: JoinRequest = { room: normalizeRoom(room.value), nick: normalizeNick(nick.value), listenOnly: listenOnly.value }
  if (!ROOM_RE.test(payload.room)) {
    error.value = '房间码应为 10 位字母或数字'
    return
  }
  if (!payload.nick || payload.nick.length > NICK_MAX) {
    error.value = '昵称应为 1–24 个字符'
    return
  }
  localStorage.setItem('nick', payload.nick)
  emit('submit', payload)
}
</script>

<template>
  <section class="join">
    <h1>voicebox</h1>
    <form @submit.prevent="submit">
      <label>
        昵称
        <input v-model="nick" data-testid="nick" :maxlength="NICK_MAX" autocomplete="nickname" />
      </label>
      <label>
        房间码
        <span class="row">
          <input v-model="room" data-testid="room" maxlength="10" autocomplete="off" spellcheck="false" />
          <button type="button" @click="create">创建房间</button>
        </span>
      </label>
      <label class="row">
        <input v-model="listenOnly" type="checkbox" />
        仅收听
      </label>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <button class="primary" type="submit" :disabled="!valid">加入房间</button>
    </form>
  </section>
</template>

<style scoped>
.join { display: grid; gap: 16px; max-width: 360px; margin: 8vh auto 0; }
label { display: grid; gap: 6px; }
.row > input[type='text'], .row > input:not([type]) { flex: 1; }
</style>
