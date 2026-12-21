// Early Monterey WebViews lack the built-ins below.
// Vite transforms syntax only. The sidebar and library already use them during startup.
type Test = (item: unknown, index: number, source: unknown[]) => unknown;

function lastMatch(source: unknown[], test: Test, receiver: unknown) {
  if (typeof test !== 'function') throw new TypeError('Expected a predicate');
  for (let index = source.length - 1; index >= 0; index--) {
    const item = source[index];
    if (test.call(receiver, item, index, source)) return { item, index };
  }
}

function supply(target: object, key: string, value: unknown) {
  if (!(key in target)) Object.defineProperty(target, key, { value, writable: true, configurable: true });
}

export function installWebViewMethods(arrays: object, objects: object): void {
  supply(arrays, 'at', function (this: unknown[], index: number) {
    const offset = Math.trunc(index) || 0;
    const pos = offset < 0 ? this.length + offset : offset;
    return pos < 0 || pos >= this.length ? undefined : this[pos];
  });
  supply(arrays, 'findLast', function (this: unknown[], test: Test, receiver?: unknown) {
    return lastMatch(this, test, receiver)?.item;
  });
  supply(arrays, 'findLastIndex', function (this: unknown[], test: Test, receiver?: unknown) {
    return lastMatch(this, test, receiver)?.index ?? -1;
  });
  supply(arrays, 'toSorted', function <T>(this: readonly T[], compare?: (a: T, b: T) => number) {
    return Array.from(this).sort(compare);
  });
  supply(objects, 'hasOwn', (obj: object, key: PropertyKey) => Object.prototype.hasOwnProperty.call(obj, key));
}

installWebViewMethods(Array.prototype, Object);
