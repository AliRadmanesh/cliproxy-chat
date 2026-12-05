import { useRef, useEffect } from 'preact/hooks';
import { renderMarkdown, highlightBlock } from '../markdown.js';

// Renders sanitized markdown, then (after each update) adds a copy button
// and lazy syntax highlighting to every code block.
export function Markdown({ text }) {
  const ref = useRef();
  useEffect(() => {
    ref.current.querySelectorAll('pre').forEach((pre) => {
      const code = pre.querySelector('code');
      if (!code) return;
      pre.dataset.lang = /language-(\w+)/.exec(code.className)?.[1] || 'code';
      if (!pre.querySelector('.copy')) {
        const b = document.createElement('button');
        b.className = 'copy'; b.type = 'button'; b.textContent = 'Copy';
        b.onclick = async () => {
          await navigator.clipboard?.writeText(code.textContent);
          b.textContent = 'Copied'; setTimeout(() => (b.textContent = 'Copy'), 1200);
        };
        pre.appendChild(b);
      }
      highlightBlock(code);
    });
  });
  // dir="auto" lets Persian/Arabic text flow right-to-left.
  return <div class="md" dir="auto" ref={ref} dangerouslySetInnerHTML={{ __html: renderMarkdown(text) }} />;
}
