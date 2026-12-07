/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// Em desenvolvimento, /api vai para o backend Go. O navegador vê uma única origem,
// então o cookie de sessão (SameSite=Strict) funciona sem CORS.
// O backend precisa de DELIVERY_ALLOWED_ORIGINS=http://localhost:5173.
export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': { target: 'http://127.0.0.1:8080' },
      '/healthz': { target: 'http://127.0.0.1:8080' },
    },
  },
  test: {
    environment: 'node',
  },
})
