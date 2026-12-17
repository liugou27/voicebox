<script setup lang="ts">
import type { Participant } from '../session/types'

defineProps<{
  participant: Participant
  isSelf: boolean
  isHost: boolean
  canModerate: boolean
  speaking: boolean
}>()

const emit = defineEmits<{ volume: [value: number]; mute: []; kick: [] }>()
</script>

<template>
  <article class="card" data-testid="card" :data-self="isSelf" :data-host="isHost" :data-id="participant.id">
    <header>
      <strong>{{ participant.nick }}</strong>
      <span v-if="isHost" class="badge">房主</span>
      <span v-if="isSelf" class="badge">我</span>
      <span v-if="participant.muted" class="state">静音</span>
      <span v-if="participant.deafened" class="state">拒听</span>
    </header>
    <div class="bar" :class="{ active: speaking }" />
    <div v-if="!isSelf" class="row">
      <input
        type="range"
        min="0"
        max="2"
        step="0.05"
        value="1"
        aria-label="音量"
        @input="emit('volume', Number(($event.target as HTMLInputElement).value))"
      />
      <template v-if="canModerate">
        <button @click="emit('mute')">静音</button>
        <button class="danger" @click="emit('kick')">移出</button>
      </template>
    </div>
  </article>
</template>

<style scoped>
.card { padding: 12px; border-radius: 12px; background: #1b1e24; border: 1px solid #2a2f37; display: grid; gap: 8px; }
.card header { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.badge { font-size: 12px; padding: 1px 6px; border-radius: 6px; background: #2f6fed; color: #fff; }
.state { font-size: 12px; color: #9aa0a6; }
.bar { height: 4px; border-radius: 2px; background: #2a2f37; }
.bar.active { background: #2fd06a; }
input[type='range'] { width: 110px; padding: 0; border: 0; background: none; }
</style>
