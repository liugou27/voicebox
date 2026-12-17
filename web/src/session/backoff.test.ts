import { describe, expect, it } from 'vitest'
import { backoffSeconds, shouldReconnect } from './backoff'

describe('backoff', () => {
  it('stays within ±25% of the base delay', () => {
    for (let attempt = 0; attempt < 7; attempt++) {
      const base = [1, 2, 4, 8, 10][Math.min(attempt, 4)]
      expect(backoffSeconds(attempt, () => 0)).toBeCloseTo(base * 0.75)
      expect(backoffSeconds(attempt, () => 1)).toBeCloseTo(base * 1.25)
    }
  })

  it('reconnects only on server, media and network closes', () => {
    for (const code of [1001, 1006, 4000, 4008]) expect(shouldReconnect(code)).toBe(true)
    for (const code of [1000, 1008, 4003, 4009]) expect(shouldReconnect(code)).toBe(false)
  })
})
