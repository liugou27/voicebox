import type { SessionDebug } from './session/types'

declare global {
  interface Window {
    __voicebox?: SessionDebug
  }
}

export {}
