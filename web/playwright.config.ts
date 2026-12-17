import { defineConfig } from '@playwright/test'

export default defineConfig({
  testDir: './e2e',
  timeout: 60_000,
  workers: 1,
  reporter: 'list',
  use: {
    baseURL: 'http://127.0.0.1:8099',
    permissions: ['microphone'],
    launchOptions: {
      args: [
        '--use-fake-device-for-media-stream',
        '--use-fake-ui-for-media-stream',
        '--autoplay-policy=no-user-gesture-required',
      ],
    },
  },
  webServer: {
    command: 'npm run build && go run ../cmd/voicebox',
    url: 'http://127.0.0.1:8099/healthz',
    reuseExistingServer: true,
    timeout: 180_000,
    env: {
      VOICEBOX_TLS: 'off',
      VOICEBOX_LISTEN: '127.0.0.1:8099',
      VOICEBOX_UDP_PORT: '18443',
    },
  },
})
