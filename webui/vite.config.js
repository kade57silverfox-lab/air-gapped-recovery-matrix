import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// Loopback-only dev server: this dashboard is a fallback UI for the
// recovery laptop itself, never intended to be exposed on the LAN
// being recovered.
export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: 5173,
  },
})
