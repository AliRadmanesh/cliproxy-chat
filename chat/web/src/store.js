// Local persistence. Conversations live in IndexedDB (via idb-keyval) under
// "conv:<id>"; small settings and personas live in localStorage.
import { get, set, del, entries } from 'idb-keyval';

import * as api from './api.js';

export const newId = () => crypto.randomUUID();

export async function listConversations() {
  const all = (await entries()).filter(([k]) => String(k).startsWith('conv:')).map(([, v]) => v);
  return all.sort((a, b) => b.updated - a.updated);
}
export const loadConversation = (id) => get('conv:' + id);
export async function saveConversation(c) {
  const saved = { ...c, updated: Date.now() };
  await set('conv:' + c.id, saved);
  markDirty(c.id, 'put', saved.updated);
}
export async function deleteConversation(id) {
  await del('conv:' + id);
  markDirty(id, 'del', Date.now());
}

// ---- optional server sync (last write wins per conversation).
// IndexedDB stays the source the UI reads. Local changes are queued in `sync:dirty`
// and pushed in the background; `sync()` pulls everything changed since the cursor.
// A browser that switches accounts drops its local copy first, so one account's chats
// are never uploaded into another's.
let syncOn = false;
let running = null;
let timer = 0;

function markDirty(id, op, t) {
  if (!syncOn) return;
  const d = ls.get('sync:dirty', {});
  d[id] = { op, t };
  ls.set('sync:dirty', d);
  clearTimeout(timer);
  timer = setTimeout(() => sync().catch(() => {}), 1500);
}

export async function enableSync(who) {
  const prev = ls.get('sync:who', null);
  if (prev && prev !== who) {
    for (const [k] of await entries()) if (String(k).startsWith('conv:')) await del(k);
    ls.set('sync:cursor', 0);
    ls.set('sync:dirty', {});
  }
  ls.set('sync:who', who);
  syncOn = true;
}
export const disableSync = () => { syncOn = false; clearTimeout(timer); };

/** Pull then push. Resolves to true if local conversations changed. Never throws on network errors. */
export function sync() {
  if (!syncOn) return Promise.resolve(false);
  running = (running || Promise.resolve()).then(doSync, doSync);
  return running;
}

async function doSync() {
  let changed = false;
  try {
    let cursor = ls.get('sync:cursor', 0);
    const first = cursor === 0;
    const snap = ls.get('sync:dirty', {});   // queue as it was when we started
    const cleared = new Map();                // id -> t of entries the pull made redundant
    const onServer = new Map();
    for (let more = true; more;) {
      const r = await api.syncPull(cursor);
      for (const it of r.items) {
        onServer.set(it.id, it.updated);
        const local = await get('conv:' + it.id);
        const pending = snap[it.id];
        if (pending && pending.t > it.updated) continue; // our unsent change is newer
        if (it.deleted) {
          if (local && local.updated <= it.updated) { await del('conv:' + it.id); changed = true; }
        } else if (!local || local.updated < it.updated) {
          await set('conv:' + it.id, it.data); changed = true;
        }
        if (pending) cleared.set(it.id, pending.t);
      }
      cursor = r.cursor; more = r.more;
      ls.set('sync:cursor', cursor);
    }
    // Re-read: the user may have saved or deleted while we were on the network.
    const dirty = ls.get('sync:dirty', {});
    for (const [id, t] of cleared) if (dirty[id]?.t === t) delete dirty[id];
    if (first) { // first contact: offer everything the server doesn't already have
      for (const [k, v] of await entries()) {
        if (!String(k).startsWith('conv:')) continue;
        if (v.updated > (onServer.get(v.id) ?? -1) && !dirty[v.id]) dirty[v.id] = { op: 'put', t: v.updated };
      }
    }
    ls.set('sync:dirty', dirty);
    for (const id of Object.keys(dirty)) {
      const { op, t } = dirty[id];
      if (op === 'del') await api.syncDelete(id, t);
      else {
        const local = await get('conv:' + id);
        if (local) await api.syncPut(id, local.updated, local);
      }
      const now = ls.get('sync:dirty', {});
      if (now[id]?.t === t) { delete now[id]; ls.set('sync:dirty', now); } // not re-edited meanwhile
    }
  } catch { /* offline or server error: stays queued, retried on the next trigger */ }
  return changed;
}

// ---- settings / personas (localStorage, wrapped: it can throw in private mode)
const ls = {
  get(k, d) { try { return JSON.parse(localStorage.getItem(k)) ?? d; } catch { return d; } },
  set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch {} },
};
export const getSetting = (k, d) => ls.get('s:' + k, d);
export const setSetting = (k, v) => ls.set('s:' + k, v);

export const BUILTIN_PERSONAS = [
  { id: 'default', name: 'Default', prompt: '', builtin: true },
  { id: 'concise', name: 'Concise', prompt: 'Answer as briefly as possible. No preamble.', builtin: true },
  { id: 'coder', name: 'Coder', prompt: 'You are a senior software engineer. Give correct, idiomatic code with short explanations.', builtin: true },
  { id: 'translator', name: 'Translator', prompt: 'Translate the user\'s text between English and Persian (detect the direction). Output only the translation.', builtin: true },
];
export const loadPersonas = () => [...BUILTIN_PERSONAS, ...ls.get('personas', [])];
export const saveCustomPersonas = (list) => ls.set('personas', list.filter((p) => !p.builtin));
