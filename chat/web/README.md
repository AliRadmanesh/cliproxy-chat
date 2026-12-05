# chat/web — Preact + Vite SPA

```
index.html            entry (viewport-fit=cover, PWA meta)
vite.config.js        Preact + PWA plugin; dev proxy /auth,/api,/v1 -> 127.0.0.1:8080
public/               icon.svg, icon-192.png, icon-512.png
src/main.jsx          mounts <App/>
src/App.jsx           top-level state: auth, models, conversations, send() + SSE event handling
src/api.js            fetch wrapper (401 -> login), streamChat() SSE async generator
src/store.js          IndexedDB conversations (idb-keyval), localStorage settings/personas
src/markdown.js       marked + DOMPurify sanitize; lazy highlight.js languages
src/image.js          client-side image downscale (<=1568px) -> base64
src/components/       Login, Sidebar, Message, Markdown, SearchSteps, Composer, Personas, Admin
src/style.css         plain CSS, logical properties, light/dark
```

Dev: run the Go server on :8080, then `npm install && npm run dev`.
Build: `npm run build` -> `dist/` (embedded by the Go server). The service worker
precaches the shell only; `/auth`, `/api`, `/v1` are never cached.

## Dev notes
`npm run dev` proxies `/auth`, `/api`, `/v1` to the Go server on :8080. The proxy rewrites `Origin`/`Host` to match the backend because the server rejects cross-origin POSTs (CSRF check); production serves UI and API from one origin so this never applies.
