import { describe, expect, it } from 'vitest'
import { NICK_MAX, ROOM_RE, createRoomCode, normalizeNick, normalizeRoom, sessionId } from './room'

describe('room', () => {
  it('generates codes accepted by the server rule', () => {
    for (let i = 0; i < 200; i++) expect(createRoomCode()).toMatch(ROOM_RE)
  })

  it('normalizes room codes, extracts from invite urls, and rejects characters outside the alphabet', () => {
    expect(normalizeRoom(' abcd efgh23 ')).toBe('ABCDEFGH23')
    expect(normalizeRoom('mtk4x-rw2pq')).toBe('MTK4XRW2PQ')
    expect(normalizeRoom('https://voice.example.com/r/mtk4xrw2pq?from=wx')).toBe('MTK4XRW2PQ')
    expect(normalizeRoom('房间码 MTK4X RW2PQ 快来')).toBe('MTK4XRW2PQ')
    expect(ROOM_RE.test(normalizeRoom('ABCDEFGHIJ'))).toBe(false)
    expect(ROOM_RE.test(normalizeRoom('ABCDEFGH28'))).toBe(false)
  })

  it('strips control characters and keeps the nickname within the limit', () => {
    expect(normalizeNick(' \u0000张三\u0007 ')).toBe('张三')
    expect(normalizeNick('字'.repeat(NICK_MAX)).length).toBe(NICK_MAX)
    expect(normalizeNick('字'.repeat(NICK_MAX + 1)).length).toBe(NICK_MAX + 1)
  })

  it('keeps one session id per tab', () => {
    sessionStorage.clear()
    expect(sessionId()).toBe(sessionId())
  })
})
