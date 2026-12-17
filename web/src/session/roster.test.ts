import { describe, expect, it } from 'vitest'
import { reduce, type Roster } from './roster'

const p = (id: string) => ({ id, nick: id, muted: false, deafened: false })
const empty: Roster = { self: '', host: '', members: new Map() }

describe('roster', () => {
  it('builds the roster from joined and applies later events without mutating earlier snapshots', () => {
    const joined = reduce(empty, { type: 'joined', self: p('a'), host: 'a', participants: [p('b')] })
    expect([...joined.members.keys()]).toEqual(['a', 'b'])
    expect(joined.host).toBe('a')

    const left = reduce(joined, { type: 'participant-left', id: 'a' })
    expect(left.members.has('a')).toBe(false)
    expect(joined.members.has('a')).toBe(true)

    const updated = reduce(joined, { type: 'participant-update', id: 'b', muted: true, deafened: true })
    expect(updated.members.get('b')).toMatchObject({ muted: true, deafened: true })
    expect(reduce(updated, { type: 'host-changed', host: 'b' }).host).toBe('b')
  })
})
