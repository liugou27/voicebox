import workletUrl from './levelWorklet.js?url'

export type Cue = 'join' | 'leave' | 'mute' | 'unmute' | 'deafen' | 'undeafen' | 'chat'

export interface Meter {
  node: AudioWorkletNode
  stop(): void
}

interface Sink {
  source: MediaStreamAudioSourceNode
  gain: GainNode
  meter: AudioWorkletNode
  el: HTMLAudioElement
  volume: number
}

export class AudioEngine {
  readonly ctx: AudioContext
  private sinks = new Map<string, Sink>()
  private deafened = false
  cueEnabled = true
  cueVolume = 1

  private constructor(ctx: AudioContext) {
    this.ctx = ctx
  }

  /** 必须在用户点击回调里调用：iOS 只在手势内允许创建与恢复 AudioContext。 */
  static async create(): Promise<AudioEngine> {
    const ctx = new AudioContext()
    await ctx.resume()
    await ctx.audioWorklet.addModule(workletUrl)
    return new AudioEngine(ctx)
  }

  /** 接入一路远端音频。隐藏的静音 <audio> 让 Chromium 持续拉流并把它计入回声消除的参考信号，
   *  GainNode 负责单人音量；说话检测取自音量之前的原始信号。 */
  attachRemote(
    id: string,
    stream: MediaStream,
    onSpeaking: (speaking: boolean) => void,
    onLevel?: (level: number) => void,
  ): void {
    this.detachRemote(id)
    const el = document.createElement('audio')
    el.muted = true
    el.autoplay = true
    el.setAttribute('playsinline', '')
    el.srcObject = stream
    document.body.appendChild(el)
    void el.play().catch(() => {})

    const source = this.ctx.createMediaStreamSource(stream)
    const gain = this.ctx.createGain()
    source.connect(gain).connect(this.ctx.destination)
    const meter = this.meterNode(onSpeaking, onLevel)
    source.connect(meter)

    this.sinks.set(id, { source, gain, meter, el, volume: 1 })
    this.setVolume(id, 1)
  }

  detachRemote(id: string): void {
    const sink = this.sinks.get(id)
    if (!sink) return
    this.sinks.delete(id)
    sink.el.pause()
    sink.el.srcObject = null
    sink.el.remove()
    sink.source.disconnect()
    sink.gain.disconnect()
    sink.meter.disconnect()
  }

  setVolume(id: string, volume: number): void {
    const sink = this.sinks.get(id)
    if (!sink) return
    sink.volume = volume
    sink.gain.gain.value = this.deafened ? 0 : volume
  }

  /** 拒听只把远端增益置 0，不暂停 AudioContext，提示音与本地检测继续工作。 */
  setDeafened(on: boolean): void {
    this.deafened = on
    for (const sink of this.sinks.values()) {
      sink.gain.gain.value = on ? 0 : sink.volume
    }
  }

  /** 对一路本地音频做说话检测与电平采集，返回的句柄用于调节灵敏度与释放。 */
  meterLocal(
    stream: MediaStream,
    onSpeaking: (speaking: boolean) => void,
    onLevel?: (level: number) => void,
  ): Meter {
    const meter = this.meterNode(onSpeaking, onLevel)
    const source = this.ctx.createMediaStreamSource(stream)
    source.connect(meter)
    return {
      node: meter,
      stop: () => {
        source.disconnect()
        meter.disconnect()
      },
    }
  }

  /** 进房前本地试音回听：将麦克风直通本地扬声器，返回停止函数。 */
  startMonitor(stream: MediaStream): () => void {
    const source = this.ctx.createMediaStreamSource(stream)
    const gain = this.ctx.createGain()
    gain.gain.value = 0.85
    source.connect(gain).connect(this.ctx.destination)
    return () => {
      source.disconnect()
      gain.disconnect()
    }
  }

  setThreshold(meter: Meter, threshold: number): void {
    meter.node.parameters.get('threshold')!.value = Math.max(0.0001, threshold)
  }

