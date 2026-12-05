// Thin wrapper around the backend. All calls are same-origin; the session
// cookie travels automatically. Any 401 triggers the registered handler,
// which sends the user back to the login screen.

let onUnauthorized = () => {};
export const setUnauthorizedHandler = (fn) => { onUnauthorized = fn; };

async function request(path, { method = 'GET', body, signal } = {}) {
  const res = await fetch(path, {
    method,
    signal,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  if (res.status === 401 && path !== '/auth/login') onUnauthorized();
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try { msg = (await res.json()).error || msg; } catch {}
    throw new Error(msg);
  }
  return res.status === 204 ? null : res.json();
}

export const login = (creds) => request('/auth/login', { method: 'POST', body: creds });
export const logout = () => request('/auth/logout', { method: 'POST' });
export const me = () => request('/auth/me');
export const listModels = async () => (await request('/api/models')).models.map((m) => m.id);

// Cross-device chat sync (only present when the server has CHAT_SYNC on).
export const syncPull = (since) => request(`/api/sync?since=${since}`);
export const syncPut = (id, updated, data) => request(`/api/sync/${encodeURIComponent(id)}`, { method: 'PUT', body: { updated, data } });
export const syncDelete = (id, updated) => request(`/api/sync/${encodeURIComponent(id)}?updated=${updated}`, { method: 'DELETE' });

export const adminUsers = () => request('/api/admin/users');
export const createUser = (body) => request('/api/admin/users', { method: 'POST', body });
export const patchUser = (id, body) => request(`/api/admin/users/${id}`, { method: 'PATCH', body });
export const deleteUser = (id) => request(`/api/admin/users/${id}`, { method: 'DELETE' });

/**
 * POST /api/chat and yield each SSE event as a parsed object.
 * We use fetch + ReadableStream (not EventSource) because EventSource
 * cannot POST. Abort via the signal to implement the Stop button.
 */
export async function* streamChat(payload, signal) {
  const res = await fetch('/api/chat', {
    method: 'POST',
    signal,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (res.status === 401) onUnauthorized();
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try { msg = (await res.json()).error || msg; } catch {}
    throw new Error(msg);
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buf = '';
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buf += decoder.decode(value, { stream: true });
    // SSE messages are separated by a blank line.
    let i;
    while ((i = buf.indexOf('\n\n')) >= 0) {
      const chunk = buf.slice(0, i);
      buf = buf.slice(i + 2);
      const data = chunk.split('\n').filter((l) => l.startsWith('data:')).map((l) => l.slice(5).trimStart()).join('\n');
      if (data) { try { yield JSON.parse(data); } catch { /* ignore malformed */ } }
    }
  }
}
