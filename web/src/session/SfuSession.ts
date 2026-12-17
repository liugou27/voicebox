import { sessionId } from '../room'
import { MAX_ATTEMPTS, backoffSeconds, shouldReconnect } from './backoff'
import { reduce, type Roster, type RosterEvent } from './roster'
import { waitIceGathering } from './signaling'
import type { ChatMessage, ErrorEvent, RoomSession, SessionState, StateEvent, TrackEvent } from './types'

export interface SfuOptions {
  /** 信令地址，例如 wss://voice.example.com/ws */
  url: string
  /** 入房前已取得的麦克风轨；仅收听时为 null */
  micTrack: MediaStreamTrack | null
  iceServers?: RTCIceServer[]
}

type InMsg =
  | RosterEvent
  | ({ type: 'chat' } & ChatMessage)
  | { type: 'chat-history'; messages: ChatMessage[] }
  | { type: 'offer'; sdp: string }
  | { type: 'answer'; sdp: string }
  | { type: 'kicked'; reason: string }
  | { type: 'error'; code: string; message: string }
  | { type: 'pong' }

// 参数用 never：实现签名才能同时接纳各事件的回调类型。
type Listener = (payload: never) => void

const ROSTER_EVENTS = new Set(['joined', 'participant-joined', 'participant-left', 'participant-update', 'host-changed'])

function isRosterEvent(msg: InMsg): msg is RosterEvent {
  return ROSTER_EVENTS.has(msg.type)
}

export class SfuSession implements RoomSession {
  private listeners = new Map<string, Set<Listener>>()
  private ws: WebSocket | null = null
  private pc: RTCPeerConnection | null = null
  private micTrack: MediaStreamTrack | null
  private micTransceiver: RTCRtpTransceiver | null = null
  private micWanted = false
  private localOfferPending = false
  private queue: Promise<unknown> = Promise.resolve()
  private attempt = 0
  private leaving = false
  private currentState: SessionState = 'idle'
  private room = ''
  private nick = ''
  private roster: Roster = { self: '', host: '', maxParticipants: 8, members: new Map() }
  private remote = new Map<string, MediaStream>()
  private readonly iceServers: RTCIceServer[]

  constructor(private readonly opts: SfuOptions) {
    this.micTrack = opts.micTrack
    this.iceServers = opts.iceServers ?? []
  }

  get state(): SessionState {
    return this.currentState
  }

  async join(room: string, nick: string): Promise<void> {
    this.room = room
    this.nick = nick
    this.leaving = false
    this.setState('connecting')
    this.connect()
  }

  leave(): void {
    this.leaving = true
    this.teardown()
    this.setState('left')
  }

  setMuted(on: boolean): void {
    this.send({ type: 'mute', on })
  }

  setDeafened(on: boolean): void {
    this.send({ type: 'deafen', on })
  }

  kick(id: string): void {
    this.send({ type: 'kick', id })
  }

  muteOther(id: string, on: boolean): void {
    this.send({ type: 'mute', id, on })
  }

  sendChat(text: string): void {
    this.send({ type: 'chat', text })
  }

  async startMicrophone(track: MediaStreamTrack): Promise<void> {
    return this.enqueue(async () => {
      await this.attachMic(track)
      this.micWanted = true
      await this.sendOffer()
    })
  }

  async replaceMicTrack(track: MediaStreamTrack): Promise<void> {
    return this.enqueue(async () => {
      if (!this.micWanted) throw new Error('microphone is not active')
      await this.attachMic(track)
    })
  }

  /** drop 供测试模拟闪断：以指定关闭码断开信令。 */
  drop(code: number): void {
    this.ws?.close(code)
  }

  getStats(): Promise<RTCStatsReport> | undefined {
    return this.pc?.getStats()
  }

  on(event: 'participants', cb: (roster: Roster) => void): () => void
  on(event: 'track', cb: (e: TrackEvent) => void): () => void
  on(event: 'state', cb: (e: StateEvent) => void): () => void
  on(event: 'chat', cb: (msg: ChatMessage) => void): () => void
  on(event: 'chat-history', cb: (msgs: ChatMessage[]) => void): () => void
  on(event: 'error', cb: (err: ErrorEvent) => void): () => void
  on(event: string, cb: Listener): () => void {
    let set = this.listeners.get(event)
    if (!set) {
      set = new Set<Listener>()
      this.listeners.set(event, set)
    }
    set.add(cb)
    return () => set!.delete(cb)
  }

  private connect(): void {
    const ws = new WebSocket(this.opts.url)
    this.ws = ws
    ws.onopen = () => this.send({ type: 'join', room: this.room, nick: this.nick, session: sessionId() })
    ws.onmessage = (e) => this.onMessage(String(e.data))
    ws.onclose = (e) => this.onClose(e.code)
  }

