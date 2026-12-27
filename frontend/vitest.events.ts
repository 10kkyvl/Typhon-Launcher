import { vi } from 'vitest';

// Keep the generated event names. Only the native bootstrap freezes the
// Wails creator registry, which the isolated test runtimes do not provide.
vi.mock('./bindings/github.com/wailsapp/wails/v3/internal/eventcreate.js', () => ({}));
