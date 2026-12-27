import './vitest.events';
import '@testing-library/svelte/vitest';
import { afterEach, vi } from 'vitest';
import { locale } from './src/lib/i18n';

locale.set('ru');

// A store that keeps a value in the page's storage would hand it to the next test of the file.
function emptyStorage(name: 'localStorage' | 'sessionStorage'): void {
  const storage: unknown = Reflect.get(globalThis, name);
  if (storage instanceof Object && 'clear' in storage && typeof storage.clear === 'function') storage.clear();
}

afterEach(() => {
  vi.useRealTimers();
  locale.set('ru');
  emptyStorage('localStorage');
  emptyStorage('sessionStorage');
});
