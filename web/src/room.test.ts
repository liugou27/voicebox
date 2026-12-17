import { describe, expect, it } from 'vitest'
import { NICK_MAX, ROOM_RE, createRoomCode, normalizeNick, normalizeRoom, sessionId } from './room'

describe('room', () => {
  it('generates codes accepted by the server rule', () => {
    for (let i = 0; i < 200; i++) expect(createRoomCode()).toMatch(ROOM_RE)
  })

  it('normalizes room codes and rejects characters outside the alphabet', () => {
    expect(normalizeRoom(' abcd efgh23 ')).toBe('ABCDEFGH23')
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
