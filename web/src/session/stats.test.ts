import { describe, expect, it } from 'vitest'
import { extractStats } from './stats'

function fakeReport(entries: Record<string, unknown>[]): RTCStatsReport {
  return new Map(entries.map((e, i) => [String(i), e])) as unknown as RTCStatsReport
}

describe('extractStats', () => {
  it('computes RTT, packet loss, and bitrate deltas from RTCStatsReport', () => {
    const r1 = fakeReport([
      { type: 'candidate-pair', state: 'succeeded', currentRoundTripTime: 0.018 },
      { type: 'inbound-rtp', kind: 'audio', bytesReceived: 10_000, packetsReceived: 100, packetsLost: 0 },
      { type: 'outbound-rtp', kind: 'audio', bytesSent: 5_000 },
    ])
    const s1 = extractStats(r1, null, 1000)
    expect(s1.stats.rttMs).toBe(18)
    expect(s1.stats.lossPct).toBeNull()

    const r2 = fakeReport([
      { type: 'candidate-pair', state: 'succeeded', currentRoundTripTime: 0.022 },
      { type: 'inbound-rtp', kind: 'audio', bytesReceived: 20_000, packetsReceived: 198, packetsLost: 2 },
      { type: 'outbound-rtp', kind: 'audio', bytesSent: 15_000 },
    ])
    const s2 = extractStats(r2, s1.sample, 3000)
    expect(s2.stats).toEqual({ rttMs: 22, lossPct: 2, kbpsIn: 40, kbpsOut: 40 })
  })
})
