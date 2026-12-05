import { useState } from 'preact/hooks';
import { Markdown } from './Markdown.jsx';
import { SearchSteps, Sources } from './SearchSteps.jsx';
import { imageSrc } from '../image.js';
import { Copy, Check } from '../icons.jsx';

export function Message({ m, streaming, onRetry }) {
  const [copied, setCopied] = useState(false);
  if (m.role === 'user') {
    return (
      <article class="msg user">
        {m.images?.length > 0 && <div class="thumbs">{m.images.map((im, i) => <img key={i} src={imageSrc(im)} alt="Attachment" />)}</div>}
        {m.content && <p class="plain" dir="auto">{m.content}</p>}
      </article>
    );
  }
  const copy = async () => { await navigator.clipboard?.writeText(m.content); setCopied(true); setTimeout(() => setCopied(false), 1400); };
  return (
    <article class="msg assistant">
      <SearchSteps steps={m.steps} streaming={streaming} />
      {m.content
        ? <Markdown text={m.content} />
        : streaming && !m.steps?.length && <span class="typing" aria-label="Thinking"><i /><i /><i /></span>}
      <Sources steps={m.steps} citations={m.citations} />
      {m.error && (
        <div class="alert" role="alert">
          <span>{m.error}</span>
          {onRetry && <button class="btn" onClick={onRetry}>Retry</button>}
        </div>
      )}
      {!streaming && m.content && (
        <div class="msg-actions">
          <button class="icon-btn" onClick={copy} aria-label="Copy answer" title="Copy">{copied ? <Check size={16} /> : <Copy size={16} />}</button>
          {m.usage && <span class="usage">{m.usage.input + m.usage.output} tokens</span>}
        </div>
      )}
    </article>
  );
}
