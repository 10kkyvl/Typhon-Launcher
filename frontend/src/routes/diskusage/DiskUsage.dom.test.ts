import { screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../../lib/i18n';
import { cachedUsage, scanUsage, type Report } from '../../lib/services/diskusage';
import { renderDom } from '../../lib/testing/dom';
import DiskUsage from './DiskUsage.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../lib/services/diskusage', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/diskusage')>()),
  cachedUsage: vi.fn(),
  scanUsage: vi.fn(),
}));

const report = {
  games: [{ id: 'g1', title: 'Hades', installDir: 'C:\\Games\\Hades', sizeBytes: 1024, sizeUnknown: false, lastPlayed: null }],
  downloads: [],
  leftovers: [],
  screenshots: [],
  snapshots: [],
  warnings: [],
  totals: { gamesBytes: 1024, downloadsBytes: 0, leftoversBytes: 0, screenshotsBytes: 0, snapshotsBytes: 0, totalBytes: 1024, reclaimableBytes: 0, unknownSizes: false },
  scannedAt: '2026-11-12T00:00:00Z',
} as unknown as Report;

beforeEach(() => {
  vi.mocked(cachedUsage).mockReset();
  vi.mocked(scanUsage).mockReset();
});

afterEach(() => {
  document.body.replaceChildren();
});

describe('DiskUsage: large game reports', () => {
  it('keeps every action reachable without watching every idle button for popup changes', async () => {
    const games = Array.from({ length: 80 }, (_, i) => ({ ...report.games[0], id: String(i), title: 'Game ' + i }));
    const large = { ...report, games };
    vi.mocked(cachedUsage).mockResolvedValue(large);
    vi.mocked(scanUsage).mockResolvedValue(large);
    const watch = vi.spyOn(MutationObserver.prototype, 'observe');
    try {
      renderDom(DiskUsage);
      await screen.findByText('Game 0');
      const reached = new Set<string>();
      for (let top = 0; top < 80 * 78; top += 600) {
        document.documentElement.scrollTop = top;
        window.dispatchEvent(new Event('scroll'));
        await new Promise(requestAnimationFrame);
        for (const el of document.querySelectorAll('[data-row-control="remove"]')) {
          reached.add(el.closest('[data-usage-row]')!.getAttribute('data-usage-row')!);
        }
      }
      expect(reached).toEqual(new Set(games.map((game) => 'games:' + game.id)));
      const watchingActions = watch.mock.calls.filter(([node, options]) =>
        options?.attributeFilter?.includes('aria-expanded') && node instanceof Element && node.querySelector('[data-row-control]'),
      );
      expect(watchingActions).toHaveLength(0);
    } finally {
      document.documentElement.scrollTop = 0;
      watch.mockRestore();
    }
  });
});

describe('DiskUsage: the first scan', () => {
  it('shows the base spinner named by what is running while there is no report yet', async () => {
    vi.mocked(cachedUsage).mockResolvedValue(null);
    vi.mocked(scanUsage).mockReturnValue(new Promise(() => {}));
    renderDom(DiskUsage);

    await vi.waitFor(() => {
      const shown = screen.getAllByText(msg('diskusage.scanning'));
      expect(shown.some((el) => el.closest('.spinner[role="status"]'))).toBe(true);
    });
  });
});

describe('DiskUsage: a section with nothing in it', () => {
  it('says so with the base empty state, as a line under its heading', async () => {
    vi.mocked(cachedUsage).mockResolvedValue(report);
    vi.mocked(scanUsage).mockResolvedValue(report);
    renderDom(DiskUsage);

    for (const key of ['diskusage.downloadsEmpty', 'diskusage.leftoversEmpty', 'diskusage.screenshotsEmpty', 'diskusage.snapshotsEmpty'] as const) {
      const line = await screen.findByText(msg(key));
      expect(line.closest('.empty.inline'), key).not.toBeNull();
    }
  });
});
