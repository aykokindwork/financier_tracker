import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: 5173,
    strictPort: true,
    // Браузер видит один адрес: /api уходит в backend. В контейнере то же делает nginx.
    proxy: { '/api': { target: 'http://127.0.0.1:8080', rewrite: (path) => path.replace(/^\/api/, '') } },
  },
  test: { environment: 'jsdom' },
})
