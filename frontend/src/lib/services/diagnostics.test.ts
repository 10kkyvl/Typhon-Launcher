import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const bindings = {
  ReportClientError: vi.fn(),
};

vi.mock('../../../bindings/typhon/internal/diagnostics', () => ({ Service: bindings }));

type FakeEvent = { type: string } & Record<string, unknown>;

class FakeWindow {
  private listeners = new Map<string, Array<(event: FakeEvent) => void>>();

  addEventListener(type: string, handler: (event: FakeEvent) => void) {
    const list = this.listeners.get(type) ?? [];
    list.push(handler);
    this.listeners.set(type, list);
  }

  removeEventListener() {}

  dispatchEvent(event: FakeEvent) {
    for (const handler of this.listeners.get(event.type) ?? []) handler(event);
    return true;
  }
}

function errorEvent(error: unknown, message = 'boom'): FakeEvent {
  return { type: 'error', error, message };
}

function rejectionEvent(reason: unknown): FakeEvent {
  return { type: 'unhandledrejection', reason };
}

let win: FakeWindow;

beforeEach(() => {
  vi.clearAllMocks();
  vi.resetModules();
  win = new FakeWindow();
  vi.stubGlobal('window', win);
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('installDiagnostics inside Wails', () => {
  it('reports a window error with sanitized fields', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValueOnce(undefined);
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    const err = new Error('load failed for C:\\Users\\Egor\\AppData\\Local\\Typhon\\game.exe');
    err.stack = 'Error: load failed\n    at start (C:\\Users\\Egor\\AppData\\Local\\Typhon\\game.exe:10:5)';
    win.dispatchEvent(errorEvent(err, err.message));

    expect(bindings.ReportClientError).toHaveBeenCalledTimes(1);
    const [component, operation, message, stack, fatal] = bindings.ReportClientError.mock.calls[0];
    expect(component).toBe('frontend');
    expect(operation).toBe('window.onerror');
    expect(message).not.toContain('Egor');
    expect(stack).not.toContain('Egor');
    expect(stack).toContain('at start');
    expect(fatal).toBe(true);
  });

  it('reports an unhandled promise rejection', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValueOnce(undefined);
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    const reason = new Error('rejected');
    win.dispatchEvent(rejectionEvent(reason));

    expect(bindings.ReportClientError).toHaveBeenCalledTimes(1);
    const [component, operation, message, , fatal] = bindings.ReportClientError.mock.calls[0];
    expect(component).toBe('frontend');
    expect(operation).toBe('window.unhandledrejection');
    expect(message).toBe('rejected');
    expect(fatal).toBe(false);
  });

  it('drops the late rejection of a call the user cancelled, but keeps a real failure behind a cancel', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValue(undefined);
    const { CancelledRejectionError } = await import('@wailsio/runtime');
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    const cancelled = Promise.resolve();
    const cases = [
      { cause: new Error('сервер метаданных недоступен: Post "https://api.example/catalog/games": context canceled'), reported: false },
      { cause: new Error('сервер метаданных недоступен: разбор ответа: context canceled'), reported: false },
      { cause: new Error('сервер метаданных недоступен: 503 unavailable'), reported: true },
    ];
    for (const { cause, reported } of cases) {
      bindings.ReportClientError.mockClear();
      const preventDefault = vi.fn();
      win.dispatchEvent({ ...rejectionEvent(new CancelledRejectionError(cancelled as never, cause)), preventDefault });
      expect(bindings.ReportClientError).toHaveBeenCalledTimes(reported ? 1 : 0);
      expect(preventDefault).toHaveBeenCalledTimes(reported ? 0 : 1);
    }
  });

  it('scrubs Windows paths, Unix paths, macOS paths, magnet URIs, infohashes and bearer tokens', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValueOnce(undefined);
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    const secrets = [
      'C:\\Users\\Egor\\AppData\\Local\\Typhon\\typhon.log',
      '/home/egor/.config/typhon/typhon.log',
      '/Users/egor/Library/Application Support/Typhon',
      'magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Game',
      '0123456789abcdef0123456789abcdef01234567',
      'Authorization: Bearer abcDEF123.token-value_1',
      'https://api.typhon.app/v1/download?token=secret&user=egor',
    ].join(' | ');

    const err = new Error(secrets);
    err.stack = `Error: ${secrets}`;
    win.dispatchEvent(errorEvent(err, err.message));

    const [, , message, stack] = bindings.ReportClientError.mock.calls[0];
    for (const value of [message, stack]) {
      expect(value).not.toContain('Egor');
      expect(value).not.toContain('egor');
      expect(value).not.toContain('btih:0123456789abcdef0123456789abcdef01234567');
      expect(value).not.toContain('0123456789abcdef0123456789abcdef01234567');
      expect(value).not.toContain('abcDEF123.token-value_1');
      expect(value).not.toContain('?token=secret&user=egor');
      expect(value).toContain('<path>');
      expect(value).not.toContain('C:\\Users');
      expect(value).not.toContain('/home/');
      expect(value).toContain('<magnet>');
      expect(value).toContain('<hash>');
      expect(value).toContain('Bearer <token>');
      expect(value).toContain('https://api.typhon.app/v1/download');
    }
  });

  it('keeps the character before a drive, the location and the URL scheme', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValueOnce(undefined);
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    const message = 'D:\\One folder\\game.exe:9:2\n(x:/Local app/save:7) | https://example.test/start?secret=yes';
    win.dispatchEvent(errorEvent(new Error(message), message));
    const report = bindings.ReportClientError.mock.calls[0][2];
    expect(report).toContain('<path>:9:2\n(<path>:7) | https://example.test/start');
    expect(report).not.toMatch(/folder|Local|secret/);
  });

  it('collapses paths that contain spaces and network identifiers', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValueOnce(undefined);
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    // A tail left behind the placeholder cannot be recovered by the Go pass:
    // this pass has already removed the drive letter that Go keys on, so a
    // rule that stops at the first space leaks the rest of the path outright.
    const secrets = [
      'D:\\Games\\Cyberpunk 2077\\bin\\x64\\game.exe: Access is denied.',
      '/home/egor/My Games/save.dat',
      'peer 192.168.1.77:6881 lost',
      'adapter 00:1A:2B:3C:4D:5E down',
      'host DESKTOP-9F3KQ1 unreachable',
    ].join(' | ');

    const err = new Error(secrets);
    err.stack = `Error: ${secrets}`;
    win.dispatchEvent(errorEvent(err, err.message));

    const [, , message, stack] = bindings.ReportClientError.mock.calls[0];
    for (const value of [message, stack]) {
      expect(value).not.toContain('Cyberpunk');
      expect(value).not.toContain('2077');
      expect(value).not.toContain('game.exe');
      expect(value).not.toContain('My Games');
      expect(value).not.toContain('save.dat');
      expect(value).not.toContain('192.168.1.77');
      expect(value).not.toContain('00:1A:2B');
      expect(value).not.toContain('DESKTOP-9F3KQ1');
      expect(value).toContain('<path>');
      expect(value).toContain('Access is denied.');
    }
  });

  it('truncates message and stack at the caps shared with the backend', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValueOnce(undefined);
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    const err = new Error('m'.repeat(5000));
    err.stack = 's'.repeat(20000);
    win.dispatchEvent(errorEvent(err, err.message));

    const [, , message, stack] = bindings.ReportClientError.mock.calls[0];
    expect((message as string).length).toBe(2000);
    expect((stack as string).length).toBe(8000);
  });

  it('dedupes and throttles repeated identical errors', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValue(undefined);
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    const err = new Error('render loop failed');
    for (let i = 0; i < 50; i++) {
      win.dispatchEvent(errorEvent(err, err.message));
    }

    expect(bindings.ReportClientError).toHaveBeenCalledTimes(1);
  });

  it('keeps suppressing a hot error while rarer ones fill the tracking map', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValue(undefined);
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    const hot = new Error('render loop failed');
    win.dispatchEvent(errorEvent(hot, hot.message));
    expect(bindings.ReportClientError).toHaveBeenCalledTimes(1);

    // 250 one-off errors -- more than the 200 tracked keys -- with the hot one
    // recurring throughout. Evicting by insertion order drops the hot key even
    // though it was just used, and its next occurrence is reported again well
    // inside the dedupe window.
    for (let i = 0; i < 250; i++) {
      const once = new Error(`unique failure ${i}`);
      win.dispatchEvent(errorEvent(once, once.message));
      win.dispatchEvent(errorEvent(hot, hot.message));
    }

    const hotReports = bindings.ReportClientError.mock.calls.filter(
      (call: unknown[]) => String(call[2]).includes('render loop failed'),
    );
    expect(hotReports).toHaveLength(1);
  });

  it('does not double-report when installed twice', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockResolvedValueOnce(undefined);
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();
    installDiagnostics();

    win.dispatchEvent(errorEvent(new Error('single report'), 'single report'));

    expect(bindings.ReportClientError).toHaveBeenCalledTimes(1);
  });

  it('does not propagate or loop when the binding call itself throws', async () => {
    vi.doMock('./backend', () => ({ inWails: true }));
    bindings.ReportClientError.mockImplementationOnce(() => {
      throw new Error('backend unreachable');
    });
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    const err = new Error('breaks the binding');
    expect(() => win.dispatchEvent(errorEvent(err, err.message))).not.toThrow();
    expect(bindings.ReportClientError).toHaveBeenCalledTimes(1);

    expect(() => win.dispatchEvent(errorEvent(err, err.message))).not.toThrow();
    expect(bindings.ReportClientError).toHaveBeenCalledTimes(1);
  });
});

describe('installDiagnostics outside Wails', () => {
  it('is a no-op', async () => {
    vi.doMock('./backend', () => ({ inWails: false }));
    const { installDiagnostics } = await import('./diagnostics');
    installDiagnostics();

    win.dispatchEvent(errorEvent(new Error('should be ignored'), 'should be ignored'));
    win.dispatchEvent(rejectionEvent(new Error('should be ignored too')));

    expect(bindings.ReportClientError).not.toHaveBeenCalled();
  });
});
