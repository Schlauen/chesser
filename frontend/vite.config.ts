import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// In development the Go backend runs on :8080; API calls are proxied so that
// cookies stay same-origin.
export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: { '/api': process.env.API_URL ?? 'http://localhost:8080' },
  },
})
