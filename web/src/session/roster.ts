import type { Participant } from './types'

/** Roster 是房间名册在客户端的只读快照。 */
export interface Roster {
  self: string
  host: string
  maxParticipants?: number
  members: Map<string, Participant>
}

export type RosterEvent =
  | { type: 'joined'; self: Participant; host: string; participants: Participant[]; maxParticipants?: number }
  | { type: 'participant-joined'; participant: Participant }
  | { type: 'participant-left'; id: string }
  | { type: 'participant-update'; id: string; muted: boolean; deafened: boolean }
  | { type: 'host-changed'; host: string }

export function reduce(roster: Roster, event: RosterEvent): Roster {
  const members = new Map(roster.members)
  switch (event.type) {
    case 'joined':
      members.clear()
      members.set(event.self.id, event.self)
      for (const p of event.participants) members.set(p.id, p)
      return {
        self: event.self.id,
        host: event.host,
        maxParticipants: event.maxParticipants ?? roster.maxParticipants ?? 8,
        members,
      }
    case 'participant-joined':
      members.set(event.participant.id, event.participant)
      return { ...roster, members }
    case 'participant-left':
      members.delete(event.id)
      return { ...roster, members }
    case 'participant-update': {
      const p = members.get(event.id)
      if (p) members.set(event.id, { ...p, muted: event.muted, deafened: event.deafened })
      return { ...roster, members }
    }
    case 'host-changed':
      return { ...roster, host: event.host }
  }
}
