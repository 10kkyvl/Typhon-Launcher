import { render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../lib/i18n';
import { currentMedia, mediaNext, mediaPrevious, mediaToggle } from '../lib/services/media';
import { user } from '../lib/testing/dom';
import { description, tabbable } from '../lib/testing/hints';
import OverlayMusic from './OverlayMusic.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../lib/testing/dom')).wailsRuntime());
vi.mock('../lib/services/media', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/services/media')>()),
  currentMedia: vi.fn(),
  mediaNext: vi.fn(),
  mediaPrevious: vi.fn(),
  mediaToggle: vi.fn(),
}));

afterEach(() => {
  for (const fn of [currentMedia, mediaNext, mediaPrevious, mediaToggle]) vi.mocked(fn).mockReset();
  document.body.replaceChildren();
});

describe('the overlay music controls', () => {
  it('hold a command the player does not allow now, say why and send nothing', async () => {
    vi.mocked(currentMedia).mockResolvedValue({
      supported: true,
      active: true,
      track: { app: 'Player', title: 'Song', artist: '', album: '', playing: false, canPlayPause: false, canNext: false, canPrev: false },
    });
    render(OverlayMusic, { props: { active: true } });
    const keys = user();
    const buttons = [
      await screen.findByRole('button', { name: msg('overlay.musicPrevious') }),
      screen.getByRole('button', { name: msg('overlay.musicPlay') }),
      screen.getByRole('button', { name: msg('overlay.musicNext') }),
    ];

    for (const button of buttons) {
      expect(tabbable(button)).toBe(true);
      expect(button.getAttribute('aria-disabled')).toBe('true');
      expect(description(button)).toBe(msg('overlay.musicNotAllowed'));
      button.focus();
      await keys.keyboard('{Enter}');
      await keys.click(button);
    }

    for (const fn of [mediaNext, mediaPrevious, mediaToggle]) expect(fn).not.toHaveBeenCalled();
  });
});
