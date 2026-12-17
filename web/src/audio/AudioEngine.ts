import workletUrl from './levelWorklet.js?url'

export type Cue = 'join' | 'leave' | 'mute' | 'deafen'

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

  /** 播放状态提示音，让切到全屏游戏的玩家感知成员与开关变化。 */
  cue(kind: Cue): void {
    if (!this.cueEnabled || this.ctx.state === 'closed') return
    const notes: Record<Cue, [number, number][]> = {
      join: [[660, 0]],
      leave: [[440, 0]],
      mute: [[330, 0]],
      deafen: [
        [330, 0],
        [220, 0.09],
      ],
    }
    const t0 = this.ctx.currentTime
    for (const [freq, offset] of notes[kind]) {
      const osc = this.ctx.createOscillator()
      const gain = this.ctx.createGain()
      osc.frequency.value = freq
      gain.gain.setValueAtTime(0.0001, t0 + offset)
      gain.gain.exponentialRampToValueAtTime(0.14, t0 + offset + 0.01)
      gain.gain.exponentialRampToValueAtTime(0.0001, t0 + offset + 0.12)
      osc.connect(gain).connect(this.ctx.destination)
      osc.start(t0 + offset)
      osc.stop(t0 + offset + 0.13)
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
