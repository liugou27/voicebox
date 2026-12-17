import type { NetStats } from './types'

export interface StatsSample {
  atMs: number
  bytesIn: number
  bytesOut: number
  recvPkts: number
  lostPkts: number
}

export function extractStats(
  report: RTCStatsReport,
  prev: StatsSample | null,
  nowMs: number = Date.now(),
): { stats: NetStats; sample: StatsSample } {
  let rttMs: number | null = null
  let bytesIn = 0
  let bytesOut = 0
  let recvPkts = 0
  let lostPkts = 0

  report.forEach((entry) => {
    const rec = entry as Record<string, unknown>
    if (rec.type === 'candidate-pair' && (rec.state === 'succeeded' || rec.nominated === true)) {
      if (typeof rec.currentRoundTripTime === 'number') {
        rttMs = Math.round(rec.currentRoundTripTime * 1000)
      }
    } else if (rec.type === 'inbound-rtp' && rec.kind === 'audio') {
      if (typeof rec.bytesReceived === 'number') bytesIn += rec.bytesReceived
      if (typeof rec.packetsReceived === 'number') recvPkts += rec.packetsReceived
      if (typeof rec.packetsLost === 'number') lostPkts += Math.max(0, rec.packetsLost)
    } else if (rec.type === 'outbound-rtp' && rec.kind === 'audio') {
      if (typeof rec.bytesSent === 'number') bytesOut += rec.bytesSent
    }
  })

  const sample: StatsSample = { atMs: nowMs, bytesIn, bytesOut, recvPkts, lostPkts }
  if (!prev || nowMs <= prev.atMs) {
    return { stats: { rttMs, lossPct: null, kbpsIn: 0, kbpsOut: 0 }, sample }
  }

  const dtSec = (nowMs - prev.atMs) / 1000
  const dIn = Math.max(0, bytesIn - prev.bytesIn)
  const dOut = Math.max(0, bytesOut - prev.bytesOut)
  const dRecv = Math.max(0, recvPkts - prev.recvPkts)
  const dLost = Math.max(0, lostPkts - prev.lostPkts)
  const totalPkts = dRecv + dLost

  return {
    sample,
    stats: {
      rttMs,
      lossPct: totalPkts > 0 ? Math.round((dLost / totalPkts) * 1000) / 10 : 0,
      kbpsIn: Math.round((dIn * 8) / dtSec / 1000),
      kbpsOut: Math.round((dOut * 8) / dtSec / 1000),
    },
  }
}
