import react from '@vitejs/plugin-react'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig, loadEnv } from 'vite'

const frontendDirectory = dirname(fileURLToPath(import.meta.url))

export default defineConfig(({ mode }) => {
  const backendEnv = loadEnv(mode, resolve(frontendDirectory, '../backend'), 'SERVER_PORT')
  const backendPort = backendEnv.SERVER_PORT || '8080'

  return {
    plugins: [react()],
    server: {
      proxy: {
        '/api': {
          target: `http://localhost:${backendPort}`,
          changeOrigin: true,
          ws: true,
          rewrite: (path) => path.replace(/^\/api/, ''),
        },
        '/images': {
          target: `http://localhost:${backendPort}`,
          changeOrigin: true,
        },
        '/documents': {
          target: `http://localhost:${backendPort}`,
          changeOrigin: true,
        },
      },
    },
  }
})
