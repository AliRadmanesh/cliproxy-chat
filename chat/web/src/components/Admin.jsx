import { useRef, useState, useEffect } from 'preact/hooks';
import * as api from '../api.js';

// Admin <dialog>: list users + usage, create (key shown once), toggle, edit models, delete.
export function Admin({ open, onClose, models }) {
  const dlg = useRef();
  const [users, setUsers] = useState([]);
  const [error, setError] = useState('');
  const [name, setName] = useState('');
  const [newKey, setNewKey] = useState(null); // {name, key} shown once

  const reload = () => api.adminUsers().then(setUsers).catch((e) => setError(e.message));
  useEffect(() => {
    if (open) { !dlg.current.open && dlg.current.showModal(); reload(); }
    else dlg.current.open && dlg.current.close();
  }, [open]);

  const run = async (fn) => { setError(''); try { await fn(); await reload(); } catch (e) { setError(e.message); } };

  const create = (e) => {
    e.preventDefault();
    run(async () => { const r = await api.createUser({ name }); setNewKey({ name: r.user.name, key: r.key }); setName(''); });
  };

  // allowedModels: null = all models. Prompt keeps this simple: comma-separated list, empty = all.
  const editModels = (u) => {
    const v = prompt(`Allowed models for ${u.name} (comma-separated, empty = all).\nAvailable: ${models.join(', ')}`, (u.allowedModels || []).join(', '));
    if (v === null) return;
    const list = v.split(',').map((s) => s.trim()).filter(Boolean);
    run(() => api.patchUser(u.id, { allowedModels: list.length ? list : null }));
  };

  return (
    <dialog ref={dlg} onClose={() => { setNewKey(null); onClose(); }} class="wide">
      <h2>Users</h2>
      {error && <p class="error" role="alert">{error}</p>}
      {newKey && (
        <div class="notice">
          <p><b>Key for {newKey.name}</b> — copy it now, it will <b>not</b> be shown again.</p>
          <code class="key">{newKey.key}</code>{' '}
          <button class="btn" onClick={() => navigator.clipboard?.writeText(newKey.key)}>Copy</button>
        </div>
      )}
      <div class="table-wrap">
        <table>
          <thead><tr><th>Name</th><th>Active</th><th>Models</th><th>Req</th><th>Tokens in/out</th><th></th></tr></thead>
          <tbody>
            {users.map((u) => (
              <tr key={u.id}>
                <td>{u.name}</td>
                <td><input type="checkbox" checked={u.active} aria-label="Active" onChange={(e) => run(() => api.patchUser(u.id, { active: e.currentTarget.checked }))} /></td>
                <td><button class="link" onClick={() => editModels(u)}>{u.allowedModels ? `${u.allowedModels.length} allowed` : 'all'}</button></td>
                <td>{u.requests}</td>
                <td>{u.inputTokens}/{u.outputTokens}</td>
                <td><button class="btn danger" onClick={() => confirm(`Delete ${u.name}?`) && run(() => api.deleteUser(u.id))}>Delete</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <form class="inline" onSubmit={create}>
        <input placeholder="New user name" value={name} required onInput={(e) => setName(e.currentTarget.value)} />
        <button class="btn primary">Create</button>
      </form>
      <div class="actions"><button class="btn" onClick={() => dlg.current.close()}>Close</button></div>
    </dialog>
  );
}
