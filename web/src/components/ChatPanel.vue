<script setup lang="ts">
import { Check, Copy, MessageCircle } from 'lucide-vue-next'
import { nextTick, onMounted, ref, watch } from 'vue'
import type { ChatMessage } from '../session/types'
import Avatar, { nameColor } from '../ui/Avatar.vue'

const props = defineProps<{
  messages: ChatMessage[]
  selfId: string
  disabled: boolean
}>()

const emit = defineEmits<{ send: [text: string] }>()

const draft = ref('')
const listRef = ref<HTMLElement | null>(null)
const inputRef = ref<HTMLTextAreaElement | null>(null)
const copiedId = ref('')

function formatTime(ts: number): string {
  const d = new Date(ts)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

/** 输入框随内容长高，最多约 4 行。 */
function autoGrow() {
  const el = inputRef.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = `${Math.min(el.scrollHeight, 108)}px`
}

function submit() {
  const text = draft.value.trim()
  if (!text || props.disabled) return
  emit('send', text)
  draft.value = ''
  void nextTick(autoGrow)
}

function onKeyDown(e: KeyboardEvent) {
  // 输入法组字时的回车是确认候选，不是发送。
  if (e.isComposing) return
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault()
    submit()
  }
}

async function copyMsg(m: ChatMessage) {
  await navigator.clipboard.writeText(m.text)
  copiedId.value = m.id
  window.setTimeout(() => {
    if (copiedId.value === m.id) copiedId.value = ''
  }, 1400)
}

function scrollBottom() {
  if (listRef.value) {
    listRef.value.scrollTop = listRef.value.scrollHeight
  }
}

onMounted(() => {
  void nextTick(scrollBottom)
})

watch(
  () => props.messages.length,
  async () => {
    await nextTick()
    scrollBottom()
  },
)
</script>

<template>
  <aside
    class="lounge-well mx-3 mb-2 flex min-h-0 flex-col overflow-hidden rounded-2xl lg:mx-0 lg:mb-5 lg:mr-5 lg:mt-2"
    data-testid="chat-panel"
  >
    <header class="flex h-11 shrink-0 items-center justify-between px-4">
      <div class="flex items-center gap-2 text-[13px] font-semibold text-ink">
        <MessageCircle class="h-4 w-4 text-accent-text" aria-hidden="true" />
        <span>文字随手聊</span>
      </div>
      <span class="text-[11px] text-ink-3">点击消息可复制</span>
    </header>

    <div ref="listRef" data-testid="chat-list" class="min-h-0 flex-1 overflow-y-auto px-3.5 py-2">
      <div
        v-if="messages.length === 0"
        class="flex h-full min-h-[160px] flex-col items-center justify-center px-4 text-center"
      >
        <p class="text-[13px] font-medium text-ink-2">语音不停，文字随手发</p>
        <p class="mt-1 text-xs leading-relaxed text-ink-3">游戏房号、密码或链接发在这里，队友轻点消息就能直接复制，离房后自动清空。</p>
      </div>

      <div v-else class="space-y-2.5 pb-2">
        <template v-for="m in messages" :key="m.id">
          <div v-if="m.system" class="py-1 text-center text-[11px] text-ink-3">
            <span>{{ m.text }}</span>
            <span class="ml-1.5 text-ink-off tabular-nums">{{ formatTime(m.ts) }}</span>
          </div>

          <button
            v-else
            type="button"
            class="group flex w-full items-start gap-2.5 rounded-xl px-2.5 py-2 text-left transition-colors hover:bg-surface/80 active:scale-[0.99]"
            title="点击复制内容"
            @click="copyMsg(m)"
          >
            <Avatar :name="m.senderNick" :size="30" class="mt-0.5" />
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <span
                  class="truncate text-[13px] font-semibold leading-tight"
                  :style="{ color: m.senderId === selfId ? 'var(--color-accent-text)' : nameColor(m.senderNick) }"
                >
                  {{ m.senderNick }}
                </span>
                <span class="shrink-0 text-[11px] tabular-nums text-ink-3">
                  {{ formatTime(m.ts) }}
                </span>
                <span
                  v-if="copiedId === m.id"
                  class="ml-auto inline-flex items-center gap-1 rounded-full bg-speak-soft px-2 py-0.5 text-[10px] font-medium text-speak-text"
                >
                  <Check class="h-3 w-3" />
                  已复制
                </span>
                <Copy
                  v-else
                  class="ml-auto h-3 w-3 shrink-0 text-ink-3 opacity-35 transition-opacity group-hover:opacity-100"
                  aria-hidden="true"
                />
              </div>
              <p class="mt-1 whitespace-pre-wrap break-words text-[13px] leading-[1.5] text-ink">
                {{ m.text }}
              </p>
            </div>
          </button>
        </template>
      </div>
    </div>

    <form class="shrink-0 bg-surface/65 p-3" @submit.prevent="submit">
      <div class="flex items-end gap-2">
        <textarea
          ref="inputRef"
          v-model="draft"
          data-testid="chat-input"
          rows="1"
          maxlength="500"
          :disabled="disabled"
          placeholder="发游戏房号、密码或消息 (Enter)"
          class="field max-h-[108px] min-h-[38px] flex-1 resize-none bg-bg py-[8px] leading-[20px]"
          @keydown="onKeyDown"
          @input="autoGrow"
        />
        <button
          type="submit"
          aria-label="发送消息"
          :disabled="disabled || !draft.trim()"
          class="btn h-[38px] shrink-0 px-3.5"
          :class="draft.trim() && !disabled ? 'btn-primary' : 'btn-secondary'"
        >
          发送
        </button>
      </div>
    </form>
  </aside>
</template>
