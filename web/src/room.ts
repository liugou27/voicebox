// 房间码字母表与服务端规则 ^[A-HJ-KM-NP-Z2-7]{10}$ 一致：大写字母去掉 I、L、O、U，数字 2–7。
const ALPHABET = 'ABCDEFGHJKMNPQRSTUVWXYZ234567'

export const ROOM_RE = /^[A-HJ-KM-NP-Z2-7]{10}$/
export const NICK_MAX = 24

export interface JoinRequest {
  room: string
  nick: string
  listenOnly: boolean
}

export function createRoomCode(): string {
  const words = new Uint32Array(10)
  crypto.getRandomValues(words)
  return Array.from(words, (w) => ALPHABET[w % ALPHABET.length]).join('')
}

export function normalizeRoom(input: string): string {
  return input.trim().toUpperCase().replace(/\s+/g, '')
}

export function normalizeNick(input: string): string {
  return input.replace(/\p{Cc}/gu, '').trim()
}

/** session 标识同一浏览器标签页，重连与刷新后沿用，用于保留顺位与房主身份。 */
export function sessionId(): string {
  let id = sessionStorage.getItem('session')
  if (!id) {
    id = crypto.randomUUID()
    sessionStorage.setItem('session', id)
  }
  return id
}
