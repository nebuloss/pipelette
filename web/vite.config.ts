import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// `npm run dev` proxies the API to a pipelette whose admin listens on
// 127.0.0.1:8080, so the session cookie stays on one origin.
export default defineConfig({
  base: '/',
  plugins: [react(), tailwindcss()],
  server: {
    proxy: { '/api': 'http://127.0.0.1:8080' },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'es2022',
    // One script and one stylesheet: the page loads with no waterfall, and
    // the CSP (default-src 'self') allows nothing inline.
    cssCodeSplit: false,
    modulePreload: { polyfill: false },
  },
})
