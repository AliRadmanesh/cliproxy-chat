import { Plus, Trash, Close } from '../icons.jsx';

const DAY = 864e5;
// Bucket chats like ChatGPT: Today / Yesterday / Previous 7 days / Older.
function group(convs) {
  const startOfToday = new Date().setHours(0, 0, 0, 0);
  const buckets = [['Today', []], ['Yesterday', []], ['Previous 7 days', []], ['Older', []]];
  for (const c of convs) {
    const age = startOfToday - (c.updated || 0);
    buckets[(c.updated || 0) >= startOfToday ? 0 : age <= DAY ? 1 : age <= 7 * DAY ? 2 : 3][1].push(c);
  }
  return buckets.filter(([, l]) => l.length);
}

export function Sidebar({ convs, currentId, onSelect, onNew, onDelete, onClose }) {
  return (
    <aside class="sidebar" aria-label="Chats">
      <div class="side-head">
        <button class="btn new" onClick={onNew}><Plus size={18} /> New chat</button>
        <button class="icon-btn" aria-label="Close sidebar" onClick={onClose}><Close /></button>
      </div>
      <nav class="side-list">
        {group(convs).map(([name, list]) => (
          <section key={name}>
            <div class="side-group">{name}</div>
            {list.map((c) => (
              <div key={c.id} class={'conv' + (c.id === currentId ? ' active' : '')}>
                <button class="title" onClick={() => onSelect(c.id)} dir="auto" title={c.title}>{c.title || 'New chat'}</button>
                <button class="icon-btn del" aria-label="Delete chat" onClick={() => confirm('Delete this chat?') && onDelete(c.id)}><Trash size={16} /></button>
              </div>
            ))}
          </section>
        ))}
        {!convs.length && <p class="muted pad">No chats yet</p>}
      </nav>
    </aside>
  );
}
