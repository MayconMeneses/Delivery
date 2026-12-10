/// <reference types="vitest/config" />
import { defineConfig, loadEnv } from 'vite'
import vue from '@vitejs/plugin-vue'

// Em desenvolvimento, /api vai para o backend Go. O navegador vê uma única origem,
// então o cookie de sessão (SameSite=Strict) funciona sem CORS.
// O backend precisa de DELIVERY_ALLOWED_ORIGINS=http://localhost:5173.
// Porta 8080 ocupada? Ponha DELIVERY_API_URL=http://127.0.0.1:<porta> em .env.development.local.
export default defineConfig(({ mode }) => {
  const target = loadEnv(mode, '.', 'DELIVERY_').DELIVERY_API_URL || 'http://127.0.0.1:8080'
  return {
    plugins: [vue()],
    server: {
      port: 5173,
      strictPort: true,
      proxy: {
        '/api': { target },
        '/healthz': { target },
      },
    },
    test: {
      environment: 'node',
    },
  }
})
