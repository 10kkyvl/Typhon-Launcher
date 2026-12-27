import { compile } from 'svelte/compiler';
import { onTestFinished } from 'vitest';

// For *.dom.test.ts only. The test build drops component CSS, so getComputedStyle sees no rule of a
// mounted component. This puts the component's own stylesheet into the document for the current test,
// scoped with the class Svelte gave `element`, so the cascade can be asserted: which rule wins and
// under which ancestor class. jsdom still lays nothing out, resolves no var() and applies no @media
// (`mediaMatching` stands one in).
export function applyStyles(element: Element, source: string): void {
  const scope = [...element.classList].find((name) => name.startsWith('svelte-'));
  if (!scope) throw new Error('the element carries no Svelte scope class');
  const css = compile(source, { css: 'external', cssHash: () => scope, filename: 'Component.svelte' }).css?.code;
  if (!css) throw new Error('the component has no style block');
  const style = document.createElement('style');
  style.textContent = css;
  document.head.append(style);
  onTestFinished(() => style.remove());
}

/** The bodies of the `@media <query>` blocks of a stylesheet or a component's source, in their order. */
export function mediaBlocks(source: string, query: string): string[] {
  return mediaSpans(source, query).map(({ body }) => body);
}

/**
 * `source` with its `@media <query>` blocks taken as matching: their rules stand where the blocks
 * stood. jsdom applies no `@media`; this shows the cascade a browser has when the query matches.
 */
export function mediaMatching(source: string, query: string): string {
  let out = source;
  for (const { start, end, body } of mediaSpans(source, query).reverse()) out = out.slice(0, start) + body + out.slice(end);
  return out;
}

function mediaSpans(source: string, query: string): { start: number; end: number; body: string }[] {
  const spans: { start: number; end: number; body: string }[] = [];
  const head = `@media ${query}`;
  for (let start = source.indexOf(head); start >= 0; start = source.indexOf(head, start + head.length)) {
    const open = source.indexOf('{', start);
    if (open < 0 || source.slice(start + head.length, open).trim() !== '') continue;
    let depth = 0;
    let end = open;
    for (; end < source.length; end += 1) {
      if (source[end] === '{') depth += 1;
      else if (source[end] === '}' && --depth === 0) break;
    }
    spans.push({ start, end: end + 1, body: source.slice(open + 1, end) });
  }
  return spans;
}