  /** 播放状态提示音：使用三角波双音旋律，保证在游戏音频背景下清晰可辨。 */
  cue(kind: Cue): void {
    if (!this.cueEnabled || this.ctx.state === 'closed') return
    if (this.ctx.state === 'suspended') void this.ctx.resume()

    interface Tone {
      freq: number
      offset: number
      dur: number
      gain: number
      wave: OscillatorType
    }
    const notes: Record<Cue, Tone[]> = {
      join: [
        { freq: 587.33, offset: 0, dur: 0.16, gain: 0.45, wave: 'triangle' },
        { freq: 880, offset: 0.09, dur: 0.24, gain: 0.52, wave: 'triangle' },
        { freq: 1760, offset: 0.09, dur: 0.2, gain: 0.16, wave: 'sine' },
      ],
      leave: [
        { freq: 523.25, offset: 0, dur: 0.16, gain: 0.45, wave: 'triangle' },
        { freq: 349.23, offset: 0.1, dur: 0.24, gain: 0.48, wave: 'triangle' },
      ],
      mute: [
        { freq: 440, offset: 0, dur: 0.12, gain: 0.42, wave: 'triangle' },
        { freq: 311.13, offset: 0.075, dur: 0.18, gain: 0.46, wave: 'triangle' },
      ],
      unmute: [
        { freq: 349.23, offset: 0, dur: 0.12, gain: 0.42, wave: 'triangle' },
        { freq: 523.25, offset: 0.075, dur: 0.18, gain: 0.48, wave: 'triangle' },
      ],
      deafen: [
        { freq: 392, offset: 0, dur: 0.14, gain: 0.45, wave: 'triangle' },
        { freq: 246.94, offset: 0.09, dur: 0.22, gain: 0.5, wave: 'triangle' },
      ],
      undeafen: [
        { freq: 293.66, offset: 0, dur: 0.14, gain: 0.45, wave: 'triangle' },
        { freq: 493.88, offset: 0.09, dur: 0.22, gain: 0.5, wave: 'triangle' },
      ],
      chat: [
        { freq: 987.77, offset: 0, dur: 0.11, gain: 0.3, wave: 'triangle' },
        { freq: 1318.51, offset: 0.065, dur: 0.16, gain: 0.34, wave: 'sine' },
      ],
    }

    const filter = this.ctx.createBiquadFilter()
    filter.type = 'lowpass'
    filter.frequency.value = 3600
    filter.connect(this.ctx.destination)

    const scale = Math.max(0.1, Math.min(2, this.cueVolume))
    const t0 = this.ctx.currentTime
    for (const n of notes[kind]) {
      const osc = this.ctx.createOscillator()
      const gain = this.ctx.createGain()
      osc.type = n.wave
      osc.frequency.value = n.freq
      const peak = Math.min(0.85, n.gain * scale)
      gain.gain.setValueAtTime(0.0001, t0 + n.offset)
      gain.gain.linearRampToValueAtTime(peak, t0 + n.offset + 0.012)
      gain.gain.exponentialRampToValueAtTime(0.0001, t0 + n.offset + n.dur)
      osc.connect(gain).connect(filter)
      osc.start(t0 + n.offset)
      osc.stop(t0 + n.offset + n.dur + 0.02)
    }
  }

  /** 更换输出设备；浏览器不支持时返回 false。 */
  async setOutput(deviceId: string): Promise<boolean> {
    const ctx = this.ctx as AudioContext & { setSinkId?: (id: string) => Promise<void> }
    if (!ctx.setSinkId) return false
    await ctx.setSinkId(deviceId)
    return true
  }

  static async devices(): Promise<{ inputs: MediaDeviceInfo[]; outputs: MediaDeviceInfo[] }> {
    const all = await navigator.mediaDevices.enumerateDevices()
    return {
      inputs: all.filter((d) => d.kind === 'audioinput'),
      outputs: all.filter((d) => d.kind === 'audiooutput'),
    }
  }

  private meterNode(
    onSpeaking: (speaking: boolean) => void,
    onLevel?: (level: number) => void,
  ): AudioWorkletNode {
    const meter = new AudioWorkletNode(this.ctx, 'level-meter', { outputChannelCount: [1] })
    meter.port.onmessage = (e: MessageEvent<{ speaking?: boolean; level?: number }>) => {
      if (typeof e.data.speaking === 'boolean') onSpeaking(e.data.speaking)
      if (typeof e.data.level === 'number' && onLevel) onLevel(e.data.level)
    }
    // 没有连到 destination 的节点不会被拉取音频；worklet 的输出是静音。
    meter.connect(this.ctx.destination)
    return meter
  }
}

/** 取得麦克风轨：使用浏览器自带的回声消除、降噪与自动增益。 */
export async function getMic(deviceId?: string): Promise<MediaStreamTrack> {
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: {
      deviceId: deviceId ? { exact: deviceId } : undefined,
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
      channelCount: 1,
    },
  })
  return stream.getAudioTracks()[0]
}
