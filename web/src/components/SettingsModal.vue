<script setup lang="ts">
import { Keyboard, Mic, Settings, Volume2, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref } from 'vue'
import { formatKeyCode, type VoiceMode } from '../prefs'

const props = defineProps<{
  inputs: MediaDeviceInfo[]
  outputs: MediaDeviceInfo[]
  outputsSupported: boolean
  inputId: string
  outputId: string
  mode: VoiceMode
  sensitivity: number
  pttKey: string
  cueEnabled: boolean
  cueVolume: number
  micLevel: number
  micSpeaking: boolean
}>()

const emit = defineEmits<{
  close: []
  switchInput: [deviceId: string]
  switchOutput: [deviceId: string]
  updateSensitivity: [value: number]
  updatePttKey: [code: string]
  updateCueEnabled: [enabled: boolean]
  updateCueVolume: [volume: number]
  testCue: []
}>()

const recordingKey = ref(false)
const levelPct = computed(() => Math.min(100, Math.round(props.micLevel * 450)))
const thresholdPct = computed(() => Math.min(100, Math.round((props.sensitivity / 0.2) * 100)))

function onRecordKey(e: KeyboardEvent) {
  if (!recordingKey.value) return
  e.preventDefault()
  e.stopPropagation()
  recordingKey.value = false
  window.removeEventListener('keydown', onRecordKey, true)
  if (e.code !== 'Escape') {
    emit('updatePttKey', e.code)
  }
}

function startRecording() {
  if (recordingKey.value) return
  recordingKey.value = true
  window.addEventListener('keydown', onRecordKey, true)
}

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onRecordKey, true)
})
</script>

<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-4 backdrop-blur-sm"
    @click.self="emit('close')"
  >
    <div class="w-full max-w-md space-y-5 rounded-2xl border border-white/10 bg-[#121620] p-6 shadow-2xl">
      <header class="flex items-center justify-between border-b border-white/8 pb-3">
        <div class="flex items-center gap-2">
          <Settings class="h-4 w-4 text-indigo-400" />
          <h2 class="text-base font-semibold text-white">音频与热键设置</h2>
        </div>
        <button type="button" class="rounded-lg p-1 text-slate-400 hover:bg-white/5 hover:text-white" @click="emit('close')">
          <X class="h-4 w-4" />
        </button>
      </header>

      <div class="space-y-4">
        <div>
          <label class="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-slate-300">
            <Mic class="h-3.5 w-3.5 text-emerald-400" />
            输入设备（麦克风）
          </label>
          <select
            :value="inputId"
            class="w-full rounded-xl border border-white/10 bg-[#0b0e14] px-3 py-2 text-xs text-slate-200 outline-none focus:border-indigo-500"
            @change="emit('switchInput', ($event.target as HTMLSelectElement).value)"
          >
            <option v-for="d in inputs" :key="d.deviceId" :value="d.deviceId">
              {{ d.label || `麦克风 (${d.deviceId.slice(0, 6)})` }}
            </option>
          </select>
        </div>

        <div>
          <label class="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-slate-300">
            <Volume2 class="h-3.5 w-3.5 text-indigo-400" />
            输出设备（扬声器 / 耳机）
          </label>
          <select
            v-if="outputsSupported && outputs.length > 0"
            :value="outputId"
            class="w-full rounded-xl border border-white/10 bg-[#0b0e14] px-3 py-2 text-xs text-slate-200 outline-none focus:border-indigo-500"
            @change="emit('switchOutput', ($event.target as HTMLSelectElement).value)"
          >
            <option v-for="d in outputs" :key="d.deviceId" :value="d.deviceId">
              {{ d.label || `扬声器 (${d.deviceId.slice(0, 6)})` }}
            </option>
          </select>
          <p v-else class="text-xs text-slate-500">当前浏览器仅支持在系统设置中切换输出设备。</p>
        </div>

        <div class="rounded-xl border border-white/8 bg-[#0b0e14] p-3.5">
          <div class="mb-2 flex items-center justify-between text-xs">
            <span class="text-slate-300">实时麦克风音量 &amp; 激活门限</span>
            <span class="font-mono text-amber-300">{{ Math.round(sensitivity * 1000) }}</span>
          </div>
          <div class="relative h-2.5 w-full overflow-hidden rounded-full bg-slate-800">
            <div
              class="h-full rounded-full transition-[width] duration-75"
              :class="micSpeaking ? 'bg-emerald-400' : 'bg-indigo-400/70'"
              :style="{ width: `${levelPct}%` }"
            />
            <div
              class="absolute top-0 bottom-0 w-0.5 bg-amber-400 shadow-[0_0_6px_rgba(251,191,36,0.9)]"
              :style="{ left: `${thresholdPct}%` }"
            />
          </div>
          <input
            type="range"
            min="0.005"
            max="0.2"
            step="0.005"
            :value="sensitivity"
            class="mt-3 h-1.5 w-full cursor-pointer accent-amber-400"
            @input="emit('updateSensitivity', Number(($event.target as HTMLInputElement).value))"
          />
          <p class="mt-1 text-[11px] text-slate-500">
            在「语音激活」模式下，绿色超过黄线即自动开麦，低于黄线 300 ms 后自动闭麦。
          </p>
        </div>

        <div class="flex items-center justify-between rounded-xl border border-white/8 bg-[#0b0e14] px-3.5 py-2.5">
          <div class="flex items-center gap-2 text-xs text-slate-300">
            <Keyboard class="h-3.5 w-3.5 text-indigo-400" />
            <span>按住说话按键（页面聚焦时有效）</span>
          </div>
          <button
            type="button"
            class="rounded-lg border px-2.5 py-1 font-mono text-xs transition"
            :class="
              recordingKey
                ? 'border-amber-400 bg-amber-400/15 text-amber-300'
                : 'border-white/10 bg-[#181e2c] text-white hover:bg-[#21293c]'
            "
            @click="startRecording"
          >
            {{ recordingKey ? '请按键 (Esc 取消)' : formatKeyCode(pttKey) }}
          </button>
        </div>

        <div class="space-y-2.5 rounded-xl border border-white/8 bg-[#0b0e14] p-3.5">
          <div class="flex items-center justify-between text-xs text-slate-300">
            <span>进退房 / 开关麦 / 聊天提示音</span>
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="rounded-lg border border-indigo-500/35 bg-indigo-500/15 px-2 py-0.5 text-[11px] font-medium text-indigo-300 hover:bg-indigo-500/25"
                @click="emit('testCue')"
              >
                试听
              </button>
              <input
                type="checkbox"
                :checked="cueEnabled"
                class="h-4 w-4 accent-indigo-500"
                @change="emit('updateCueEnabled', ($event.target as HTMLInputElement).checked)"
              />
            </div>
          </div>
          <div v-if="cueEnabled" class="flex items-center gap-3 text-xs text-slate-400">
            <span class="shrink-0">提示音音量</span>
            <input
              type="range"
              min="0.2"
              max="1.5"
              step="0.05"
              :value="cueVolume"
              class="h-1.5 flex-1 cursor-pointer accent-indigo-500"
              @input="emit('updateCueVolume', Number(($event.target as HTMLInputElement).value))"
            />
            <span class="w-10 text-right font-mono text-[11px] text-slate-300">{{ Math.round(cueVolume * 100) }}%</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
