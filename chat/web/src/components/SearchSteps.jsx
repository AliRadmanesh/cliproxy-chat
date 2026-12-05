import { Globe, Chevron } from '../icons.jsx';

const host = (u) => { try { return new URL(u).hostname.replace(/^www\./, ''); } catch { return u; } };
const label = (s) => (typeof s.input === 'string' ? s.input : s.input?.query || s.input?.url || JSON.stringify(s.input));

// Collapsed pill ("Searched the web · 2 steps") that expands into the step timeline.
// Open by default only while the turn is still streaming.
export function SearchSteps({ steps = [], streaming }) {
  if (!steps.length) return null;
  return (
    <details class="search" open={streaming}>
      <summary>
        {streaming ? <span class="spin" /> : <Globe size={14} />}
        {streaming ? 'Searching the web…' : `Searched the web · ${steps.length} step${steps.length > 1 ? 's' : ''}`}
        <span class="chev"><Chevron size={14} /></span>
      </summary>
      <ol class="steps">
        {steps.map((s) => (
          <li key={s.id}>
            {s.provider && <span class="badge">{s.provider}</span>}{' '}
            <b>{s.tool === 'fetch_url' ? 'Read' : 'Search'}</b> <code>{label(s)}</code>
            {!s.done && <span class="muted"> …</span>}
            {s.error && <div class="error">{s.error}</div>}
            {s.results?.length > 0 && (
              <ul>
                {s.results.map((r) => (
                  <li key={r.url}>
                    <a href={r.url} target="_blank" rel="noopener noreferrer">{r.title || host(r.url)}</a>
                    {r.snippet && <div class="muted snip">{r.snippet}</div>}
                  </li>
                ))}
              </ul>
            )}
          </li>
        ))}
      </ol>
    </details>
  );
}

// Source chips under the answer: cited pages first, then (deduped) search results.
export function Sources({ steps = [], citations = [] }) {
  const seen = new Map();
  for (const c of citations) seen.set(c.url, c.title || host(c.url));
  if (!seen.size) for (const s of steps) for (const r of s.results || []) if (s.tool !== 'fetch_url') seen.set(r.url, r.title || host(r.url));
  const list = [...seen].slice(0, 8);
  if (!list.length) return null;
  return (
    <div class="chips">
      {list.map(([url, title], i) => (
        <a class="chip" key={url} href={url} target="_blank" rel="noopener noreferrer" title={title}>
          <b>{i + 1}</b> {host(url)}
        </a>
      ))}
    </div>
  );
}
