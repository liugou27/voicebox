import type { Roster } from './roster'

export interface Participant {
  id: string
  nick: string
  muted: boolean
  deafened: boolean
}

export interface ChatMessage {
  id: string
  senderId: string
  senderNick: string
  text: string
  ts: number
  system?: boolean
}

export interface NetStats {
  rttMs: number | null
  lossPct: number | null
  kbpsIn: number
  kbpsOut: number
}

export type SessionState = 'idle' | 'connecting' | 'connected' | 'reconnecting' | 'disconnected' | 'left'

export type TrackEvent = { id: string; stream: MediaStream } | { id: string; stream: null }

export interface StateEvent {
  state: SessionState
  reason?: 'kicked' | 'rate-limited'
}

export interface ErrorEvent {
  code: string
  message: string
}

export interface RoomSession {
  join(room: string, nick: string): Promise<void>
  leave(): void
  setMuted(on: boolean): void
  setDeafened(on: boolean): void
  kick(id: string): void
  muteOther(id: string, on: boolean): void
  sendChat(text: string): void
  /** 仅收听成员中途开麦：接入麦克风轨、改为 sendrecv 并发起重协商。 */
  startMicrophone(track: MediaStreamTrack): Promise<void>
  /** 更换麦克风设备：只替换发送轨，不触发协商。 */
  replaceMicTrack(track: MediaStreamTrack): Promise<void>
  on(event: 'participants', cb: (roster: Roster) => void): () => void
  on(event: 'track', cb: (e: TrackEvent) => void): () => void
  on(event: 'state', cb: (e: StateEvent) => void): () => void
  on(event: 'chat', cb: (msg: ChatMessage) => void): () => void
  on(event: 'chat-history', cb: (msgs: ChatMessage[]) => void): () => void
  on(event: 'error', cb: (err: ErrorEvent) => void): () => void
}

/** 端到端测试读取音频统计、模拟闪断使用的钩子。 */
export interface SessionDebug {
  getStats(): Promise<RTCStatsReport> | undefined
  drop(code: number): void
}
