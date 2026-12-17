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
  webServer: [
    {
      command: 'go run ../cmd/voicebox',
      url: 'http://127.0.0.1:18099/healthz',
      reuseExistingServer: false,
      timeout: 120_000,
      env: {
        VOICEBOX_TLS: 'off',
        VOICEBOX_LISTEN: '127.0.0.1:18099',
        VOICEBOX_UDP_PORT: '18443',
      },
    },
    {
      command: 'npm run build && npx vite preview --host 127.0.0.1 --port 8099 --strictPort',
      url: 'http://127.0.0.1:8099',
      reuseExistingServer: false,
      timeout: 120_000,
      env: {
        VITE_BACKEND_ORIGIN: 'http://127.0.0.1:18099',
      },
    },
  ],
})
