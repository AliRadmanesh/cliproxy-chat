import { useState, useEffect, useRef } from 'preact/hooks';
import * as api from './api.js';
import * as store from './store.js';
import { Login } from './components/Login.jsx';
import { Sidebar } from './components/Sidebar.jsx';
import { Message } from './components/Message.jsx';
import { Composer } from './components/Composer.jsx';
import { Personas } from './components/Personas.jsx';
import { Admin } from './components/Admin.jsx';
import { Menu, Plus, More, Edit, Users, Logout, Down, Sparkle } from './icons.jsx';

const isMobile = () => matchMedia('(max-width: 760px)').matches;
const STARTERS = [
  ['Explain something simply', 'Explain how HTTP/3 differs from HTTP/2, in simple terms.'],
  ['Write some code', 'Write a Go function that retries an HTTP request with exponential backoff.'],
  ['Summarize and compare', 'Compare PostgreSQL and SQLite for a small self-hosted app.'],
];
const PREFERRED = ['claude-sonnet-5-5', 'claude-sonnet-5', 'claude-opus-5-5', 'claude-haiku-5-5'];
const SEARCH_STARTER = ['What is in the news today?', 'What are the most important tech news stories today?'];

export function App() {
  const [auth, setAuth] = useState(undefined); // undefined = checking, null = logged out
  const [models, setModels] = useState([]);
  const [model, setModel] = useState(store.getSetting('model', ''));
  const [convs, setConvs] = useState([]);
  const [conv, setConv] = useState(null);       // the open conversation (null = blank "new chat")
  const [personas, setPersonas] = useState(store.loadPersonas());
  const [personaId, setPersonaId] = useState(store.getSetting('persona', 'default'));
  const [search, setSearch] = useState(store.getSetting('search', true));
  const [streaming, setStreaming] = useState(false);
  const [error, setError] = useState('');
  const [nav, setNav] = useState(!isMobile());   // sidebar visible? (overlay on phones, collapsible on desktop)
  const [showJump, setShowJump] = useState(false);
  const stick = useRef(true);                       // true while the user is at the bottom of the thread
  const menu = useRef();
  const [dlg, setDlg] = useState(null);          // 'personas' | 'admin' | null
  const abortRef = useRef(null);
  const scroller = useRef();

  const refreshAuth = () => api.me().then(setAuth).catch(() => setAuth(null));

  // Any 401 anywhere drops back to the login screen.
  useEffect(() => { api.setUnauthorizedHandler(() => setAuth(null)); refreshAuth(); }, []);

  // After login: load models + history.
  useEffect(() => {
    if (!auth) return;
    api.listModels().then((all) => {
      const ms = auth.models ? all.filter((m) => auth.models.includes(m)) : all;
      setModels(ms);
      // Keep the saved choice; otherwise prefer a current general-purpose model over the alphabetical first.
      setModel((cur) => (ms.includes(cur) ? cur : PREFERRED.find((m) => ms.includes(m)) || ms[0] || ''));
    }).catch((e) => setError(e.message));
    store.listConversations().then(setConvs);
    if (!auth.sync) { store.disableSync(); return; }
    const pull = () => store.sync().then((changed) => changed && store.listConversations().then(setConvs));
    store.enableSync(auth.role + ':' + auth.name).then(pull);
    const onVisible = () => document.visibilityState === 'visible' && pull();
    document.addEventListener('visibilitychange', onVisible); addEventListener('online', pull);
    return () => { document.removeEventListener('visibilitychange', onVisible); removeEventListener('online', pull); };
  }, [auth]);

  // iOS keeps the layout viewport full-height under the on-screen keyboard; sizing the app to the
  // *visual* viewport keeps the composer visible above it (and lets the textarea grow into free space).
  useEffect(() => {
    const vv = window.visualViewport; if (!vv) return;
    const set = () => document.documentElement.style.setProperty('--app-h', vv.height + 'px');
    set(); vv.addEventListener('resize', set);
    return () => vv.removeEventListener('resize', set);
  }, []);

  // Follow the stream only while the user is at the bottom; scrolling up releases it.
  useEffect(() => { const el = scroller.current; if (el && stick.current) el.scrollTop = el.scrollHeight; }, [conv, streaming]);
  const onScroll = () => {
    const el = scroller.current;
    stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
    setShowJump(!stick.current);
  };
  const toBottom = () => { stick.current = true; scroller.current.scrollTo({ top: scroller.current.scrollHeight, behavior: 'smooth' }); };

  // Esc closes the phone drawer.
  useEffect(() => { const k = (e) => e.key === 'Escape' && isMobile() && setNav(false); addEventListener('keydown', k); return () => removeEventListener('keydown', k); }, []);

  const persona = personas.find((p) => p.id === personaId) || personas[0];

  async function select(id) {
    if (streaming) return;
    const c = await store.loadConversation(id);
    if (!c) return;
    setConv(c); isMobile() && setNav(false); setError(''); stick.current = true;
    if (models.includes(c.model)) setModel(c.model);
    if (personas.some((p) => p.id === c.personaId)) setPersonaId(c.personaId);
  }
  // Retry = drop the failed assistant message AND its user message, then send that user turn again.
  function retry() {
    if (streaming || !conv) return;
    const msgs = conv.messages, user = msgs[msgs.length - 2];
    if (user?.role !== 'user') return;
    conv.messages = msgs.slice(0, -2);
    send(user.content, user.images || []);
  }
  const newChat = () => { if (!streaming) { setConv(null); isMobile() && setNav(false); setError(''); } };
  async function remove(id) {
    await store.deleteConversation(id);
    if (conv?.id === id) setConv(null);
    setConvs(await store.listConversations());
  }

  async function send(text, images) {
    setError(''); stick.current = true;
    const asst = { role: 'assistant', content: '', steps: [], citations: [] };
    const base = conv || { id: store.newId(), messages: [] };
    const c = {
      ...base, model, personaId,
      title: base.title || text.slice(0, 60) || 'Image',   // first message names the chat
      messages: [...base.messages, { role: 'user', content: text, images }, asst],
    };

    // Re-render at most once per frame while deltas stream in.
    let queued = false;
    const flush = () => { if (!queued) { queued = true; requestAnimationFrame(() => { queued = false; setConv({ ...c, messages: [...c.messages] }); }); } };
    setConv({ ...c }); setStreaming(true);
    const ctrl = new AbortController();
    abortRef.current = ctrl;

    // Turn stored messages into the API shape (images become content blocks).
    const messages = c.messages.slice(0, -1).filter((m) => m.content || m.images?.length).map((m) => ({
      role: m.role,
      content: m.images?.length
        ? [...m.images.map((im) => ({ type: 'image', mediaType: im.mediaType, data: im.data })), { type: 'text', text: m.content || ' ' }]
        : m.content,
    }));
    const payload = { model, search: search && auth.search.length > 0, messages };
    if (persona?.prompt) payload.system = persona.prompt;

    try {
      for await (const ev of api.streamChat(payload, ctrl.signal)) {
        if (ev.type === 'delta') asst.content += ev.text;
        else if (ev.type === 'search_start') asst.steps.push({ id: ev.id, tool: ev.tool, input: ev.input, provider: ev.provider });
        else if (ev.type === 'search_result') {
          const s = asst.steps.find((x) => x.id === ev.id);
          if (s) Object.assign(s, { done: true, provider: ev.provider || s.provider, error: ev.error, results: ev.results });
        }
        else if (ev.type === 'citation') { if (!asst.citations.some((x) => x.url === ev.url)) asst.citations.push({ url: ev.url, title: ev.title }); }
        else if (ev.type === 'usage') asst.usage = { input: ev.input, output: ev.output };
        else if (ev.type === 'error') asst.error = ev.message;
        flush();
      }
    } catch (e) {
      if (e.name !== 'AbortError') asst.error = e.message; // Stop button isn't an error
    }
    setConv({ ...c, messages: [...c.messages] });
    setStreaming(false); abortRef.current = null;
    await store.saveConversation(c);
    setConvs(await store.listConversations());
  }

  if (auth === undefined) return null;
  if (!auth) return <Login onLogin={refreshAuth} />;

  const pick = (setter, key) => (e) => { setter(e.currentTarget.value); store.setSetting(key, e.currentTarget.value); };
  const messages = conv?.messages || [];

  const closeMenu = (fn) => () => { menu.current?.hidePopover?.(); fn?.(); };
  const starters = [...(auth.search.length ? [SEARCH_STARTER] : []), ...STARTERS];

  return (
    <div class={'app' + (nav ? '' : ' nav-closed')}>
      <Sidebar convs={convs} currentId={conv?.id} onSelect={select} onNew={newChat}
        onDelete={remove} onClose={() => setNav(false)} />
      <div class="scrim" onClick={() => setNav(false)} />
      <main>
        <header>
          <button class="icon-btn" aria-label="Toggle sidebar" onClick={() => setNav(!nav)}><Menu /></button>
          <select class="model-select" aria-label="Model" value={model} onChange={pick(setModel, 'model')}>
            {models.map((m) => <option key={m}>{m}</option>)}
          </select>
          <span class="spacer" />
          <button class="icon-btn" aria-label="New chat" title="New chat" onClick={newChat}><Plus /></button>
          <button class="icon-btn" aria-label="More" title="More" popovertarget="app-menu"><More /></button>
          <div id="app-menu" class="menu-pop" popover="auto" ref={menu}>
            <div class="who">Signed in as <b>{auth.name}</b></div>
            <label class="row">Persona
              <select aria-label="Persona" value={personaId} onChange={pick(setPersonaId, 'persona')}>
                {personas.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
              </select>
            </label>
            <button class="menu-item" onClick={closeMenu(() => setDlg('personas'))}><Edit size={18} /> Edit personas</button>
            {auth.role === 'admin' && <button class="menu-item" onClick={closeMenu(() => setDlg('admin'))}><Users size={18} /> Users</button>}
            <hr />
            <button class="menu-item" onClick={() => store.sync().finally(() => api.logout()).finally(() => { store.disableSync(); setAuth(null); })}><Logout size={18} /> Sign out</button>
          </div>
        </header>
        <div class="messages" ref={scroller} onScroll={onScroll}>
          <div class="thread">
            {messages.length === 0 ? (
              <div class="hero">
                <span class="logo"><Sparkle size={34} /></span>
                <h2>How can I help?</h2>
                <div class="starters">
                  {starters.map(([title, prompt]) => <button key={title} onClick={() => !streaming && send(prompt, [])}>{title}</button>)}
                </div>
              </div>
            ) : messages.map((m, i) => <Message key={i} m={m} streaming={streaming && i === messages.length - 1}
                onRetry={!streaming && i === messages.length - 1 && m.error ? retry : undefined} />)}
            {error && <p class="error" role="alert">{error}</p>}
          </div>
        </div>
        {showJump && <button class="jump" aria-label="Jump to latest" onClick={toBottom}><Down size={18} /></button>}
        <Composer streaming={streaming} onSend={send} onStop={() => abortRef.current?.abort()} focusKey={conv?.id}
          searchAvailable={auth.search.length > 0} search={search}
          setSearch={(v) => { setSearch(v); store.setSetting('search', v); }} />
      </main>
      <Personas open={dlg === 'personas'} onClose={() => setDlg(null)} personas={personas}
        onChange={(list) => { store.saveCustomPersonas(list); setPersonas(list); }} />
      {auth.role === 'admin' && <Admin open={dlg === 'admin'} onClose={() => setDlg(null)} models={models} />}
    </div>
  );
}
