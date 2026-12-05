import { useState } from 'preact/hooks';
import * as api from '../api.js';
import { Sparkle } from '../icons.jsx';

// One field; a segmented control decides whether it's a user key or the admin password.
export function Login({ onLogin }) {
  const [admin, setAdmin] = useState(false);
  const [secret, setSecret] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);

  async function submit(e) {
    e.preventDefault();
    setBusy(true); setError('');
    try {
      await api.login(admin ? { password: secret } : { key: secret });
      onLogin();
    } catch (err) { setError(err.message); }
    setBusy(false);
  }
  const mode = (isAdmin) => () => { setAdmin(isAdmin); setSecret(''); setError(''); };

  return (
    <div class="login-wrap">
      <form class="login" onSubmit={submit}>
        <div class="logo"><Sparkle size={26} /></div>
        <h1>CLIProxy Chat</h1>
        <div class="seg" role="group" aria-label="Sign-in type">
          <button type="button" aria-pressed={!admin} onClick={mode(false)}>User key</button>
          <button type="button" aria-pressed={admin} onClick={mode(true)}>Admin</button>
        </div>
        {/* hidden username keeps password managers (and Chrome's a11y audit) happy */}
        <input type="text" name="username" autocomplete="username" value={admin ? 'admin' : 'user'} hidden readonly />
        <input type={admin ? 'password' : 'text'} name="secret" autocomplete={admin ? 'current-password' : 'off'}
          placeholder={admin ? 'Admin password' : 'Paste your key'} value={secret} autocapitalize="off" autocorrect="off" spellcheck={false}
          onInput={(e) => setSecret(e.currentTarget.value)} required autofocus />
        <button class="btn primary" disabled={busy}>{busy ? 'Signing in…' : 'Sign in'}</button>
        {error && <p class="error" role="alert" style="margin:0">{error}</p>}
      </form>
    </div>
  );
}
