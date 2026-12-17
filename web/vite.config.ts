/// <reference types="vitest/config" />
import tailwindcss from '@tailwindcss/vite'
import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vite'

const backend = process.env.VITE_BACKEND_ORIGIN ?? 'http://127.0.0.1:8080'
const backendWS = backend.replace(/^http/, 'ws')

export default defineConfig({
  plugins: [vue(), tailwindcss()],
  test: { environment: 'jsdom', include: ['src/**/*.test.ts'] },
  server: {
    proxy: {
      '/ws': { target: backendWS, ws: true },
      '/api': { target: backend },
      '/healthz': { target: backend },
    },
  },
  preview: {
    proxy: {
      '/ws': { target: backendWS, ws: true },
      '/api': { target: backend },
      '/healthz': { target: backend },
    },
  },
})