  private send(msg: object): void {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(msg))
  }

  private emit(event: string, payload: unknown): void {
    for (const cb of this.listeners.get(event) ?? []) (cb as (payload: unknown) => void)(payload)
  }

  private setState(state: SessionState, reason?: StateEvent['reason']): void {
    this.currentState = state
    this.emit('state', { state, reason })
  }

  private enqueue<T>(fn: () => Promise<T>): Promise<T> {
    const next = this.queue.then(fn)
    this.queue = next.catch((err) => console.error('signaling', err))
    return next
  }

  /** 信令消息按到达顺序串行处理，保证 setRemoteDescription 不并发。 */
  private onMessage(raw: string): void {
    let msg: InMsg
    try {
      msg = JSON.parse(raw)
    } catch {
      return
    }
    void this.enqueue(() => this.dispatch(msg))
  }

  private async dispatch(msg: InMsg): Promise<void> {
    if (isRosterEvent(msg)) {
      this.roster = reduce(this.roster, msg)
      this.emit('participants', this.roster)
      if (msg.type === 'joined') await this.onJoined()
      if (msg.type === 'participant-left') this.removeRemote(msg.id)
      return
    }
    switch (msg.type) {
      case 'chat':
        this.emit('chat', {
          id: msg.id,
          senderId: msg.senderId,
          senderNick: msg.senderNick,
          text: msg.text,
          ts: msg.ts,
        })
        return
      case 'chat-history':
        this.emit('chat-history', msg.messages)
        return
      case 'offer':
        await this.onRemoteOffer(msg.sdp)
        return
      case 'answer':
        await this.onAnswer(msg.sdp)
        return
      case 'error':
        this.emit('error', { code: msg.code, message: msg.message })
        return
      case 'kicked':
        this.leaving = true
        this.teardown()
        this.setState('left', 'kicked')
        return
    }
  }

  private async onJoined(): Promise<void> {
    this.attempt = 0
    this.setState('connected')
    this.createPC()
    if (this.micTrack) {
      this.micWanted = true
      this.micTransceiver = this.pc!.addTransceiver(this.micTrack, { direction: 'sendrecv' })
    } else {
      this.micTransceiver = this.pc!.addTransceiver('audio', { direction: 'recvonly' })
    }
    await this.sendOffer()
  }

  /** 客户端是 polite peer：本地 offer 在途时先回滚，应答完服务器的 offer 后再重发。 */
  private async onRemoteOffer(sdp: string): Promise<void> {
    const glare = this.localOfferPending
    if (glare) {
      await this.pc!.setLocalDescription({ type: 'rollback' })
      this.localOfferPending = false
    }
    await this.pc!.setRemoteDescription({ type: 'offer', sdp })
    await this.pc!.setLocalDescription(await this.pc!.createAnswer())
    await waitIceGathering(this.pc!)
    this.send({ type: 'answer', sdp: this.pc!.localDescription!.sdp })
    if (glare) await this.sendOffer()
  }

  private async onAnswer(sdp: string): Promise<void> {
    if (!this.localOfferPending) return
    await this.pc!.setRemoteDescription({ type: 'answer', sdp })
    this.localOfferPending = false
  }

  private async sendOffer(): Promise<void> {
    // 回滚会把 transceiver 的方向恢复原值，重发前重新声明要发送麦克风。
    if (this.micWanted && this.micTransceiver) this.micTransceiver.direction = 'sendrecv'
    await this.pc!.setLocalDescription(await this.pc!.createOffer())
    await waitIceGathering(this.pc!)
    this.localOfferPending = true
    this.send({ type: 'offer', sdp: this.pc!.localDescription!.sdp })
  }

  private async attachMic(track: MediaStreamTrack): Promise<void> {
    if (!this.micTransceiver) throw new Error('not joined')
    await this.micTransceiver.sender.replaceTrack(track)
    this.micTrack = track
  }

  private createPC(): void {
    const pc = new RTCPeerConnection({ iceServers: this.iceServers })
    pc.ontrack = (e) => {
      // 服务端把发布者成员 id 作为 stream id。
      const stream = e.streams[0] ?? new MediaStream([e.track])
      this.remote.set(stream.id, stream)
      this.emit('track', { id: stream.id, stream })
      e.track.addEventListener('ended', () => this.removeRemote(stream.id))
    }
    pc.onconnectionstatechange = () => {
      if (pc.connectionState === 'failed') this.drop(4000)
    }
    this.pc = pc
  }

  private removeRemote(id: string): void {
    const stream = this.remote.get(id)
    if (!stream) return
    this.remote.delete(id)
    this.emit('track', { id, stream: null })
  }

  private onClose(code: number): void {
    this.teardown()
    if (this.leaving) return
    if (code === 4003) {
      this.setState('left', 'kicked')
      return
    }
    if (!shouldReconnect(code) || this.attempt >= MAX_ATTEMPTS) {
      this.setState('disconnected', code === 1008 ? 'rate-limited' : undefined)
      return
    }
    this.setState('reconnecting')
    const delay = backoffSeconds(this.attempt) * 1000
    this.attempt++
    window.setTimeout(() => {
      if (!this.leaving) this.connect()
    }, delay)
  }

  private teardown(): void {
    this.queue = Promise.resolve()
    this.localOfferPending = false
    this.micTransceiver = null
    if (this.pc) {
      this.pc.ontrack = null
      this.pc.onconnectionstatechange = null
      this.pc.close()
      this.pc = null
    }
    for (const id of [...this.remote.keys()]) this.removeRemote(id)
    this.roster = { self: '', host: '', maxParticipants: 8, members: new Map() }
    if (this.ws) {
      const ws = this.ws
      this.ws = null
      ws.onclose = null
      ws.close()
    }
  }
}
