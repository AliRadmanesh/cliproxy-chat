import { useRef, useState, useEffect } from 'preact/hooks';
import { prepareImage, imageSrc } from '../image.js';
import { Paperclip, Globe, ArrowUp, Stop, Close } from '../icons.jsx';

// Browsers with CSS `field-sizing: content` grow the textarea natively; for the
// rest we measure scrollHeight ourselves. Either way the box GROWS with the text
// (up to ~45% of the visible height) instead of showing an inner scrollbar early.
const nativeGrow = typeof CSS !== 'undefined' && CSS.supports?.('field-sizing', 'content');
const isTouch = () => matchMedia('(pointer: coarse)').matches;

export function Composer({ streaming, onSend, onStop, searchAvailable, search, setSearch, focusKey }) {
  const [text, setText] = useState('');
  const [images, setImages] = useState([]);
  const [err, setErr] = useState('');
  const [drag, setDrag] = useState(false);
  const ta = useRef(), fileInput = useRef(), wrap = useRef();

  const grow = () => {
    if (nativeGrow) return;
    const el = ta.current; el.style.height = 'auto'; el.style.height = el.scrollHeight + 'px';
  };

  // Publish our height so the "jump to latest" button can sit just above us.
  useEffect(() => {
    const ro = new ResizeObserver(() => document.documentElement.style.setProperty('--composer-h', wrap.current.offsetHeight + 'px'));
    ro.observe(wrap.current);
    return () => ro.disconnect();
  }, []);
  // Focus the box on desktop when switching chats (on phones this would pop the keyboard).
  useEffect(() => { if (!isTouch()) ta.current?.focus(); }, [focusKey]);

  function submit() {
    if (streaming || (!text.trim() && !images.length)) return;
    onSend(text.trim(), images);
    setText(''); setImages([]);
    requestAnimationFrame(grow);
  }

  async function addFiles(files) {
    const imgs = [...files].filter((f) => f.type.startsWith('image/'));
    if (!imgs.length) return;
    setErr('');
    try { const added = await Promise.all(imgs.map(prepareImage)); setImages((cur) => [...cur, ...added]); }
    catch { setErr('Could not read that image.'); }
  }

  function onKey(e) {
    // Enter sends on desktop; on touch keyboards Enter is a newline (Send button sends).
    if (e.key === 'Enter' && !e.shiftKey && !isTouch() && !e.isComposing) { e.preventDefault(); submit(); }
  }

  const canSend = text.trim() || images.length;
  return (
    <div class="composer-wrap" ref={wrap}>
      <div class={'composer' + (drag ? ' drag' : '')}
        onDragOver={(e) => { e.preventDefault(); setDrag(true); }} onDragLeave={() => setDrag(false)}
        onDrop={(e) => { e.preventDefault(); setDrag(false); addFiles(e.dataTransfer.files); }}>
        {images.length > 0 && (
          <div class="attach">
            {images.map((im, i) => (
              <span class="thumb" key={i}>
                <img src={imageSrc(im)} alt="Attachment to send" />
                <button type="button" aria-label="Remove image" onClick={() => setImages(images.filter((_, j) => j !== i))}><Close size={12} /></button>
              </span>
            ))}
          </div>
        )}
        {err && <p class="error" style="margin:0 0 .4rem">{err}</p>}
        <textarea ref={ta} rows={1} value={text} placeholder="Message…" dir="auto" aria-label="Message"
          enterkeyhint="enter" autocapitalize="sentences"
          onInput={(e) => { setText(e.currentTarget.value); grow(); }} onKeyDown={onKey}
          onPaste={(e) => { if (e.clipboardData.files.length) { e.preventDefault(); addFiles(e.clipboardData.files); } }} />
        <div class="tools">
          <input ref={fileInput} type="file" accept="image/*" multiple hidden
            onChange={(e) => { addFiles(e.currentTarget.files); e.currentTarget.value = ''; }} />
          <button type="button" class="icon-btn" title="Attach image" aria-label="Attach image" onClick={() => fileInput.current.click()}><Paperclip /></button>
          {searchAvailable && (
            <button type="button" class="pill" aria-pressed={search} onClick={() => setSearch(!search)} title="Let the model search the web">
              <Globe size={16} /> Search
            </button>
          )}
          <span class="spacer" />
          {/* mousedown preventDefault keeps focus (and the phone keyboard) in the textarea */}
          {streaming
            ? <button type="button" class="send" aria-label="Stop" onMouseDown={(e) => e.preventDefault()} onClick={onStop}><Stop size={16} /></button>
            : <button type="button" class="send" aria-label="Send" disabled={!canSend} onMouseDown={(e) => e.preventDefault()} onClick={submit}><ArrowUp /></button>}
        </div>
      </div>
      <p class="hint">Enter to send · Shift+Enter for a new line</p>
    </div>
  );
}
