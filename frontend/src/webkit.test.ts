import { describe, expect, it } from 'vitest';
import { installWebViewMethods } from './webkit';

// A lookbehind literal fails while parsing, before main can render even the startup error.
const scripts = import.meta.glob<string>(['./**/*.{ts,svelte}', '!./**/*.test.ts', '!./**/testing/**'], {
  query: '?raw', import: 'default', eager: true,
});

describe('the macOS 12 WebView', () => {
  it('keeps the native methods in a newer WebView', () => {
    const arrays = Object.freeze({ at: Array.prototype.at, findLast: Array.prototype.findLast,
      findLastIndex: Array.prototype.findLastIndex, toSorted: Array.prototype.toSorted });
    const objects = Object.freeze({ hasOwn: Object.hasOwn });
    installWebViewMethods(arrays, objects);
  });

  it('reads from the end, finds the last layer and sorts a copy without changing the source', () => {
    const arrays = Object.create(null) as typeof Array.prototype;
    const objects = Object.create(null) as ObjectConstructor;
    installWebViewMethods(arrays, objects);
    installWebViewMethods(arrays, objects);
    const items = Object.freeze([2, 3, 2, 1]);
    expect(arrays.at.call(items, -1)).toBe(1);
    expect(arrays.at.call(items, -5)).toBeUndefined();
    expect(arrays.at.call(items, 1)).toBe(3);
    expect(arrays.findLast.call(items, (n) => n > 1)).toBe(2);
    expect(arrays.findLastIndex.call(items, (n) => n === 2)).toBe(2);
    expect(arrays.findLast.call(items, () => false)).toBeUndefined();
    expect(arrays.findLastIndex.call(items, () => false)).toBe(-1);
    expect(arrays.toSorted.call(items, (a, b) => a - b)).toEqual([1, 2, 2, 3]);
    expect(objects.hasOwn({ key: undefined }, 'key')).toBe(true);
    expect(objects.hasOwn({}, 'toString')).toBe(false);
    expect(Object.keys(arrays)).toEqual([]);
    expect(Object.keys(objects)).toEqual([]);
  });

  it('finds a value before its callback changes the source and passes the receiver', () => {
    const arrays = Object.create(null) as typeof Array.prototype;
    installWebViewMethods(arrays, {});
    const items = [1, 3, 2];
    const value = arrays.findLast.call(items, function (this: { limit: number }, n, i, source) {
      source[i] = 0;
      return n > this.limit;
    }, { limit: 2 });
    expect(value).toBe(3);
    expect(items).toEqual([1, 0, 0]);
  });

  it('can parse the regular expressions loaded by the launcher', () => {
    expect(Object.keys(scripts).filter((file) => /\(\?<[!=]/.test(scripts[file]))).toEqual([]);
  });
});
