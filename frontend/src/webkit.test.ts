import { describe, expect, it } from 'vitest';

// A lookbehind literal fails while parsing, before main can render even the startup error.
const scripts = import.meta.glob<string>(['./**/*.{ts,svelte}', '!./**/*.test.ts', '!./**/testing/**'], {
  query: '?raw', import: 'default', eager: true,
});

describe('the macOS 12 WebView', () => {
  it('can parse the regular expressions loaded by the launcher', () => {
    expect(Object.keys(scripts).filter((file) => /\(\?<[!=]/.test(scripts[file]))).toEqual([]);
  });
});
