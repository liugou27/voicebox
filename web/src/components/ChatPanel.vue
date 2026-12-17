<script setup lang="ts">
import { Check, Copy, MessageSquare, Send, X } from 'lucide-vue-next'
import { nextTick, ref, watch } from 'vue'
import type { ChatMessage } from '../session/types'

const props = defineProps<{
  messages: ChatMessage[]
  selfId: string
  disabled: boolean
}>()

const emit = defineEmits<{ send: [text: string]; close: [] }>()

const draft = ref('')
const listRef = ref<HTMLElement | null>(null)
const copiedId = ref('')

function formatTime(ts: number): string {
  const d = new Date(ts)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

function submit() {
  const text = draft.value.trim()
  if (!text || props.disabled) return
  emit('send', text)
  draft.value = ''
}

function onKeyDown(e: KeyboardEvent) {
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
  }, 1200)
}

watch(
  () => props.messages.length,
  async () => {
    await nextTick()
    if (listRef.value) {
      listRef.value.scrollTop = listRef.value.scrollHeight
    }
  },
)
</script>

<template>
  <aside
    class="flex h-[420px] flex-col rounded-2xl border border-white/10 bg-[#121620] lg:h-[calc(100vh-12.5rem)] lg:w-80 xl:w-96"
    data-testid="chat-panel"
  >
    <header class="flex items-center justify-between border-b border-white/8 px-4 py-3">
      <div class="flex items-center gap-2">
        <MessageSquare class="h-4 w-4 text-indigo-400" />
        <h2 class="text-sm font-semibold text-white">房间文字聊天</h2>
      </div>
      <button
        type="button"
        class="rounded-lg p-1 text-slate-400 transition hover:bg-white/5 hover:text-white lg:hidden"
        @click="emit('close')"
      >
        <X class="h-4 w-4" />
      </button>
    </header>

    <div ref="listRef" data-testid="chat-list" class="flex-1 space-y-2.5 overflow-y-auto px-3.5 py-3">
      <p v-if="messages.length === 0" class="py-8 text-center text-xs text-slate-500">
        暂无消息，可在这里发送游戏房号、密码或开黑链接
      </p>

      <template v-for="m in messages" :key="m.id">
        <div v-if="m.system" class="py-0.5 text-center text-[11px] text-slate-500">
          {{ m.text }}
        </div>
        <div v-else class="group rounded-xl border border-white/5 bg-[#0c0f16] px-3 py-2">
          <div class="mb-1 flex items-center justify-between gap-2">
            <span class="truncate text-xs font-semibold" :class="m.senderId === selfId ? 'text-indigo-300' : 'text-emerald-300'">
              {{ m.senderNick }}
            </span>
            <div class="flex items-center gap-1.5">
              <button
                type="button"
                title="复制消息"
                class="opacity-0 transition group-hover:opacity-100"
                @click="copyMsg(m)"
              >
                <Check v-if="copiedId === m.id" class="h-3 w-3 text-emerald-400" />
                <Copy v-else class="h-3 w-3 text-slate-400 hover:text-white" />
              </button>
              <span class="font-mono text-[10px] text-slate-500">{{ formatTime(m.ts) }}</span>
            </div>
          </div>
          <p class="whitespace-pre-wrap break-words text-xs leading-relaxed text-slate-200">{{ m.text }}</p>
        </div>
      </template>
    </div>

    <form class="border-t border-white/8 p-3" @submit.prevent="submit">
      <div class="flex items-end gap-2">
        <textarea
          v-model="draft"
          data-testid="chat-input"
          rows="1"
          maxlength="500"
          :disabled="disabled"
          placeholder="发游戏房号、密码或消息 (Enter 发送)"
          class="max-h-24 min-h-[38px] flex-1 resize-none rounded-xl border border-white/10 bg-[#0b0e14] px-3 py-2 text-xs text-white placeholder-slate-500 outline-none focus:border-indigo-500"
          @keydown="onKeyDown"
        />
        <button
          type="submit"
          aria-label="发送消息"
          :disabled="disabled || !draft.trim()"
          class="flex h-[38px] w-[38px] shrink-0 items-center justify-center rounded-xl bg-indigo-600 text-white transition hover:bg-indigo-500 disabled:opacity-40"
        >
          <Send class="h-4 w-4" />
        </button>
      </div>
    </form>
  </aside>
</template>
