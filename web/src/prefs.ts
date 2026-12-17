export type VoiceMode = 'free' | 'vad' | 'ptt'

export interface UserPrefs {
  nick: string
  mode: VoiceMode
  sensitivity: number
  pttKey: string
  inputId: string
  outputId: string
  cueEnabled: boolean
  cueVolume: number
  volumes: Record<string, number>
}

const STORAGE_KEY = 'voicebox.prefs.v1'

const DEFAULTS: UserPrefs = {
  nick: '',
  mode: 'free',
  sensitivity: 0.02,
  pttKey: 'Space',
  inputId: '',
  outputId: '',
  cueEnabled: true,
  cueVolume: 1,
  volumes: {},
}

export function loadPrefs(): UserPrefs {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) {
      const legacyNick = localStorage.getItem('nick') ?? ''
      return { ...DEFAULTS, nick: legacyNick }
    }
    const parsed = JSON.parse(raw) as Partial<UserPrefs>
    return {
      nick: typeof parsed.nick === 'string' ? parsed.nick : '',
      mode: parsed.mode === 'free' || parsed.mode === 'vad' || parsed.mode === 'ptt' ? parsed.mode : 'free',
      sensitivity: typeof parsed.sensitivity === 'number' ? parsed.sensitivity : 0.02,
      pttKey: typeof parsed.pttKey === 'string' && parsed.pttKey ? parsed.pttKey : 'Space',
      inputId: typeof parsed.inputId === 'string' ? parsed.inputId : '',
      outputId: typeof parsed.outputId === 'string' ? parsed.outputId : '',
      cueEnabled: typeof parsed.cueEnabled === 'boolean' ? parsed.cueEnabled : true,
      cueVolume: typeof parsed.cueVolume === 'number' ? parsed.cueVolume : 1,
      volumes: parsed.volumes && typeof parsed.volumes === 'object' ? parsed.volumes : {},
    }
  } catch {
    return { ...DEFAULTS }
  }
}

export function savePrefs(patch: Partial<UserPrefs>): UserPrefs {
  const next = { ...loadPrefs(), ...patch }
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
    if (next.nick) localStorage.setItem('nick', next.nick)
  } catch {
    // 隐私模式可能禁用了写入，忽略即可。
  }
  return next
}

export function formatKeyCode(code: string): string {
  if (code === 'Space') return 'Space'
  if (code.startsWith('Key')) return code.slice(3)
  if (code.startsWith('Digit')) return code.slice(5)
  return code
}
