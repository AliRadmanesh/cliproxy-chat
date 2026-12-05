import { defineConfig } from 'vite';
import preact from '@preact/preset-vite';
import { VitePWA } from 'vite-plugin-pwa';

// In dev, forward backend routes to the Go server.
const backend = 'http://127.0.0.1:8080';

export default defineConfig({
  plugins: [
    preact(),
    VitePWA({
      registerType: 'autoUpdate',
      // Precache only the static shell. Navigation fallback must never
      // swallow backend routes, and there is NO runtime caching at all.
      workbox: {
        navigateFallback: '/index.html',
        navigateFallbackDenylist: [/^\/auth/, /^\/api/, /^\/v1/],
        runtimeCaching: [],
      },
      manifest: {
        name: 'CLIProxy Chat',
        short_name: 'Chat',
        start_url: '/',
        display: 'standalone',
        background_color: '#111111',
        theme_color: '#111111',
        icons: [
          { src: 'icon-192.png', sizes: '192x192', type: 'image/png' },
          { src: 'icon-512.png', sizes: '512x512', type: 'image/png' },
          { src: 'icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
        ],
      },
    }),
  ],
  server: {
    // The Go server rejects cross-origin POSTs (CSRF defence). Through this dev proxy the browser's
    // Origin is :5173 but the request reaches :8080, so present the backend's own origin instead.
    proxy: Object.fromEntries(['/auth', '/api', '/v1'].map((p) => [p, { target: backend, changeOrigin: true, headers: { origin: backend } }])),
  },
});
