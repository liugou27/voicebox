<script setup lang="ts">
import { Volume2, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, type CSSProperties } from 'vue'
import { formatKeyCode, type VoiceMode } from '../prefs'
import LevelMeter from '../ui/LevelMeter.vue'
import Segmented from '../ui/Segmented.vue'

const MODE_OPTIONS: { value: VoiceMode; label: string }[] = [
  { value: 'free', label: '自由麦' },
  { value: 'vad', label: '语音激活' },
  { value: 'ptt', label: '按住说话' },
]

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
  updateMode: [mode: VoiceMode]
  updateSensitivity: [value: number]
  updatePttKey: [code: string]
  updateCueEnabled: [enabled: boolean]
  updateCueVolume: [volume: number]
  testCue: []
}>()

const recordingKey = ref(false)
const panelRef = ref<HTMLElement | null>(null)
const sensitivityStyle = computed(
  () => ({ '--p': `${((props.sensitivity - 0.005) / 0.195) * 100}%` }) as CSSProperties,
)
const cueVolumeStyle = computed(
  () => ({ '--p': `${((props.cueVolume - 0.2) / 1.3) * 100}%` }) as CSSProperties,
)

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

function onEsc(e: KeyboardEvent) {
  if (e.key === 'Escape' && !recordingKey.value) emit('close')
}

onMounted(() => {
  window.addEventListener('keydown', onEsc)
  panelRef.value?.focus()
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onEsc)
  window.removeEventListener('keydown', onRecordKey, true)
})
</script>

<template>
  <div class="fixed inset-0 z-50 grid place-items-center bg-black/75 p-4" @click.self="emit('close')">
    <div
      ref="panelRef"
      class="modal-panel animate-rise flex max-h-[min(86dvh,720px)] w-full max-w-[520px] flex-col overflow-hidden outline-none"
      role="dialog"
      aria-modal="true"
      aria-labelledby="settings-title"
      tabindex="-1"
    >
      <header class="flex shrink-0 items-center justify-between border-b border-line bg-well/65 px-5 py-3.5">
        <div class="flex items-center gap-2">
          <h2 id="settings-title" class="text-[14px] font-semibold">音频与输入设置</h2>
        </div>
        <button type="button" class="icon-btn" aria-label="关闭设置" @click="emit('close')">
          <X class="h-4 w-4" />
        </button>
      </header>

      <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-5">
        <!-- 组 1：拾音与触发 -->
        <section class="hw-well space-y-3.5 rounded-lg p-4">
          <h3 class="text-xs font-semibold text-ink-2">拾音与触发</h3>

          <Segmented
            :model-value="mode"
            :options="MODE_OPTIONS"
            aria-label="语音模式"
            @update:model-value="emit('updateMode', $event)"
          />

          <div class="flex items-center justify-between gap-4">
            <div>
              <span class="block text-[13px] font-medium text-ink">按住说话键位</span>
              <span class="block text-[11px] text-ink-3">窗口聚焦且焦点不在输入框时触发</span>
            </div>
            <button
              type="button"
              class="btn btn-sm font-mono"
              :class="recordingKey ? 'btn-primary' : 'btn-secondary'"
              @click="startRecording"
            >
              {{ recordingKey ? '请按键 (Esc 取消)' : formatKeyCode(pttKey) }}
            </button>
          </div>

          <div class="space-y-2 pt-1">
            <div class="flex items-center justify-between text-xs">
              <span class="font-medium text-ink-2">语音激活门限</span>
              <span class="font-mono tabular-nums text-ink-2">{{ Math.round(sensitivity * 1000) }}</span>
            </div>
            <LevelMeter
              :level="micLevel * 4.5"
              :speaking="micSpeaking"
              :threshold="sensitivity / 0.2"
              :ticks="36"
            />
            <input
              type="range"
              min="0.005"
              max="0.2"
              step="0.005"
              :value="sensitivity"
              aria-label="语音激活灵敏度"
              class="range"
              :style="sensitivityStyle"
              @input="emit('updateSensitivity', Number(($event.target as HTMLInputElement).value))"
            />
            <p class="text-[11px] text-ink-3">声波越过琥珀刻度线自动开麦，回落 300 ms 后闭麦。</p>
          </div>
        </section>

        <!-- 组 2：设备通道 -->
        <section class="hw-well space-y-3 rounded-lg p-4">
          <h3 class="text-xs font-semibold text-ink-2">设备通道</h3>

          <label class="block">
            <span class="mb-1.5 block text-xs font-medium text-ink-2">输入设备（麦克风）</span>
            <select
              :value="inputId"
              class="field"
              @change="emit('switchInput', ($event.target as HTMLSelectElement).value)"
            >
              <option v-for="d in inputs" :key="d.deviceId" :value="d.deviceId">
                {{ d.label || `麦克风 (${d.deviceId.slice(0, 6)})` }}
              </option>
            </select>
          </label>

          <div>
            <label v-if="outputsSupported && outputs.length > 0" class="block">
              <span class="mb-1.5 block text-xs font-medium text-ink-2">输出设备（扬声器 / 耳机）</span>
              <select
                :value="outputId"
                class="field"
                @change="emit('switchOutput', ($event.target as HTMLSelectElement).value)"
              >
                <option v-for="d in outputs" :key="d.deviceId" :value="d.deviceId">
                  {{ d.label || `扬声器 (${d.deviceId.slice(0, 6)})` }}
                </option>
              </select>
            </label>
            <div v-else class="flex items-start gap-2 rounded-md bg-surface/60 px-3 py-2 text-xs text-ink-3">
              <Volume2 class="mt-0.5 h-3.5 w-3.5 shrink-0 text-ink-2" aria-hidden="true" />
              <span>当前浏览器需在系统音频设置中切换输出设备。</span>
            </div>
          </div>
        </section>

        <!-- 组 3：提示音 -->
        <section class="hw-well space-y-3 rounded-lg p-4">
          <div class="flex items-center justify-between gap-4">
            <div>
              <span class="block text-[13px] font-medium text-ink">进退房与开关麦提示音</span>
              <span class="block text-[11px] text-ink-3">切入全屏游戏时靠声音感知房间动态</span>
            </div>
            <div class="flex shrink-0 items-center gap-2">
              <button type="button" class="btn btn-secondary btn-sm" @click="emit('testCue')">试听</button>
              <input
                type="checkbox"
                class="switch"
                :checked="cueEnabled"
                aria-label="提示音"
                @change="emit('updateCueEnabled', ($event.target as HTMLInputElement).checked)"
              />
            </div>
          </div>

          <div v-if="cueEnabled" class="flex items-center gap-3 pt-1">
            <span class="shrink-0 text-xs text-ink-2">音量</span>
            <input
              type="range"
              min="0.2"
              max="1.5"
              step="0.05"
              :value="cueVolume"
              aria-label="提示音音量"
              class="range"
              :style="cueVolumeStyle"
              @input="emit('updateCueVolume', Number(($event.target as HTMLInputElement).value))"
            />
            <span class="w-10 shrink-0 text-right font-mono text-xs tabular-nums text-ink-2">
              {{ Math.round(cueVolume * 100) }}%
            </span>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>
