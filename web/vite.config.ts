import vue from '@vitejs/plugin-vue'
import { defineConfig, loadEnv } from 'vite'

export default defineConfig(({ mode }) => {
  const port = Number(loadEnv(mode, '.', 'DEVKNOWLEDGE_DEV_').DEVKNOWLEDGE_DEV_PORT ?? 8080)
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    throw new Error('DEVKNOWLEDGE_DEV_PORT must be a valid local port')
  }
  return {
    plugins: [vue()],
    server: {
      host: '127.0.0.1',
      proxy: {
        '/healthz': { target: `http://127.0.0.1:${port}`, changeOrigin: true },
      },
    },
  }
})
