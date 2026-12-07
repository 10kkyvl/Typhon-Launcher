import { describe, expect, it } from 'vitest';

// An error's own text is Go's prose or the transport's: it is matched, never shown. The player reads the
// catalog's words for the error's code (`codeText`, `libraryErrorText`, `actionErrorText`, …).
const sources = import.meta.glob<string>(['../../**/*.svelte', '../../**/*.ts', '!../../**/*.test.ts', '!../../**/node_modules/**'], {
  query: '?raw',
  import: 'default',
  eager: true,
});
// `stores/sources.ts` compares an add's failure with the `source:error` event that says the same thing.
const READS_THE_TEXT = ['./errors.ts', '../stores/sources.ts'];

describe("an error's own text", () => {
  it('is read only where it is matched, so no screen can show it', () => {
    const users = Object.entries(sources)
      .filter(([, source]) => /\berrorMessage\b/.test(source))
      .map(([path]) => path)
      .sort();
    expect(users).toEqual([...READS_THE_TEXT].sort());
  });
});
