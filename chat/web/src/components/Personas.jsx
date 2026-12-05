import { useRef, useState, useEffect } from 'preact/hooks';
import { newId } from '../store.js';

// <dialog> to create/edit/delete system-prompt personas (built-ins are read-only).
export function Personas({ open, onClose, personas, onChange }) {
  const dlg = useRef();
  const [editing, setEditing] = useState(null);
  useEffect(() => { open ? !dlg.current.open && dlg.current.showModal() : dlg.current.open && dlg.current.close(); }, [open]);

  function save(e) {
    e.preventDefault();
    const p = editing;
    onChange(p.id ? personas.map((x) => (x.id === p.id ? p : x)) : [...personas, { ...p, id: newId() }]);
    setEditing(null);
  }

  return (
    <dialog ref={dlg} onClose={onClose}>
      <h2>Personas</h2>
      {editing ? (
        <form onSubmit={save}>
          <input placeholder="Name" value={editing.name} required onInput={(e) => setEditing({ ...editing, name: e.currentTarget.value })} />
          <textarea class="field" rows={6} placeholder="System prompt" value={editing.prompt} dir="auto"
            onInput={(e) => setEditing({ ...editing, prompt: e.currentTarget.value })} />
          <div class="actions"><button type="button" class="btn" onClick={() => setEditing(null)}>Cancel</button><button class="btn primary">Save</button></div>
        </form>
      ) : (
        <>
          <ul class="list">
            {personas.map((p) => (
              <li key={p.id}>
                <span>{p.name}{p.builtin && <small class="muted"> (built-in)</small>}</span>
                {!p.builtin && (
                  <span>
                    <button class="btn" onClick={() => setEditing(p)}>Edit</button>{' '}
                    <button class="btn danger" onClick={() => onChange(personas.filter((x) => x.id !== p.id))}>Delete</button>
                  </span>
                )}
              </li>
            ))}
          </ul>
          <div class="actions">
            <button class="btn" onClick={() => setEditing({ name: '', prompt: '' })}>+ New persona</button>
            <button class="btn primary" onClick={() => dlg.current.close()}>Close</button>
          </div>
        </>
      )}
    </dialog>
  );
}
