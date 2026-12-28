import { screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));

import { msg } from '../../lib/i18n';
import type { LibraryGame } from '../../lib/services/library';
import { renderDom } from '../../lib/testing/dom';
import { description, tabbable } from '../../lib/testing/hints';
import GameInstall from './GameInstall.svelte';
import type { GamePageData } from './gamePageData.svelte';

const game = {
  id: 'g1',
  title: 'Hades',
  installDir: '/games/hades',
  executable: 'Hades.exe',
  version: '',
  sizeBytes: 0,
  playtimeSeconds: 0,
  lastPlayed: '',
  installedAt: '',
} as unknown as LibraryGame;

afterEach(() => {
  document.body.replaceChildren();
});

describe('GameInstall: the Steam bottle switch while its choice saves', () => {
  it.each(['crossover', 'wine'])('is held for %s: in the Tab order, described by why, and a press changes nothing', async (runtime) => {
    const toggleRequiresSteam = vi.fn(async () => {});
    const wineStatus = { required: true, installed: true, runtime, version: '' };
    const data = { wineStatus, requiresSteam: true, requiresSteamSaving: true, imageBusy: false, toggleRequiresSteam } as unknown as GamePageData;
    const { user } = renderDom(GameInstall, {
      data,
      uid: 'g',
      localGame: game,
      installed: true,
      managed: false,
      external: false,
      externalName: '',
      emulated: false,
      emulatedPlatform: '',
      imageMissing: false,
      verifyState: undefined,
      running: false,
    });
    const steam = screen.getByRole('switch', { name: msg('games.detailSteamBottleLabel') });

    expect(tabbable(steam)).toBe(true);
    expect(steam.getAttribute('aria-disabled')).toBe('true');
    expect(description(steam)).toBe(`${msg('games.detailSteamBottleHint')} ${msg('modals.actionRunning')}`);
    steam.focus();
    await user.keyboard(' ');
    await user.click(steam);

    expect(toggleRequiresSteam).not.toHaveBeenCalled();
    expect(steam.getAttribute('aria-checked')).toBe('true');
    expect(document.activeElement).toBe(steam);
  });
});
