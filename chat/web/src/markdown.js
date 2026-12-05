// Markdown -> sanitized HTML. Model output and fetched web content are
// UNTRUSTED, so everything goes through DOMPurify before reaching the DOM.
import { marked } from 'marked';
import DOMPurify from 'dompurify';

marked.setOptions({ gfm: true, breaks: true });

// Make links open safely in a new tab.
DOMPurify.addHook('afterSanitizeAttributes', (node) => {
  if (node.tagName === 'A') {
    node.setAttribute('target', '_blank');
    node.setAttribute('rel', 'noopener noreferrer nofollow');
  }
});

// FORBID_TAGS img: remote images are a data-exfiltration channel for prompt injection (see server CSP).
export const renderMarkdown = (src) => DOMPurify.sanitize(marked.parse(src || ''), { FORBID_TAGS: ['img'] });

// highlight.js core + languages, each loaded only when first seen.
const loaders = {
  javascript: () => import('highlight.js/lib/languages/javascript'),
  typescript: () => import('highlight.js/lib/languages/typescript'),
  python: () => import('highlight.js/lib/languages/python'),
  go: () => import('highlight.js/lib/languages/go'),
  bash: () => import('highlight.js/lib/languages/bash'),
  json: () => import('highlight.js/lib/languages/json'),
  xml: () => import('highlight.js/lib/languages/xml'),
  css: () => import('highlight.js/lib/languages/css'),
  sql: () => import('highlight.js/lib/languages/sql'),
  yaml: () => import('highlight.js/lib/languages/yaml'),
};
const alias = { js: 'javascript', ts: 'typescript', py: 'python', sh: 'bash', shell: 'bash', html: 'xml', yml: 'yaml' };

let hljsPromise;
const getHljs = () => (hljsPromise ??= import('highlight.js/lib/core').then((m) => m.default));

export async function highlightBlock(codeEl) {
  const m = /language-(\w+)/.exec(codeEl.className);
  const lang = m && (alias[m[1]] || m[1]);
  if (!lang || !loaders[lang]) return;
  const hljs = await getHljs();
  if (!hljs.getLanguage(lang)) hljs.registerLanguage(lang, (await loaders[lang]()).default);
  if (codeEl.dataset.hl === codeEl.textContent) return;
  const out = hljs.highlight(codeEl.textContent, { language: lang, ignoreIllegals: true });
  codeEl.innerHTML = out.value; // hljs escapes its input
  codeEl.dataset.hl = codeEl.textContent;
}
