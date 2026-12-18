<script setup lang="ts">
import { Check, Copy } from 'lucide-vue-next'
import { nextTick, ref, watch } from 'vue'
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
    class="flex min-h-0 flex-col bg-well/55 lg:border-l lg:border-line"
    data-testid="chat-panel"
  >
    <header class="hidden h-10 shrink-0 items-center justify-between border-b border-line px-4 lg:flex">
      <span class="text-[12px] font-semibold text-ink-2">文字聊天</span>
      <span class="font-mono text-[11px] text-ink-3">最近 50 条</span>
    </header>

    <div ref="listRef" data-testid="chat-list" class="min-h-0 flex-1 overflow-y-auto px-3.5 py-3">
      <div
        v-if="messages.length === 0"
        class="flex h-full min-h-[160px] flex-col justify-end pb-2 text-xs text-ink-3"
      >
        <p>这里适合发游戏房号、密码与开黑链接，离线后不落库。</p>
      </div>

      <div v-else class="space-y-2.5">
        <template v-for="m in messages" :key="m.id">
          <!-- 系统日志行：不用胶囊标签，直接做等宽时间+事件流水 -->
          <div v-if="m.system" class="flex items-baseline gap-2 py-0.5 text-[11px] text-ink-3">
            <span class="shrink-0 font-mono tabular-nums text-ink-off">{{ formatTime(m.ts) }}</span>
            <span class="min-w-0 truncate">{{ m.text }}</span>
          </div>

          <div
            v-else
            class="group -mx-1.5 flex items-start gap-2.5 rounded-md px-1.5 py-1 transition-colors hover:bg-white/[.03]"
          >
            <Avatar :name="m.senderNick" :size="28" class="mt-0.5" />
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <span
                  class="truncate text-[13px] font-semibold leading-tight"
                  :style="{ color: m.senderId === selfId ? 'var(--color-ink)' : nameColor(m.senderNick) }"
                >
                  {{ m.senderNick }}
                </span>
                <span class="shrink-0 font-mono text-[11px] tabular-nums text-ink-off">
                  {{ formatTime(m.ts) }}
                </span>
                <button
                  type="button"
                  class="icon-btn icon-btn-sm -my-1 ml-auto opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
                  title="复制消息"
                  aria-label="复制消息"
                  @click="copyMsg(m)"
                >
                  <Check v-if="copiedId === m.id" class="h-3 w-3 text-speak-text" />
                  <Copy v-else class="h-3 w-3" />
                </button>
              </div>
              <p class="mt-0.5 whitespace-pre-wrap break-words text-[13px] leading-[1.45] text-ink-2">
                {{ m.text }}
              </p>
            </div>
          </div>
        </template>
      </div>
    </div>

    <!-- 紧贴底栏的输入条：告别居中大圆角悬浮提示框与蓝色上箭头 -->
    <form class="shrink-0 border-t border-line bg-surface/55 p-2.5" @submit.prevent="submit">
      <div class="flex items-end gap-2">
        <textarea
          ref="inputRef"
          v-model="draft"
          data-testid="chat-input"
          rows="1"
          maxlength="500"
          :disabled="disabled"
          placeholder="发房号、密码或消息 (Enter)"
          class="field max-h-[108px] min-h-[36px] flex-1 resize-none py-[7px] leading-[20px]"
          @keydown="onKeyDown"
          @input="autoGrow"
        />
        <button
          type="submit"
          aria-label="发送消息"
          :disabled="disabled || !draft.trim()"
          class="btn btn-sm h-[36px] shrink-0 px-3"
          :class="draft.trim() && !disabled ? 'btn-primary' : 'btn-secondary'"
        >
          发送
        </button>
      </div>
    </form>
  </aside>
</template>
