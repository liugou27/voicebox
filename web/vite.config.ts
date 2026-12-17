/// <reference types="vitest/config" />
import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [vue()],
  // 单元测试只跑 src 下的用例；e2e 目录由 Playwright 执行。
  test: { environment: 'jsdom', include: ['src/**/*.test.ts'] },
  // 本地开发时把信令转发给 Go 服务（VOICEBOX_TLS=off VOICEBOX_LISTEN=:8080 go run ./cmd/voicebox）。
  server: { proxy: { '/ws': { target: 'ws://127.0.0.1:8080', ws: true } } },
})
