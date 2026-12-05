import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { fileURLToPath } from 'node:url'

const local = (path: string) => fileURLToPath(new URL(path, import.meta.url))
const proxy = (target: string) => ({
  target,
  rewrite: (path: string) => path.replace(/^\/api/, ''),
})

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    strictPort: true,
    fs: { allow: [local('.'), local('../api')] },
    proxy: {
      '^/api/(guest/messages|internal/events)(?:[/?]|$)': proxy(
        process.env.AGENT_URL ?? 'http://127.0.0.1:8082',
      ),
      '/api': proxy(process.env.BOOKING_URL ?? 'http://127.0.0.1:8081'),
    },
  },
  build: {
    rollupOptions: { input: { app: local('index.html'), swagger: local('swagger/index.html') } },
  },
})
