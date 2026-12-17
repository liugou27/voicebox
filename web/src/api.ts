export interface RoomSummary {
  room: string
  exists: boolean
  participantCount: number
  maxRoomSize: number
  full: boolean
}

export function apiBase(): string {
  return (import.meta.env.VITE_API_BASE ?? '').replace(/\/+$/, '')
}

export function wsEndpoint(): string {
  const custom = import.meta.env.VITE_WS_URL?.trim()
  if (custom) return custom
  const base = apiBase()
  if (base.startsWith('http://') || base.startsWith('https://')) {
    return `${base.replace(/^http/, 'ws')}/ws`
  }
  return `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws`
}

export async function fetchRoomSummary(code: string, signal?: AbortSignal): Promise<RoomSummary> {
  const res = await fetch(`${apiBase()}/api/rooms/${encodeURIComponent(code)}`, { signal })
  if (!res.ok) {
    throw new Error(`HTTP ${res.status}`)
  }
  return (await res.json()) as RoomSummary
}
